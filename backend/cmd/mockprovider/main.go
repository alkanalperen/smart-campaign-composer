// Command mockprovider imitates an SMS and email provider. No real message is
// ever sent. For now it only answers health checks; sending arrives with step 7
// of docs/plan.md.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"smartcampaign/internal/health"
	"smartcampaign/internal/httpserver"
)

const addr = ":8080"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health.Handler(func(context.Context) error { return nil }))

	slog.Info("mock provider listening", "addr", addr)
	if err := httpserver.Run(ctx, addr, mux); err != nil {
		slog.Error("mock provider stopped", "error", err)
		os.Exit(1)
	}
}
