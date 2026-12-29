package sending

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
)

// ErrNotFound means that there is no approved campaign with the given id.
var ErrNotFound = errors.New("no messages for this campaign")

// Progress counts the messages of a campaign on one channel by their status.
type Progress struct {
	Channel contact.Channel `json:"channel"`
	Pending int             `json:"pending"`
	Sent    int             `json:"sent"`
	Skipped int             `json:"skipped"`
	Unknown int             `json:"unknown"`
	Failed  int             `json:"failed"`
}

// Total is the number of all messages on the channel.
func (p Progress) Total() int {
	return p.Pending + p.Sent + p.Skipped + p.Unknown + p.Failed
}

// ReadProgress returns how far a campaign is, for each of its channels.
func ReadProgress(ctx context.Context, pool *pgxpool.Pool, campaignID string) ([]Progress, error) {
	var id pgtype.UUID
	if err := id.Scan(campaignID); err != nil {
		return nil, ErrNotFound
	}

	rows, err := pool.Query(ctx, `
		select channel,
		       count(*) filter (where status = 'pending'),
		       count(*) filter (where status = 'sent'),
		       count(*) filter (where status = 'skipped'),
		       count(*) filter (where status = 'unknown'),
		       count(*) filter (where status = 'failed')
		from messages
		where campaign_id = $1
		group by channel
		order by channel desc -- SMS first, as everywhere on the screen`, id)
	if err != nil {
		return nil, fmt.Errorf("read progress: %w", err)
	}
	progress, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Progress])
	if err != nil {
		return nil, fmt.Errorf("read progress: %w", err)
	}
	if len(progress) == 0 {
		return nil, ErrNotFound
	}
	return progress, nil
}

// Finished reports whether no message is waiting any more.
func Finished(progress []Progress) bool {
	for _, p := range progress {
		if p.Pending > 0 {
			return false
		}
	}
	return true
}
