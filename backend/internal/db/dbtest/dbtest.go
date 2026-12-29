// Package dbtest gives each test a database of its own. Go runs the tests of
// different packages at the same time, so they cannot share one.
package dbtest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/db"
)

// New creates a database with all migrations applied and no data in it. The
// database is dropped when the test ends.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()

	server := os.Getenv("TEST_DATABASE_URL")
	if server == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run the tests with `make test`")
	}

	admin, err := pgx.Connect(t.Context(), server)
	if err != nil {
		t.Fatalf("connect to create a test database: %v", err)
	}
	// The context of the test is already cancelled during cleanup.
	t.Cleanup(func() { admin.Close(context.Background()) })

	name := "test_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec(t.Context(), "create database "+name); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "drop database "+name+" with (force)"); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	config, err := pgxpool.ParseConfig(server)
	if err != nil {
		t.Fatalf("parse database url: %v", err)
	}
	config.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	return pool
}

// URL returns the address of a database that New created, for code that opens it by
// itself.
func URL(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	address, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	address.Path = pool.Config().ConnConfig.Database
	return address.String()
}
