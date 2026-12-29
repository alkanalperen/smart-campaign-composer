// Command mockprovider imitates an SMS and email provider. No real message is
// ever sent.
package main

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"smartcampaign/internal/health"
	"smartcampaign/internal/httpserver"
	"smartcampaign/internal/mockprovider"
)

const addr = ":8080"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health.Handler(func(context.Context) error { return nil }))
	mux.Handle("/messages", mockprovider.New(latency).Handler())

	slog.Info("mock provider listening", "addr", addr)
	if err := httpserver.Run(ctx, addr, mux); err != nil {
		slog.Error("mock provider stopped", "error", err)
		os.Exit(1)
	}
}

// latency makes a message take between 20 and 100 ms.
func latency() time.Duration {
	return 20*time.Millisecond + rand.N(80*time.Millisecond)
}
