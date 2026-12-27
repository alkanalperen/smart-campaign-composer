package db_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"smartcampaign/internal/db"
	"smartcampaign/internal/db/dbtest"
)

func TestMigrateTwiceKeepsData(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), "insert into users values (1, 'Ayşe', 'İstanbul')"); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}

	var users int
	if err := pool.QueryRow(t.Context(), "select count(*) from users").Scan(&users); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if users != 1 {
		t.Errorf("users = %d after the second Migrate, want 1", users)
	}
}

func TestContactsAcceptOnlyNormalizedAddresses(t *testing.T) {
	const checkViolation = "23514"

	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), "insert into users values (1, '', 'İzmir'), (2, '', 'İzmir')"); err != nil {
		t.Fatalf("insert users: %v", err)
	}

	tests := []struct {
		name, channel, address string
		userID                 int
		wantRejected           bool
	}{
		{"phone", "sms", "+905000000001", 1, false},
		{"same phone on another user", "sms", "+905000000001", 2, false},
		{"email", "email", "a@example.com", 1, false},
		{"same email on another user", "email", "a@example.com", 2, false},
		{"local phone format", "sms", "05000000001", 1, true},
		{"phone with spaces", "sms", "+90 500 000 00 01", 1, true},
		{"uppercase email", "email", "A@example.com", 1, true},
		{"email with a space", "email", "a@example.com ", 1, true},
		{"unknown channel", "push", "a@example.com", 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(t.Context(),
				"insert into contacts values ($1, $2, $3, true)", tt.userID, tt.channel, tt.address)

			if !tt.wantRejected {
				if err != nil {
					t.Fatalf("insert: %v", err)
				}
				return
			}
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != checkViolation {
				t.Errorf("insert returned %v, want a check violation", err)
			}
		})
	}
}
