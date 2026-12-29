// Package sending delivers the messages of approved campaigns. Approval adds the
// messages to a queue, workers take them from there and call the provider.
package sending

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"smartcampaign/internal/contact"
)

// Message is one message to one address.
type Message struct {
	UserID  int64
	Channel contact.Channel
	Address string
	Subject string // empty for SMS
	Body    string
}

// sendJob asks a worker to send the message with the given idempotency key.
type sendJob struct {
	Key string `json:"key"`
}

func (sendJob) Kind() string { return "send_message" }

// Queue adds messages. It does not send them; that is what Run does.
type Queue struct {
	client *river.Client[pgx.Tx]
}

// NewQueue returns a queue that lives in the given database.
func NewQueue(pool *pgxpool.Pool) (*Queue, error) {
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: slog.Default()})
	if err != nil {
		return nil, fmt.Errorf("create queue: %w", err)
	}
	return &Queue{client}, nil
}

// Add writes the messages of a campaign and one job for each of them. Both appear
// when the transaction commits, so no message is left without a job. Each channel
// has a queue of its own, so a slow channel does not hold up the other one.
func (q *Queue) Add(ctx context.Context, tx pgx.Tx, campaignID pgtype.UUID, messages []Message) error {
	rows := make([][]any, len(messages))
	jobs := make([]river.InsertManyParams, len(messages))
	for i, m := range messages {
		// The provider recognizes a repeated message by this key, so it depends on
		// nothing that changes between attempts.
		key := fmt.Sprintf("%s:%s:%d", campaignID, m.Channel, m.UserID)
		rows[i] = []any{campaignID, m.UserID, string(m.Channel), m.Address, key, m.Subject, m.Body}
		jobs[i] = river.InsertManyParams{
			Args:       sendJob{key},
			InsertOpts: &river.InsertOpts{Queue: string(m.Channel)},
		}
	}

	columns := []string{"campaign_id", "user_id", "channel", "address", "idempotency_key", "subject", "body"}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"messages"}, columns, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("write messages: %w", err)
	}
	if _, err := q.client.InsertManyFastTx(ctx, tx, jobs); err != nil {
		return fmt.Errorf("add messages to the queue: %w", err)
	}
	return nil
}
