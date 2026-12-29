// Command api serves the HTTP API used by the web interface.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"smartcampaign/internal/api"
	"smartcampaign/internal/db"
	"smartcampaign/internal/health"
	"smartcampaign/internal/httpserver"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/sending"
)

const addr = ":8080"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()
	queue, err := sending.NewQueue(pool)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health.Handler(pool.Ping))
	mux.Handle("/api/", api.New(pool, queue, llm.Mock{Delay: 40 * time.Millisecond}, ctx.Done()))

	slog.Info("api listening", "addr", addr)
	return httpserver.Run(ctx, addr, mux)
}
