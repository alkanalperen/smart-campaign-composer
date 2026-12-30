package main

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/eval"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/seed"
)

// The expected answers are right by definition. If they did not get the full score,
// Claude could not get it either.
func TestScoreOfExpectedAnswers(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := seed.Load(t.Context(), pool, time.Now()); err != nil {
		t.Fatalf("load the seed data: %v", err)
	}
	t.Setenv("DATABASE_URL", dbtest.URL(t, pool))
	answers := expectedAnswers(t)
	var report strings.Builder

	if err := run(t.Context(), []string{"score"}, strings.NewReader(answers), &report); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, want := range []string{"**10 of 10**", "20 of 20", "None.", "**0 of 4**", "0 of 12"} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("the report does not contain %q:\n%s", want, report.String())
		}
	}
}

// The answers were paid for. If all of them are there, asking again costs nothing.
func TestAskGetsTheAnswersSoFar(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "key")
	// Nothing may go to the real API, even if this test fails.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	answers := expectedAnswers(t)
	var out strings.Builder
	if err := run(ctx, []string{"ask"}, strings.NewReader(answers), &out); err != nil {
		t.Errorf("run: %v", err)
	}
	if got, want := strings.Count(out.String(), "\n"), strings.Count(answers, "\n"); got != want || want != 46 {
		t.Errorf("%d answers came back, want %d", got, want)
	}
}

// expectedAnswers returns an answer to every question, one per line. The rules are
// right, and there are no texts.
func expectedAnswers(t *testing.T) string {
	t.Helper()
	samples, err := eval.Samples()
	if err != nil {
		t.Fatalf("Samples: %v", err)
	}
	var answers strings.Builder
	for _, sample := range samples {
		line, err := json.Marshal(eval.Answer{Brief: sample.Brief, Answer: sample.Want, Prompt: llm.ReadingPrompt()})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		answers.Write(append(line, '\n'))
		if sample.Texts != nil {
			want, err := llm.ParseReading(sample.Want)
			if err != nil {
				t.Fatalf("ParseReading: %v", err)
			}
			// Nobody can expect a certain text, so these are all wrong.
			line, err := json.Marshal(eval.Answer{Brief: sample.Brief, Call: "write", Error: "none", Prompt: llm.ContentPrompt(want.Channels)})
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			answers.Write(append(line, '\n'))
		}
	}
	return answers.String()
}

// Measured without a key, the mock LLM would get a score, and nobody could tell it
// from one of Claude.
func TestAskNeedsKey(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", " ")
	// Nothing may go to the real API, even if this test fails.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out strings.Builder
	if err := run(ctx, []string{"ask"}, nil, &out); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
		t.Errorf("run returned %v", err)
	}
	if out.Len() > 0 {
		t.Errorf("wrote %q", out.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	if err := run(t.Context(), nil, nil, nil); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("run returned %v", err)
	}
}
