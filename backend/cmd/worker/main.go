// Command worker sends the messages of approved campaigns to the provider.
package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/prometheus/client_golang/prometheus"

	"smartcampaign/internal/db"
	"smartcampaign/internal/health"
	"smartcampaign/internal/httpserver"
	"smartcampaign/internal/metrics"
	"smartcampaign/internal/provider"
	"smartcampaign/internal/sending"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()
	client, err := provider.New(os.Getenv("PROVIDER_URL"))
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health.Handler(pool.Ping))
	mux.Handle("GET /metrics", metrics.Handler(prometheus.DefaultGatherer))
	addr := cmp.Or(os.Getenv("LISTEN_ADDR"), ":8080")

	// If one of the two ends, the other one ends as well: nobody could watch a worker
	// without its server.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	served := make(chan error, 1)
	go func() {
		defer cancel()
		served <- httpserver.Run(ctx, addr, mux)
	}()

	slog.Info("worker ready", "addr", addr)
	err = sending.Run(ctx, pool, client)
	cancel()
	return errors.Join(err, <-served)
}
