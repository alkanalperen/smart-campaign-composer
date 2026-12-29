package eval

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/segment"
)

// Prices of Claude Opus 5.6 in dollars per token.
const (
	inputPrice  = 4.0 / 1e6
	outputPrice = 20.0 / 1e6
)

// Report says how well Claude read the samples.
type Report struct {
	HeldOut, Open Result
	// Mistakes are those in the samples that are not held out.
	Mistakes []Mistake
	Answers  []Answer
}

// Result counts the samples of one kind.
type Result struct {
	Total, Right int
	// TooMany counts the mistakes that would send messages to people whom the brief
	// does not mean. They are worse than a campaign that stops without need.
	TooMany int
}

// Mistake is a sample that Claude read wrongly.
type Mistake struct {
	Answer Answer
	Reason string
	// TooMany is the number of addresses that would get a message by mistake.
	TooMany int
}

// Score compares the answers with those that a person expects. A rule is right if it
// has the expected conditions, however they are ordered. The addresses that it
// reaches in the seed data show how bad a mistake is.
func Score(ctx context.Context, pool *pgxpool.Pool, samples []Sample, answers []Answer) (Report, error) {
	var report Report
	// In one transaction, "the last 30 days" means the same for every rule.
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, sample := range samples {
			i := slices.IndexFunc(answers, func(a Answer) bool { return a.Brief == sample.Brief })
			if i < 0 {
				return fmt.Errorf("there is no answer to the brief %q", sample.Brief)
			}
			if answers[i].Prompt != llm.ReadingPrompt() {
				return fmt.Errorf("the answer to the brief %q belongs to another prompt, so Claude has to be asked again", sample.Brief)
			}
			mistake, err := compare(ctx, tx, sample, answers[i])
			if err != nil {
				return fmt.Errorf("score the brief %q: %w", sample.Brief, err)
			}
			report.add(sample, answers[i], mistake)
		}
		return nil
	})
	return report, err
}

func (r *Report) add(sample Sample, answer Answer, mistake Mistake) {
	r.Answers = append(r.Answers, answer)
	result := &r.Open
	if sample.HeldOut {
		result = &r.HeldOut
	}
	result.Total++
	if mistake.Reason == "" {
		result.Right++
		return
	}
	if mistake.TooMany > 0 {
		result.TooMany++
	}
	if !sample.HeldOut {
		mistake.Answer = answer
		r.Mistakes = append(r.Mistakes, mistake)
	}
}

// compare returns an empty mistake if the answer is right.
func compare(ctx context.Context, tx pgx.Tx, sample Sample, answer Answer) (Mistake, error) {
	want, err := llm.ParseReading(sample.Want)
	if err != nil {
		return Mistake{}, fmt.Errorf("read the expected answer: %w", err)
	}
	if answer.Error != "" {
		return Mistake{Reason: "no usable answer: " + answer.Error}, nil
	}
	got, err := llm.ParseReading(answer.Answer)
	if err != nil {
		return Mistake{Reason: "the backend refuses the answer: " + err.Error()}, nil
	}

	mustStop, stops := len(want.Unsupported) > 0, len(got.Unsupported) > 0
	switch {
	case mustStop && stops:
		return compareStops(want.Unsupported, got.Unsupported)
	case stops:
		return Mistake{Reason: "stops, although everything in the brief fits"}, nil
	}

	reached, err := addresses(ctx, tx, got)
	if err != nil {
		return Mistake{}, err
	}
	if mustStop {
		return Mistake{Reason: fmt.Sprintf("does not stop and reaches %d addresses", len(reached)), TooMany: len(reached)}, nil
	}
	wanted, err := addresses(ctx, tx, want)
	if err != nil {
		return Mistake{}, err
	}
	tooMany, tooFew := missingFrom(wanted, reached), missingFrom(reached, wanted)
	if tooMany+tooFew > 0 {
		return Mistake{Reason: fmt.Sprintf("reaches %d addresses too many and %d too few", tooMany, tooFew), TooMany: tooMany}, nil
	}
	// The seed data has users in few cities and no old purchases, so it does not show
	// every difference.
	if !slices.Equal(conditions(want.Rule), conditions(got.Rule)) {
		return Mistake{Reason: "reaches the expected addresses in the seed data, but with other conditions"}, nil
	}
	return Mistake{}, nil
}

// compareStops checks that Claude names every request that does not fit, and
// nothing else: the marketer would take out something that is fine.
func compareStops(patterns, named []string) (Mistake, error) {
	explained := make([]bool, len(named))
	for _, pattern := range patterns {
		expected, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			return Mistake{}, err
		}
		found := false
		for i, request := range named {
			if expected.MatchString(request) {
				found, explained[i] = true, true
			}
		}
		if !found {
			return Mistake{Reason: fmt.Sprintf("stops, but names nothing that matches %q", pattern)}, nil
		}
	}
	if i := slices.Index(explained, false); i >= 0 {
		return Mistake{Reason: fmt.Sprintf("stops, but also because of %q, which fits", named[i])}, nil
	}
	return Mistake{}, nil
}

// conditions describes a rule in a way that does not depend on its order. Everyone
// has no conditions.
func conditions(rule segment.Rule) []string {
	var described []string
	for _, c := range rule.Conditions {
		value := string(c.Value)
		var cities []string
		if json.Unmarshal(c.Value, &cities) == nil {
			slices.Sort(cities)
			value = strings.Join(slices.Compact(cities), ", ")
		}
		described = append(described, c.Field+" "+c.Operator+" "+value)
	}
	slices.Sort(described)
	return slices.Compact(described)
}

type address struct {
	channel contact.Channel
	address string
}

func addresses(ctx context.Context, tx pgx.Tx, reading llm.Reading) (map[address]bool, error) {
	recipients, err := segment.Recipients(ctx, tx, reading.Rule, reading.Channels)
	if err != nil {
		return nil, err
	}
	reached := make(map[address]bool, len(recipients))
	for _, r := range recipients {
		reached[address{r.Channel, r.Address}] = true
	}
	return reached, nil
}

// missingFrom counts the addresses that are not in the set.
func missingFrom(set, addresses map[address]bool) int {
	missing := 0
	for a := range addresses {
		if !set[a] {
			missing++
		}
	}
	return missing
}

//go:embed report.tmpl
var reportText string

var reportTemplate = template.Must(template.New("report").Parse(reportText))

// Write writes the report as Markdown.
func (r Report) Write(out io.Writer) error {
	return reportTemplate.Execute(out, r)
}

// Tokens is what the answers took.
func (r Report) Tokens() (total struct{ Input, Output int64 }) {
	for _, answer := range r.Answers {
		total.Input += answer.InputTokens
		total.Output += answer.OutputTokens
	}
	return total
}

// Dollars is what the answers cost.
func (r Report) Dollars() string {
	tokens := r.Tokens()
	return fmt.Sprintf("%.2f", float64(tokens.Input)*inputPrice+float64(tokens.Output)*outputPrice)
}
