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
	"smartcampaign/internal/content"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/segment"
)

// Prices of Claude Opus 5.6 in dollars per token.
const (
	inputPrice  = 4.0 / 1e6
	outputPrice = 20.0 / 1e6
)

// Report says how well Claude read the samples and wrote texts for them.
type Report struct {
	HeldOut, Open Result
	// Mistakes and Texts are those of the samples that are not held out.
	Mistakes []Mistake
	Texts    []Written
	Answers  []Answer
}

// Result counts the samples of one kind.
type Result struct {
	Total, Right int
	// TooMany counts the mistakes that would send messages to people whom the brief
	// does not mean. They are worse than a campaign that stops without need.
	TooMany int
	// Texts counts the samples with texts, GoodTexts those without a mistake in them.
	Texts, GoodTexts int
}

// Written is what Claude wrote for a sample.
type Written struct {
	Brief string
	// Content is empty if Claude did not finish.
	Content  content.Content
	Mistakes []string
	// SentBack is why the backend did not accept the first try, if it did not.
	SentBack string
}

// Mistake is a sample that Claude read wrongly.
type Mistake struct {
	Answer Answer
	Reason string
	// TooMany is the number of addresses that would get a message by mistake.
	TooMany int
}

// Score compares the answers with what a person expects. A rule is right if it has the
// expected conditions, however they are ordered. The addresses that it reaches in the
// seed data show how bad a mistake is. For the texts see checkTexts.
func Score(ctx context.Context, pool *pgxpool.Pool, samples []Sample, answers []Answer) (Report, error) {
	var report Report
	all, err := questions(samples)
	if err != nil {
		return Report{}, err
	}
	// In one transaction, "the last 30 days" means the same for every rule.
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, q := range all {
			answer, err := q.find(answers)
			if err != nil {
				return err
			}
			report.Answers = append(report.Answers, answer)
			sample := samples[slices.IndexFunc(samples, func(s Sample) bool { return s.Brief == q.brief })]
			if q.call == writeCall {
				err = report.addTexts(sample, answer)
			} else {
				err = report.addRule(ctx, tx, sample, answer)
			}
			if err != nil {
				return fmt.Errorf("score the brief %q: %w", sample.Brief, err)
			}
		}
		return nil
	})
	return report, err
}

func (q question) find(answers []Answer) (Answer, error) {
	if i := slices.IndexFunc(answers, q.answeredBy); i >= 0 {
		return answers[i], nil
	}
	if slices.ContainsFunc(answers, func(a Answer) bool { return a.Brief == q.brief && a.Call == q.call }) {
		return Answer{}, fmt.Errorf("the answer to the brief %q belongs to another prompt, so Claude has to be asked again", q.brief)
	}
	return Answer{}, fmt.Errorf("there is no answer to the brief %q", q.brief)
}

func (r *Report) result(sample Sample) *Result {
	if sample.HeldOut {
		return &r.HeldOut
	}
	return &r.Open
}

func (r *Report) addTexts(sample Sample, answer Answer) error {
	written := Written{Brief: sample.Brief}
	if answer.Rejected != nil {
		written.SentBack = answer.Rejected.Reason
	}
	if answer.Error != "" {
		written.Mistakes = []string{"no usable answer: " + answer.Error}
	} else if err := json.Unmarshal(answer.Answer, &written.Content); err != nil {
		return fmt.Errorf("read the texts: %w", err)
	} else if written.Mistakes, err = checkTexts(sample, written.Content); err != nil {
		return err
	}
	result := r.result(sample)
	result.Texts++
	if len(written.Mistakes) == 0 {
		result.GoodTexts++
	}
	if !sample.HeldOut {
		r.Texts = append(r.Texts, written)
	}
	return nil
}

func (r *Report) addRule(ctx context.Context, tx pgx.Tx, sample Sample, answer Answer) error {
	mistake, err := compare(ctx, tx, sample, answer)
	if err != nil {
		return err
	}
	result := r.result(sample)
	result.Total++
	if mistake.Reason == "" {
		result.Right++
		return nil
	}
	if mistake.TooMany > 0 {
		result.TooMany++
	}
	if !sample.HeldOut {
		mistake.Answer = answer
		r.Mistakes = append(r.Mistakes, mistake)
	}
	return nil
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

// Calls is how often Claude was asked for the answers.
func (r Report) Calls() int {
	return len(r.Answers) + r.SentBack()
}

// TextCount is the number of samples that Claude wrote texts for.
func (r Report) TextCount() int { return r.HeldOut.Texts + r.Open.Texts }

// SentBack counts the texts that the backend did not accept at the first try.
func (r Report) SentBack() (count int) {
	for _, answer := range r.Answers {
		if answer.Rejected != nil {
			count++
		}
	}
	return count
}

// Asked returns the day of the answers, or the first and the last one.
func (r Report) Asked() string {
	first, last := r.Answers[0].AskedAt, r.Answers[0].AskedAt
	for _, answer := range r.Answers {
		if answer.AskedAt.Before(first) {
			first = answer.AskedAt
		}
		if answer.AskedAt.After(last) {
			last = answer.AskedAt
		}
	}
	const day = "2 January 2006"
	if first.Format(day) == last.Format(day) {
		return "on " + first.Format(day)
	}
	return "between " + first.Format(day) + " and " + last.Format(day)
}

// Dollars is what the answers cost.
func (r Report) Dollars() string {
	tokens := r.Tokens()
	return fmt.Sprintf("%.2f", float64(tokens.Input)*inputPrice+float64(tokens.Output)*outputPrice)
}
