// Package eval measures how well Claude reads briefs and writes texts. Claude gets
// sample briefs, and its answers are compared with what a person expects.
package eval

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"iter"
	"slices"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
	"smartcampaign/internal/llm"
)

// parallelCalls keeps a run short and still far below the rate limits of the API.
const parallelCalls = 5

// Sample is a brief with the answers that a person expects.
type Sample struct {
	Brief string `json:"brief"`
	// HeldOut samples make the score. Their mistakes are counted but not shown, so
	// that nobody fits the prompt to them.
	HeldOut bool `json:"held_out"`
	// Want has the form of Claude's answer. Its unsupported requests are regular
	// expressions. Each has to match a request that Claude lists, and each request
	// that Claude lists has to match one of them.
	Want jsontext.Value `json:"want"`
	// Texts is missing if the campaign has to stop: nobody writes texts for it.
	Texts *Texts `json:"texts"`
}

// Texts is what a person expects of the texts, as regular expressions that ignore
// upper and lower case. What no text may contain is in texts.go.
type Texts struct {
	// Say has to be in the SMS and in the email.
	Say []string `json:"say"`
	// Avoid must be in neither of them, for example an internal detail of the brief.
	Avoid []string `json:"avoid"`
}

//go:embed briefs.json
var samplesFile []byte

// Samples returns the sample briefs.
func Samples() ([]Sample, error) {
	var samples []Sample
	if err := json.Unmarshal(samplesFile, &samples, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("read the sample briefs: %w", err)
	}
	return samples, nil
}

// writeCall marks the answers to the second call.
const writeCall = "write"

// Answer is what Claude made of a sample.
type Answer struct {
	Brief string `json:"brief"`
	// Call is empty if Claude read the brief, and writeCall if it wrote the texts.
	Call   string         `json:"call,omitzero"`
	Answer jsontext.Value `json:"answer,omitzero"`
	// Error is set instead of Answer if Claude did not finish, for example because
	// it refused.
	Error string `json:"error,omitzero"`
	// Rejected is the first try, if the backend sent the texts back.
	Rejected *llm.RejectedContent `json:"rejected,omitzero"`
	// Prompt is what llm.ReadingPrompt or llm.ContentPrompt returned when Claude was
	// asked.
	Prompt       string    `json:"prompt"`
	Model        string    `json:"model"`
	AskedAt      time.Time `json:"asked_at"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
}

// question is one call that a sample needs.
type question struct {
	brief, call, prompt string
	channels            []contact.Channel // For the texts.
}

// questions returns the calls for all samples. Texts are written for the channels
// that a person expects, so a brief that Claude read wrongly does not count twice.
func questions(samples []Sample) (all []question, err error) {
	var writing []question
	for _, sample := range samples {
		all = append(all, question{brief: sample.Brief, prompt: llm.ReadingPrompt()})
		if sample.Texts == nil {
			continue
		}
		want, err := llm.ParseReading(sample.Want)
		if err != nil {
			return nil, fmt.Errorf("read the expected answer to %q: %w", sample.Brief, err)
		}
		writing = append(writing, question{sample.Brief, writeCall, llm.ContentPrompt(want.Channels), want.Channels})
	}
	return append(all, writing...), nil
}

func (q question) answeredBy(a Answer) bool {
	return a.Brief == q.brief && a.Call == q.call && a.Prompt == q.prompt
}

// Ask lets Claude read the samples and write texts for them, and writes one answer
// per line. Answers of earlier runs cost nothing: those that still belong to the
// prompts are written first, and Claude is asked only for the rest. A question that
// the API gives no answer to is left out and makes the run fail.
func Ask(ctx context.Context, out io.Writer, samples []Sample, known []Answer, apiKey string, options ...option.RequestOption) error {
	all, err := questions(samples)
	if err != nil {
		return err
	}
	write := func(answer Answer) error {
		if err := json.MarshalWrite(out, answer); err != nil {
			return fmt.Errorf("write an answer: %w", err)
		}
		if _, err := io.WriteString(out, "\n"); err != nil {
			return fmt.Errorf("write an answer: %w", err)
		}
		return nil
	}
	var missing []question
	for _, q := range all {
		if i := slices.IndexFunc(known, q.answeredBy); i < 0 {
			missing = append(missing, q)
		} else if err := write(known[i]); err != nil {
			return err
		}
	}

	type result struct {
		answer Answer
		err    error
	}
	slots := make(chan struct{}, parallelCalls)
	results := make([]chan result, len(missing))
	for i, q := range missing {
		results[i] = make(chan result, 1)
		go func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			answer, err := q.ask(ctx, apiKey, options)
			results[i] <- result{answer, err}
		}()
	}

	var failures []error
	for _, received := range results {
		r := <-received
		if r.err != nil {
			failures = append(failures, r.err)
		} else if err := write(r.answer); err != nil {
			return err
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%d of %d questions got no answer, the first because of: %w", len(failures), len(missing), failures[0])
	}
	return nil
}

func (q question) ask(ctx context.Context, apiKey string, options []option.RequestOption) (Answer, error) {
	answer := Answer{Brief: q.brief, Call: q.call, Prompt: q.prompt, AskedAt: time.Now().UTC().Truncate(time.Second)}
	claude := llm.NewClaude(apiKey, options...)
	claude.Used = func(model string, input, output int64) {
		answer.Model = model
		answer.InputTokens += input
		answer.OutputTokens += output
	}

	var text []byte
	var err error
	if q.call == writeCall {
		model := &recorder{Model: claude}
		text, err = q.write(ctx, model)
		answer.Rejected = model.rejected
	} else {
		text, err = claude.ReadBrief(ctx, q.brief)
	}
	switch {
	case errors.Is(err, llm.ErrUnavailable):
		return Answer{}, err
	case err != nil:
		answer.Error = err.Error()
	case !jsontext.Value(text).IsValid():
		answer.Error = "the answer is not JSON"
	default:
		answer.Answer = text
	}
	return answer, nil
}

// write returns the texts as the marketer would get them: Claude has a second try,
// and what a screen does not show is gone.
func (q question) write(ctx context.Context, claude llm.Model) ([]byte, error) {
	check := func(c content.Content) []content.Problem {
		// No first name in the seed data is longer than the fallback, which counts
		// anyway.
		problems, _ := c.Clean(q.channels).Check(q.channels, 0)
		return problems
	}
	texts, err := llm.WriteContent(ctx, claude, q.brief, q.channels, check, func(content.Content) {})
	if err != nil {
		return nil, err
	}
	return json.Marshal(texts.Clean(q.channels))
}

// recorder is a model that remembers the texts that were sent back.
type recorder struct {
	llm.Model
	rejected *llm.RejectedContent
}

func (r *recorder) WriteContent(ctx context.Context, request llm.ContentRequest) iter.Seq2[string, error] {
	r.rejected = request.Rejected
	return r.Model.WriteContent(ctx, request)
}

// ReadAnswers reads what Ask has written.
func ReadAnswers(in io.Reader) ([]Answer, error) {
	var answers []Answer
	lines := jsontext.NewDecoder(in)
	for {
		var answer Answer
		err := json.UnmarshalDecode(lines, &answer, json.RejectUnknownMembers(true))
		if errors.Is(err, io.EOF) {
			return answers, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read the answers: %w", err)
		}
		answers = append(answers, answer)
	}
}
