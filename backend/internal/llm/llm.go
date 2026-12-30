// Package llm turns a marketer's brief into an audience rule and texts with a
// language model. What the model returns is untrusted: it is checked here before the rest
// of the backend sees it.
package llm

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"iter"
	"slices"
	"time"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
	"smartcampaign/internal/segment"
)

// Model is a language model, real or mock.
type Model interface {
	// ReadBrief returns the model's reading of the brief as unchecked JSON:
	// {"rule": {...}, "channels": [...], "unsupported": [...]}.
	ReadBrief(ctx context.Context, brief string) ([]byte, error)

	// WriteContent returns the texts of a campaign piece by piece. Together the
	// pieces are the unchecked JSON of a content.Content. An error ends them.
	WriteContent(ctx context.Context, request ContentRequest) iter.Seq2[string, error]
}

// ErrUnavailable means that the model gave no answer, for example because it
// cannot be reached or refuses the API key. Another brief would not help.
var ErrUnavailable = errors.New("no answer from the language model")

// Reading is what a brief asks for.
type Reading struct {
	Rule     segment.Rule
	Channels []contact.Channel

	// Unsupported lists the requests of the brief that cannot be met. If there
	// are any, Rule and Channels are empty: a rule without the condition that
	// does not fit would reach too many people.
	Unsupported []string
}

// ReadBrief asks the model to read the brief and validates its answer.
func ReadBrief(ctx context.Context, model Model, brief string) (reading Reading, err error) {
	began := time.Now()
	defer func() { measure(readBriefCall, began, err == nil, err) }()

	answer, err := model.ReadBrief(ctx, brief)
	if err != nil {
		return Reading{}, fmt.Errorf("ask the model to read the brief: %w", err)
	}
	reading, err = ParseReading(answer)
	if err != nil {
		return Reading{}, fmt.Errorf("check the model's reading of the brief: %w", err)
	}
	return reading, nil
}

// ParseReading validates the answer of a model to a brief.
func ParseReading(answer []byte) (Reading, error) {
	var raw struct {
		Rule        jsontext.Value    `json:"rule"`
		Channels    []contact.Channel `json:"channels"`
		Unsupported []string          `json:"unsupported"`
	}
	if err := json.Unmarshal(answer, &raw, json.RejectUnknownMembers(true)); err != nil {
		return Reading{}, err
	}
	if raw.Unsupported == nil {
		// Without this the model could leave a problem unmentioned.
		return Reading{}, errors.New("the list of unsupported requests is missing")
	}
	for i, request := range raw.Unsupported {
		raw.Unsupported[i] = content.PlainText(request)
		if raw.Unsupported[i] == "" {
			// The screen would stop the campaign without saying why.
			return Reading{}, errors.New("an unsupported request is without text")
		}
	}
	if len(raw.Unsupported) > 0 {
		return Reading{Unsupported: raw.Unsupported}, nil
	}

	rule, err := segment.Parse(raw.Rule)
	if err != nil {
		return Reading{}, err
	}
	if len(raw.Channels) == 0 {
		return Reading{}, errors.New("no channel is selected")
	}
	for i, channel := range raw.Channels {
		if channel != contact.SMS && channel != contact.Email {
			return Reading{}, fmt.Errorf("unknown channel %q", channel)
		}
		if slices.Contains(raw.Channels[:i], channel) {
			return Reading{}, fmt.Errorf("channel %q is selected twice", channel)
		}
	}
	return Reading{Rule: rule, Channels: raw.Channels}, nil
}
