package main

import (
	"context"
	"encoding/json/v2"
	"net/url"
	"os"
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
	database, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("parse the database URL: %v", err)
	}
	database.Path = pool.Config().ConnConfig.Database
	t.Setenv("DATABASE_URL", database.String())
	samples, err := eval.Samples()
	if err != nil {
		t.Fatalf("Samples: %v", err)
	}
	var answers, report strings.Builder
	for _, sample := range samples {
		line, err := json.Marshal(eval.Answer{Brief: sample.Brief, Answer: sample.Want, Prompt: llm.ReadingPrompt()})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		answers.Write(append(line, '\n'))
	}

	if err := run(t.Context(), []string{"score"}, strings.NewReader(answers.String()), &report); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, want := range []string{"**10 of 10**", "20 of 20", "None."} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("the report does not contain %q:\n%s", want, report.String())
		}
	}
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
