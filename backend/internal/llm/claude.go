package llm

import (
	"context"
	"fmt"
	"iter"
	"log/slog"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const (
	claudeModel = anthropic.ModelClaudeOpus5_6

	// claudeEffort is how thoroughly the model thinks. It is the default of the
	// model, written down here because the accuracy is measured with it.
	claudeEffort = anthropic.OutputConfigEffortMedium

	// The thinking counts as output too, so this is far more than the texts need.
	claudeMaxTokens = 16000

	// claudeTimeout covers one answer with the retries of the SDK. nginx waits
	// longer than two answers take, so the marketer gets our error and not one from
	// nginx.
	claudeTimeout = 2 * time.Minute
)

// Claude is the real model. It gets no tools and sees nothing but the brief and
// the instructions in prompt.go.
type Claude struct {
	// Used is told about every answer and its tokens, if it is set.
	Used func(model string, input, output int64)

	client  anthropic.Client
	timeout time.Duration
}

// NewClaude returns a model that uses the given API key.
func NewClaude(apiKey string, options ...option.RequestOption) Claude {
	options = append([]option.RequestOption{option.WithAPIKey(apiKey)}, options...)
	return Claude{client: anthropic.NewClient(options...), timeout: claudeTimeout}
}

// ReadBrief implements Model.
func (c Claude) ReadBrief(ctx context.Context, brief string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	response, err := c.client.Messages.New(ctx, claudeRequest(readingInstructions, readingSchema, userMessage(brief)))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	slog.Info("Claude read a brief", "stop_reason", response.StopReason,
		"input_tokens", response.Usage.InputTokens, "output_tokens", response.Usage.OutputTokens)
	c.count(readBriefCall, response.Model, response.Usage.InputTokens, response.Usage.OutputTokens)
	if err := checkStopReason(response.StopReason); err != nil {
		return nil, err
	}

	var answer strings.Builder
	for _, block := range response.Content {
		if text, ok := block.AsAny().(anthropic.TextBlock); ok {
			answer.WriteString(text.Text)
		}
	}
	return []byte(answer.String()), nil
}

// WriteContent implements Model.
func (c Claude) WriteContent(ctx context.Context, request ContentRequest) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		ctx, cancel := context.WithTimeout(ctx, c.timeout)
		defer cancel()

		stream := c.client.Messages.NewStreaming(ctx, claudeRequest(
			contentInstructions(request.Channels), contentSchema(request.Channels), contentMessages(request)...))
		defer stream.Close()

		var model anthropic.Model
		var stopReason anthropic.StopReason
		// The answer tells its tokens at the beginning and once more, or several times,
		// at the end. Each time they are the tokens so far.
		var input, output int64
		defer func() { c.count(writeContentCall, model, input, output) }()
		for stream.Next() {
			switch event := stream.Current().AsAny().(type) {
			case anthropic.MessageStartEvent:
				model = event.Message.Model
				input, output = event.Message.Usage.InputTokens, event.Message.Usage.OutputTokens
			case anthropic.ContentBlockDeltaEvent:
				if text, ok := event.Delta.AsAny().(anthropic.TextDelta); ok && !yield(text.Text, nil) {
					return
				}
			case anthropic.MessageDeltaEvent:
				stopReason = event.Delta.StopReason
				input, output = max(input, event.Usage.InputTokens), max(output, event.Usage.OutputTokens)
			}
		}
		if err := stream.Err(); err != nil {
			yield("", fmt.Errorf("%w: %w", ErrUnavailable, err))
			return
		}
		slog.Info("Claude wrote texts", "stop_reason", stopReason, "input_tokens", input, "output_tokens", output)
		if err := checkStopReason(stopReason); err != nil {
			yield("", err)
		}
	}
}

func (c Claude) count(call string, model anthropic.Model, input, output int64) {
	countTokens(call, input, output)
	if c.Used != nil && model != "" { // Without a model, there was no answer.
		c.Used(string(model), input, output)
	}
}

func claudeRequest(instructions string, schema map[string]any, messages ...anthropic.MessageParam) anthropic.MessageNewParams {
	return anthropic.MessageNewParams{
		Model:     claudeModel,
		MaxTokens: claudeMaxTokens,
		System:    []anthropic.TextBlockParam{{Text: instructions}},
		Messages:  messages,
		OutputConfig: anthropic.OutputConfigParam{
			Effort: claudeEffort,
			Format: anthropic.JSONOutputFormatParam{Schema: schema},
		},
	}
}

// contentMessages holds the brief and, on the second attempt, the first answer
// with the reason why it was rejected.
func contentMessages(request ContentRequest) []anthropic.MessageParam {
	messages := []anthropic.MessageParam{userMessage(request.Brief)}
	if request.Rejected == nil {
		return messages
	}
	// The API does not accept an empty message.
	if request.Rejected.Answer != "" {
		messages = append(messages, anthropic.NewAssistantMessage(anthropic.NewTextBlock(request.Rejected.Answer)))
	}
	return append(messages, userMessage(fmt.Sprintf(correction, request.Rejected.Reason)))
}

func userMessage(text string) anthropic.MessageParam {
	return anthropic.NewUserMessage(anthropic.NewTextBlock(text))
}

// checkStopReason accepts only an answer that Claude finished. Any other answer,
// such as a refusal or one that was cut off, does not have to match the schema.
func checkStopReason(reason anthropic.StopReason) error {
	if reason != anthropic.StopReasonEndTurn {
		return fmt.Errorf("Claude stopped without a complete answer: %q", reason)
	}
	return nil
}
