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
	"smartcampaign/internal/sending"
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
// campaign as approved and queues one message per address and channel.
//
// The texts come with the approval instead of from the last save, so a change
// made in another window cannot be approved unseen. Approving the same texts
// again changes nothing and succeeds, so a request can be repeated safely.
func Approve(ctx context.Context, pool *pgxpool.Pool, queue *sending.Queue, id string, approval Approval) error {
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
		return queue.Add(ctx, tx, d.id, personalize(recipients, review.Content))
	})
	if err != nil {
		return fmt.Errorf("approve campaign: %w", err)
	}
	return nil
}

// approvedCounts returns the numbers that were approved. Every message of the
// campaign stands for one address.
func approvedCounts(ctx context.Context, pool *pgxpool.Pool, id string) (segment.Counts, error) {
	progress, err := sending.ReadProgress(ctx, pool, id)
	if err != nil {
		return segment.Counts{}, err
	}
	var counts segment.Counts
	for _, p := range progress {
		switch p.Channel {
		case contact.SMS:
			counts.SMS = p.Total()
		case contact.Email:
			counts.Email = p.Total()
		}
	}
	return counts, nil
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

func personalize(recipients []segment.Recipient, c content.Content) []sending.Message {
	messages := make([]sending.Message, len(recipients))
	for i, r := range recipients {
		text := c.Personalize(r.FirstName)
		message := sending.Message{UserID: r.UserID, Channel: r.Channel, Address: r.Address, Body: text.SMS}
		if r.Channel == contact.Email {
			message.Subject, message.Body = text.EmailSubject, text.EmailBody
		}
		messages[i] = message
	}
	return messages
}
