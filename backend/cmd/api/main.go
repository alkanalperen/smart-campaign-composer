// Command api serves the HTTP API used by the web interface.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"smartcampaign/internal/api"
	"smartcampaign/internal/db"
	"smartcampaign/internal/health"
	"smartcampaign/internal/httpserver"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/metrics"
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
	if err := prometheus.Register(sending.NewCollector(pool)); err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health.Handler(pool.Ping))
	mux.Handle("GET /metrics", metrics.Handler(prometheus.DefaultGatherer))
	mux.Handle("/api/", api.New(pool, queue, chooseModel(os.Getenv("ANTHROPIC_API_KEY")), ctx.Done()))

	slog.Info("api listening", "addr", addr)
	return httpserver.Run(ctx, addr, mux)
}

// chooseModel returns Claude, or the mock LLM if there is no API key. A key that
// does not work is an error on the screen and never leads to the mock.
func chooseModel(apiKey string) llm.Model {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		slog.Warn("ANTHROPIC_API_KEY is not set, so the mock LLM answers")
		return llm.Mock{Delay: 40 * time.Millisecond}
	}
	return llm.NewClaude(apiKey)
}
