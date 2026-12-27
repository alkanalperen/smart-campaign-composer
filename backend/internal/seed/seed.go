// Package seed fills an empty database with made-up users, their contacts and
// their shopping events.
package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
)

// Load writes the seed data in a single transaction and dates the events
// relative to now. It returns false and changes nothing if there are users
// already, so consents changed since then are kept.
func Load(ctx context.Context, pool *pgxpool.Pool, now time.Time) (loaded bool, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var seeded bool
		if err := tx.QueryRow(ctx, "select exists (select from users)").Scan(&seeded); err != nil {
			return err
		}
		if seeded {
			return nil
		}
		loaded = true
		return insert(ctx, tx, generate(), now)
	})
	if err != nil {
		return false, fmt.Errorf("load seed data: %w", err)
	}
	return loaded, nil
}

func insert(ctx context.Context, tx pgx.Tx, users []user, now time.Time) error {
	var userRows, contactRows, eventRows [][]any
	for _, u := range users {
		phone, err := contact.Normalize(contact.SMS, u.phone)
		if err != nil {
			return fmt.Errorf("user %d: %w", u.id, err)
		}
		email, err := contact.Normalize(contact.Email, u.email)
		if err != nil {
			return fmt.Errorf("user %d: %w", u.id, err)
		}

		userRows = append(userRows, []any{u.id, u.firstName, u.city})
		contactRows = append(contactRows,
			[]any{u.id, string(contact.SMS), phone, u.smsConsent},
			[]any{u.id, string(contact.Email), email, u.emailConsent},
		)
		for _, e := range u.events {
			eventRows = append(eventRows, []any{u.id, string(e.kind), now.Add(-e.age)})
		}
	}

	tables := []struct {
		name    string
		columns []string
		rows    [][]any
	}{
		{"users", []string{"id", "first_name", "city"}, userRows},
		{"contacts", []string{"user_id", "channel", "address", "consent"}, contactRows},
		{"events", []string{"user_id", "type", "occurred_at"}, eventRows},
	}
	for _, table := range tables {
		_, err := tx.CopyFrom(ctx, pgx.Identifier{table.name}, table.columns, pgx.CopyFromRows(table.rows))
		if err != nil {
			return fmt.Errorf("insert %s: %w", table.name, err)
		}
	}
	return nil
}
