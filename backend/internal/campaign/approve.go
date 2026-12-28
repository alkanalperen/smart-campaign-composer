package campaign

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
	"smartcampaign/internal/segment"
)

var (
	// ErrApproved means that the campaign is approved, so its texts are final.
	ErrApproved = errors.New("campaign is already approved")
	// ErrInvalidContent means that the texts have problems.
	ErrInvalidContent = errors.New("content has problems")
	// ErrEmptyAudience means that there is nobody to send the campaign to.
	ErrEmptyAudience = errors.New("audience is empty")
)

// AudienceChangedError means that the campaign no longer reaches the number of
// addresses that the marketer saw. Nothing was approved.
type AudienceChangedError struct{ Counts segment.Counts }

func (e *AudienceChangedError) Error() string {
	return fmt.Sprintf("audience changed to %+v", e.Counts)
}

// Approval is what the marketer saw and agreed to.
type Approval struct {
	Counts  segment.Counts  `json:"counts"`
	Content content.Content `json:"content"`
}

// Approve freezes the audience and the texts: in one transaction it marks the
// campaign as approved and writes one message per address and channel.
//
// The texts come with the approval instead of from the last save, so a change
// made in another window cannot be approved unseen. Approving the same texts
// again changes nothing and succeeds, so a request can be repeated safely.
func Approve(ctx context.Context, pool *pgxpool.Pool, id string, approval Approval) error {
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// The lock makes a second approval wait until this one is finished.
		d, err := loadDraft(ctx, tx, id, lockRow)
		if err != nil {
			return err
		}
		review := d.review(approval.Content)
		if d.approved {
			if review.Content == d.content {
				return nil
			}
			return ErrApproved
		}
		if len(review.Problems) > 0 {
			return ErrInvalidContent
		}

		recipients, err := segment.Recipients(ctx, tx, d.rule, d.channels)
		if err != nil {
			return err
		}
		counts := count(recipients)
		if counts != approval.Counts.Only(d.channels) {
			return &AudienceChangedError{counts}
		}
		if len(recipients) == 0 {
			return ErrEmptyAudience
		}

		if err := d.save(ctx, tx, review.Content); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "update campaigns set approved_at = now() where id = $1", d.id); err != nil {
			return fmt.Errorf("mark campaign as approved: %w", err)
		}
		return d.insertMessages(ctx, tx, recipients, review.Content)
	})
	if err != nil {
		return fmt.Errorf("approve campaign: %w", err)
	}
	return nil
}

func count(recipients []segment.Recipient) segment.Counts {
	var counts segment.Counts
	for _, r := range recipients {
		switch r.Channel {
		case contact.SMS:
			counts.SMS++
		case contact.Email:
			counts.Email++
		}
	}
	return counts
}

func (d draft) insertMessages(ctx context.Context, tx pgx.Tx, recipients []segment.Recipient, c content.Content) error {
	columns := []string{"campaign_id", "user_id", "channel", "address", "idempotency_key", "subject", "body"}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"messages"}, columns,
		pgx.CopyFromSlice(len(recipients), func(i int) ([]any, error) {
			r := recipients[i]
			text := c.Personalize(r.FirstName)
			subject, body := "", text.SMS
			if r.Channel == contact.Email {
				subject, body = text.EmailSubject, text.EmailBody
			}
			key := fmt.Sprintf("%s:%s:%d", d.id, r.Channel, r.UserID)
			return []any{d.id, r.UserID, string(r.Channel), r.Address, key, subject, body}, nil
		}))
	if err != nil {
		return fmt.Errorf("write messages: %w", err)
	}
	return nil
}
