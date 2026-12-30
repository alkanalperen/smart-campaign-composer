// Command eval measures how well Claude reads briefs and writes texts. `eval ask`
// reads the answers so far from the standard input, asks Claude for those that are
// missing and writes all of them to the standard output. `eval score` reads them and
// writes a report. Scoring asks nobody, so a corrected expectation costs nothing.
package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"smartcampaign/internal/db"
	"smartcampaign/internal/eval"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		slog.Error("eval failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	samples, err := eval.Samples()
	if err != nil {
		return err
	}
	switch strings.Join(args, " ") {
	case "ask":
		apiKey := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
		if apiKey == "" {
			return errors.New("ANTHROPIC_API_KEY is not set, and the mock LLM would say nothing about Claude")
		}
		known, err := eval.ReadAnswers(in)
		if err != nil {
			return err
		}
		return eval.Ask(ctx, out, samples, known, apiKey)
	case "score":
		answers, err := eval.ReadAnswers(in)
		if err != nil {
			return err
		}
		pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"))
		if err != nil {
			return err
		}
		defer pool.Close()
		report, err := eval.Score(ctx, pool, samples, answers)
		if err != nil {
			return err
		}
		return report.Write(out)
	default:
		return errors.New("usage: eval ask | eval score")
	}
}
