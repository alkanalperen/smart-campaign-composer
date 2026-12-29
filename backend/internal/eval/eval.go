// Package eval measures how well Claude reads briefs. Claude reads sample briefs,
// and its answers are compared with the answers that a person expects.
package eval

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"smartcampaign/internal/llm"
)

// parallelCalls keeps a run short and still far below the rate limits of the API.
const parallelCalls = 5

// Sample is a brief with the answer that a person expects.
type Sample struct {
	Brief string `json:"brief"`
	// HeldOut samples make the score. Their mistakes are counted but not shown, so
	// that nobody fits the prompt to them.
	HeldOut bool `json:"held_out"`
	// Want has the form of Claude's answer. Its unsupported requests are regular
	// expressions. Each has to match a request that Claude lists, and each request
	// that Claude lists has to match one of them.
	Want jsontext.Value `json:"want"`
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

// Answer is what Claude made of a sample.
type Answer struct {
	Brief  string         `json:"brief"`
	Answer jsontext.Value `json:"answer,omitzero"`
	// Error is set instead of Answer if Claude did not finish, for example because
	// it refused.
	Error string `json:"error,omitzero"`
	// Prompt is what llm.ReadingPrompt returned when Claude was asked.
	Prompt       string    `json:"prompt"`
	Model        string    `json:"model"`
	AskedAt      time.Time `json:"asked_at"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
}

// Ask lets Claude read the samples and writes one answer per line, in the order of
// the samples. An answer is written as soon as those before it are there, so an
// interrupted run keeps what was already paid for. Samples that the API gave no
// answer to are left out and make the run fail.
func Ask(ctx context.Context, out io.Writer, samples []Sample, apiKey string, options ...option.RequestOption) error {
	type result struct {
		answer Answer
		err    error
	}
	slots := make(chan struct{}, parallelCalls)
	results := make([]chan result, len(samples))
	for i, sample := range samples {
		results[i] = make(chan result, 1)
		go func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			answer, err := ask(ctx, sample.Brief, apiKey, options)
			results[i] <- result{answer, err}
		}()
	}

	var failures []error
	for _, received := range results {
		r := <-received
		if r.err != nil {
			failures = append(failures, r.err)
			continue
		}
		if err := json.MarshalWrite(out, r.answer); err != nil {
			return fmt.Errorf("write an answer: %w", err)
		}
		if _, err := io.WriteString(out, "\n"); err != nil {
			return fmt.Errorf("write an answer: %w", err)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%d of %d briefs got no answer, the first because of: %w", len(failures), len(samples), failures[0])
	}
	return nil
}

func ask(ctx context.Context, brief, apiKey string, options []option.RequestOption) (Answer, error) {
	answer := Answer{Brief: brief, Prompt: llm.ReadingPrompt(), AskedAt: time.Now().UTC().Truncate(time.Second)}
	options = append(slices.Clip(options), option.WithMiddleware(answer.countTokens))

	text, err := llm.NewClaude(apiKey, options...).ReadBrief(ctx, brief)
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

// countTokens reads the model and the tokens from a response on its way to the
// client.
func (a *Answer) countTokens(request *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	response, err := next(request)
	if err != nil {
		return response, err
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		return nil, err
	}
	response.Body = io.NopCloser(bytes.NewReader(body))

	var message struct {
		Model string `json:"model"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	// A response that is no message, such as an error, costs nothing.
	if json.Unmarshal(body, &message) == nil && message.Model != "" {
		a.Model = message.Model
		a.InputTokens += message.Usage.InputTokens
		a.OutputTokens += message.Usage.OutputTokens
	}
	return response, nil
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
