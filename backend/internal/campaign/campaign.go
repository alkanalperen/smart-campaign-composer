// Package campaign turns briefs into campaigns.
package campaign

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/segment"
)

const maxBriefLength = 1000

var (
	// ErrInvalidBrief means that the brief is empty, too long or not plain text.
	ErrInvalidBrief = errors.New("invalid brief")
	// ErrModel means that the language model failed or gave an unusable answer.
	ErrModel = errors.New("language model failed")
	// ErrNotFound means that there is no campaign with the given id.
	ErrNotFound = errors.New("campaign not found")
)

// UnsupportedError means that the brief asks for something that cannot be done.
// No campaign was created.
type UnsupportedError struct{ Requests []string }

func (e *UnsupportedError) Error() string {
	return "brief has unsupported requests: " + strings.Join(e.Requests, ", ")
}

// Campaign is a saved brief with the audience the model read from it.
type Campaign struct {
	ID       string            `json:"id"`
	Rule     segment.Rule      `json:"rule"`
	Channels []contact.Channel `json:"channels"`
	Counts   segment.Counts    `json:"counts"`
}

// Create reads the brief with the model, counts the audience and saves the
// campaign. A brief that does not fit completely is not saved, so there is
// nothing that could be approved.
func Create(ctx context.Context, pool *pgxpool.Pool, model llm.Model, brief string) (Campaign, error) {
	brief = strings.TrimSpace(brief)
	// Postgres cannot store a NUL character in a text column.
	if brief == "" || utf8.RuneCountInString(brief) > maxBriefLength || strings.ContainsRune(brief, 0) {
		return Campaign{}, ErrInvalidBrief
	}

	reading, err := llm.ReadBrief(ctx, model, brief)
	if err != nil {
		return Campaign{}, fmt.Errorf("%w: %w", ErrModel, err)
	}
	if len(reading.Unsupported) > 0 {
		return Campaign{}, &UnsupportedError{reading.Unsupported}
	}

	created := Campaign{Rule: reading.Rule, Channels: reading.Channels}
	if created.Counts, err = segment.Count(ctx, pool, reading.Rule); err != nil {
		return Campaign{}, err
	}
	rule, err := json.Marshal(reading.Rule)
	if err != nil {
		return Campaign{}, fmt.Errorf("encode segment rule: %w", err)
	}
	err = pool.QueryRow(ctx,
		"insert into campaigns (brief, rule, channels) values ($1, $2, $3) returning id::text",
		brief, rule, reading.Channels).Scan(&created.ID)
	if err != nil {
		return Campaign{}, fmt.Errorf("save campaign: %w", err)
	}
	return created, nil
}

// Review is the saved text of a campaign with everything the marketer needs to
// judge it.
type Review struct {
	Content  content.Content   `json:"content"`
	Problems []content.Problem `json:"problems"`
	Lengths  content.Lengths   `json:"lengths"`
	// Previews show the texts as two recipients get them: one with a first name
	// and one without.
	Previews Previews `json:"previews"`
}

// Previews are personalized texts.
type Previews struct {
	Named   content.Content `json:"named"`
	Unnamed content.Content `json:"unnamed"`
}

const sampleName = "Ayşe"

// WriteContent lets the model write the texts of a campaign and saves them. While
// they are being written, show gets everything written so far.
func WriteContent(ctx context.Context, pool *pgxpool.Pool, model llm.Model, id string, show func(content.Content)) (Review, error) {
	d, err := loadDraft(ctx, pool, id)
	if err != nil {
		return Review{}, err
	}
	check := func(c content.Content) []content.Problem { return d.review(c).Problems }
	written, err := llm.WriteContent(ctx, model, d.brief, d.channels, check, show)
	if err != nil {
		return Review{}, fmt.Errorf("%w: %w", ErrModel, err)
	}
	return d.save(ctx, pool, written)
}

// SaveContent replaces the texts of a campaign with the marketer's version. Texts
// with problems are saved too; the problems are in the review.
func SaveContent(ctx context.Context, pool *pgxpool.Pool, id string, edited content.Content) (Review, error) {
	d, err := loadDraft(ctx, pool, id)
	if err != nil {
		return Review{}, err
	}
	return d.save(ctx, pool, edited)
}

// draft is what is needed to write and check the texts of a campaign.
type draft struct {
	id          pgtype.UUID
	brief       string
	channels    []contact.Channel
	longestName int
}

func loadDraft(ctx context.Context, pool *pgxpool.Pool, id string) (draft, error) {
	var d draft
	if err := d.id.Scan(id); err != nil {
		return draft{}, ErrNotFound
	}
	err := pool.QueryRow(ctx, `
		select brief, channels, (select coalesce(max(char_length(first_name)), 0) from users)
		from campaigns where id = $1`, d.id).Scan(&d.brief, &d.channels, &d.longestName)
	if errors.Is(err, pgx.ErrNoRows) {
		return draft{}, ErrNotFound
	}
	if err != nil {
		return draft{}, fmt.Errorf("load campaign: %w", err)
	}
	return d, nil
}

func (d draft) review(c content.Content) Review {
	c = c.Clean(d.channels)
	problems, lengths := c.Check(d.channels, d.longestName)
	return Review{c, problems, lengths, Previews{c.Personalize(sampleName), c.Personalize("")}}
}

func (d draft) save(ctx context.Context, pool *pgxpool.Pool, c content.Content) (Review, error) {
	review := d.review(c)
	encoded, err := json.Marshal(review.Content)
	if err != nil {
		return Review{}, fmt.Errorf("encode content: %w", err)
	}
	if _, err := pool.Exec(ctx, "update campaigns set content = $2 where id = $1", d.id, encoded); err != nil {
		return Review{}, fmt.Errorf("save content: %w", err)
	}
	return review, nil
}
