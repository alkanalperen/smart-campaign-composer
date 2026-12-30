package llm

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"math"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
	"smartcampaign/internal/metrics/metricstest"
)

func TestEveryAnswerIsMeasured(t *testing.T) {
	gone := fmt.Errorf("%w: overloaded", ErrUnavailable)
	read := func(model Model) func() {
		return func() { _, _ = ReadBrief(t.Context(), model, "") }
	}
	write := func(model Model) func() {
		return func() {
			_, _ = WriteContent(t.Context(), model, "", []contact.Channel{contact.SMS}, tooLong, func(content.Content) {})
		}
	}

	tests := map[string]struct {
		call string
		ask  func()
		want map[string]float64
	}{
		"a rule":                        {"read_brief", read(answer(`{"rule":` + van + `,"channels":["sms"],"unsupported":[]}`)), map[string]float64{"accepted": 1}},
		"a request that is unsupported": {"read_brief", read(answer(`{"unsupported":["VIP"]}`)), map[string]float64{"accepted": 1}},
		"a rule that is not valid":      {"read_brief", read(answer(`{"unsupported":[]}`)), map[string]float64{"rejected": 1}},
		"an unfinished answer":          {"read_brief", read(failing{err: errors.New("max_tokens")}), map[string]float64{"rejected": 1}},
		"no answer":                     {"read_brief", read(failing{err: gone}), map[string]float64{"unavailable": 1}},
		// The marketer closed the page. That says nothing about Claude.
		"nobody is waiting":       {"read_brief", read(failing{err: fmt.Errorf("%w: %w", ErrUnavailable, context.Canceled)}), map[string]float64{"cancelled": 1}},
		"texts at the second try": {"write_content", write(&writer{answers: []string{`{"sms":"çok uzun"}`, `{"sms":"kısa"}`}}), map[string]float64{"rejected": 1, "accepted": 1}},
		"texts with a problem":    {"write_content", write(&writer{answers: []string{`{"sms":"çok uzun"}`, `{"sms":"çok uzun"}`}}), map[string]float64{"rejected": 2}},
		"no JSON":                 {"write_content", write(&writer{answers: []string{"merhaba", "merhaba"}}), map[string]float64{"rejected": 2}},
		"no texts":                {"write_content", write(&writer{answers: []string{""}, err: gone}), map[string]float64{"unavailable": 1}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			count := func() map[string]float64 {
				counts := map[string]float64{}
				for _, call := range []string{"read_brief", "write_content"} {
					for _, outcome := range []string{"accepted", "rejected", "unavailable", "cancelled"} {
						counts[call+" "+outcome], _ = metricstest.Read(t, "campaign_llm_answer_duration_seconds", call, outcome)
					}
				}
				return counts
			}
			before := count()

			tt.ask()

			got, want := map[string]float64{}, map[string]float64{}
			for key, value := range count() {
				if value != before[key] {
					got[key] = value - before[key]
				}
			}
			for outcome, value := range tt.want {
				want[tt.call+" "+outcome] = value
			}
			if !maps.Equal(got, want) {
				t.Errorf("counted %v, want %v", got, want)
			}
		})
	}
}

// synctest runs on a fake clock, so the times are exact. The second try must not count
// the time of the first one again.
func TestAnswersAreMeasuredOneByOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		seconds := func() map[string]float64 {
			sums := map[string]float64{}
			for _, key := range []string{"read_brief accepted", "write_content rejected", "write_content accepted"} {
				call, outcome, _ := strings.Cut(key, " ")
				_, sums[key] = metricstest.Read(t, "campaign_llm_answer_duration_seconds", call, outcome)
			}
			return sums
		}
		before := seconds()

		if _, err := ReadBrief(t.Context(), slow{answer(`{"unsupported":["VIP"]}`)}, ""); err != nil {
			t.Fatalf("ReadBrief: %v", err)
		}
		texts := &writer{answers: []string{`{"sms":"çok uzun"}`, `{"sms":"kısa"}`}}
		if _, err := WriteContent(t.Context(), slow{texts}, "", nil, tooLong, func(content.Content) {}); err != nil {
			t.Fatalf("WriteContent: %v", err)
		}

		for key, sum := range seconds() {
			if took := sum - before[key]; math.Abs(took-3) > 0.001 {
				t.Errorf("%s: measured %v seconds, want 3", key, took)
			}
		}
	})
}

// slow is a model that thinks for 3 seconds first.
type slow struct{ Model }

func (s slow) ReadBrief(ctx context.Context, brief string) ([]byte, error) {
	time.Sleep(3 * time.Second)
	return s.Model.ReadBrief(ctx, brief)
}

func (s slow) WriteContent(ctx context.Context, request ContentRequest) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		time.Sleep(3 * time.Second)
		s.Model.WriteContent(ctx, request)(yield)
	}
}

func TestClaudeCountsTokens(t *testing.T) {
	// A stream tells the number of tokens at the beginning and may repeat it later.
	// Each time it is the number so far.
	texts := strings.Replace(stream("end_turn", `{"sms":"Selam"}`), `"usage":{"input_tokens":1,`, `"usage":{"input_tokens":700,`, 1)
	soFar := `{"type":"message_delta","delta":{"stop_reason":null,"stop_sequence":null},"usage":{"output_tokens":4}}`
	texts = strings.Replace(texts, "event: message_delta\n", "event: message_delta\ndata: "+soFar+"\n\nevent: message_delta\n", 1)
	beginning, _, _ := strings.Cut(texts, "event: message_delta")

	tests := map[string]struct {
		answer                string
		ask                   func(Claude) error
		wantInput, wantOutput float64
	}{
		"read_brief":    {recordedReading, func(c Claude) error { _, err := c.ReadBrief(t.Context(), ""); return err }, 2555, 116},
		"write_content": {texts, func(c Claude) error { return write(t.Context(), c) }, 700, 9},
	}
	// Tokens are paid for even if the answer is of no use.
	for _, call := range []string{"read_brief", "write_content"} {
		unfinished := tests[call]
		unfinished.answer = strings.Replace(unfinished.answer, `"end_turn"`, `"max_tokens"`, 1)
		tests[call+" unfinished"] = unfinished
	}
	lost := tests["write_content"]
	lost.answer, lost.wantOutput = beginning, 1
	tests["write_content breaks off"] = lost
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			call, problem, _ := strings.Cut(name, " ")
			tokens := func(direction string) float64 {
				_, sum := metricstest.Read(t, "campaign_llm_tokens_total", call, direction)
				return sum
			}
			input, output := tokens("input"), tokens("output")

			api := &claudeAPI{answer: tt.answer, breaksOff: problem == "breaks off"}
			if err := tt.ask(api.connect(t)); (err != nil) != (problem != "") {
				t.Fatalf("Claude returned %v", err)
			}

			if input, output = tokens("input")-input, tokens("output")-output; input != tt.wantInput || output != tt.wantOutput {
				t.Errorf("counted %v and %v tokens, want %v and %v", input, output, tt.wantInput, tt.wantOutput)
			}
		})
	}
}
