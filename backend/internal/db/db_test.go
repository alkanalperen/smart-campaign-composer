package db

import (
	"os"
	"strings"
	"testing"
)

func TestOpenConnectsToPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run the tests with `make test`")
	}

	pool, err := Open(t.Context(), url)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer pool.Close()

	var got int
	if err := pool.QueryRow(t.Context(), "select 1").Scan(&got); err != nil {
		t.Fatalf("query: %v", err)
	}
	if got != 1 {
		t.Fatalf("select 1 returned %d", got)
	}
}

func TestOpenFails(t *testing.T) {
	tests := map[string]struct{ url, wantError string }{
		"empty url":            {"", "set DATABASE_URL"},
		"invalid url":          {"postgres://%zz", "create database pool"},
		"unreachable database": {"postgres://campaign:campaign@127.0.0.1:1/campaign", "ping database"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pool, err := Open(t.Context(), tt.url)
			if err == nil {
				pool.Close()
				t.Fatal("Open succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantError)
			}
		})
	}
}
