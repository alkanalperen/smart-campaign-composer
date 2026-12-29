// Command worker sends the messages of approved campaigns to the provider.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"smartcampaign/internal/db"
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

	slog.Info("worker ready")
	return sending.Run(ctx, pool, client)
}
