// Package campaign turns briefs into campaigns.
package campaign

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/segment"
)

const maxBriefLength = 1000

var (
	// ErrInvalidBrief means that the brief is empty, too long or not plain text.
	ErrInvalidBrief = errors.New("invalid brief")
	// ErrModel means that the language model failed or gave an unusable answer.
	ErrModel = errors.New("language model failed")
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
