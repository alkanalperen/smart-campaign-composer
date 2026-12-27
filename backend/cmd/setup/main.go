// Command setup prepares the database and exits: it applies the migrations and
// loads the seed data. The other services start after it has finished.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"smartcampaign/internal/db"
	"smartcampaign/internal/seed"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("setup failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	loaded, err := seed.Load(ctx, pool, time.Now())
	if err != nil {
		return err
	}
	slog.Info("setup finished", "seeded", loaded)
	return nil
}
