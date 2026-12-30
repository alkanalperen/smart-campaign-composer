package contact

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound means that the user cannot be reached on the channel at all.
var ErrNotFound = errors.New("no such contact")

// SetConsent records whether a user agrees to messages on a channel. The workers
// read it right before every request, so a withdrawal also stops messages that are
// already waiting.
func SetConsent(ctx context.Context, pool *pgxpool.Pool, userID int64, channel Channel, consent bool) error {
	if channel != SMS && channel != Email {
		return ErrNotFound
	}
	result, err := pool.Exec(ctx,
		"update contacts set consent = $3 where user_id = $1 and channel = $2", userID, channel, consent)
	if err != nil {
		return fmt.Errorf("set consent: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
