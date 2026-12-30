package eval

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/seed"
	"smartcampaign/internal/segment"
)

// The samples are the yardstick, so they have to be sound themselves. If a
// condition or a city made no difference in the seed data, nobody would notice that
// Claude lost it.
func TestSamplesMeasureEveryCondition(t *testing.T) {
	pool := seeded(t)
	samples, err := Samples()
	if err != nil {
		t.Fatalf("Samples: %v", err)
	}

	heldOut, seen := 0, map[string]bool{}
	for _, sample := range samples {
		if sample.HeldOut {
			heldOut++
		}
		if length := utf8.RuneCountInString(sample.Brief); seen[sample.Brief] || length == 0 || length > 1000 {
			t.Errorf("brief %q is repeated or has the wrong length", sample.Brief)
		}
		seen[sample.Brief] = true

		want, err := llm.ParseReading(sample.Want)
		if err != nil {
			t.Errorf("%q: %v", sample.Brief, err)
			continue
		}
		for _, pattern := range want.Unsupported {
			if _, err := regexp.Compile(pattern); err != nil {
				t.Errorf("%q: %v", sample.Brief, err)
			}
		}
		if len(want.Unsupported) > 0 {
			continue
		}

		all := reach(t, pool, want)
		for _, channel := range want.Channels {
			if all[channel] == 0 {
				t.Errorf("%q reaches nobody by %s", sample.Brief, channel)
			}
		}
		for i, condition := range want.Rule.Conditions {
			if condition.Field == "city" {
				var cities []string
				if err := json.Unmarshal(condition.Value, &cities); err != nil {
					t.Fatalf("read the cities: %v", err)
				}
				for _, city := range cities {
					in := segment.Condition{Field: "city", Operator: "in", Value: jsontext.Value(fmt.Sprintf("[%q]", city))}
					only := llm.Reading{Rule: segment.Rule{Conditions: []segment.Condition{in}}, Channels: want.Channels}
					if len(reach(t, pool, only)) == 0 {
						t.Errorf("%q: the seed data has nobody in %s", sample.Brief, city)
					}
				}
			}
			without := want
			without.Rule.Conditions = append(append([]segment.Condition{}, want.Rule.Conditions[:i]...), want.Rule.Conditions[i+1:]...)
			without.Rule.AllUsers = len(without.Rule.Conditions) == 0
			if fmt.Sprint(reach(t, pool, without)) == fmt.Sprint(all) {
				t.Errorf("%q: losing the condition on %s %s changes nothing", sample.Brief, condition.Field, condition.Operator)
			}
		}
	}
	if len(samples) != 30 || heldOut != 10 {
		t.Errorf("%d samples, %d of them held out, want 30 and 10", len(samples), heldOut)
	}
}

const (
	istanbul = `{"field":"city","operator":"in","value":["İstanbul"]}`
	bought   = `{"field":"purchase","operator":"in_last_days","value":30}`
	noYear   = `{"field":"purchase","operator":"not_in_last_days","value":365}`
)

func fits(channels string, conditions ...string) jsontext.Value {
	return jsontext.Value(`{"unsupported":[],"rule":{"conditions":[` + strings.Join(conditions, ",") + `]},"channels":[` + channels + `]}`)
}

func TestScore(t *testing.T) {
	pool := seeded(t)
	stop := jsontext.Value(`{"unsupported":["VIP","yaş|yıl"]}`)

	tests := map[string]struct {
		want        jsontext.Value
		answer      Answer
		wantReason  string // Empty if the answer is right.
		wantTooMany bool
	}{
		"the same rule, written differently": {want: fits(`"sms"`, bought, `{"field":"city","operator":"in","value":["Ankara","Bursa"]}`),
			answer: Answer{Answer: fits(`"sms"`, `{"field":"city","operator":"in","value":["Bursa","Ankara"]}`, bought, bought)}},
		// The seed data shows neither of these two mistakes.
		"a city without users as well": {want: fits(`"sms"`, istanbul),
			answer: Answer{Answer: fits(`"sms"`, `{"field":"city","operator":"in","value":["İstanbul","Yalova"]}`)}, wantReason: "other conditions"},
		"a shorter time without purchases": {want: fits(`"sms"`, noYear),
			answer: Answer{Answer: fits(`"sms"`, strings.Replace(noYear, "365", "200", 1))}, wantReason: "other conditions"},
		"a lost condition": {want: fits(`"sms"`, istanbul, bought),
			answer: Answer{Answer: fits(`"sms"`, istanbul)}, wantReason: "too many and 0 too few", wantTooMany: true},
		"an invented condition": {want: fits(`"sms"`, istanbul),
			answer: Answer{Answer: fits(`"sms"`, istanbul, bought)}, wantReason: "reaches 0 addresses too many"},
		"another channel as well": {want: fits(`"sms"`, istanbul),
			answer: Answer{Answer: fits(`"sms","email"`, istanbul)}, wantReason: "too many and 0 too few", wantTooMany: true},
		"a needless stop": {want: fits(`"sms"`, istanbul),
			answer: Answer{Answer: jsontext.Value(`{"unsupported":["İstanbul"]}`)}, wantReason: "stops, although"},
		"a stop that names everything": {want: stop,
			answer: Answer{Answer: jsontext.Value(`{"unsupported":["vip müşteri koşulu","25 yaş altı"]}`)}},
		"a stop that names only one of two": {want: stop,
			answer: Answer{Answer: jsontext.Value(`{"unsupported":["VIP müşteri koşulu"]}`)}, wantReason: `"yaş|yıl"`},
		"a stop that names something that fits": {want: stop,
			answer: Answer{Answer: jsontext.Value(`{"unsupported":["VIP müşteri koşulu","25 yaş altı","Ankara"]}`)}, wantReason: `"Ankara", which fits`},
		"no stop": {want: stop,
			answer: Answer{Answer: fits(`"sms"`, istanbul)}, wantReason: "does not stop", wantTooMany: true},
		"a rule that the backend refuses": {want: stop,
			answer: Answer{Answer: fits(`"sms"`)}, wantReason: "refuses"},
		"an unfinished answer": {want: stop,
			answer: Answer{Error: "refusal"}, wantReason: "refusal"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			tt.answer.Brief, tt.answer.Prompt = "brief", llm.ReadingPrompt()
			report, err := Score(t.Context(), pool, []Sample{{Brief: "brief", Want: tt.want}}, []Answer{tt.answer})
			if err != nil {
				t.Fatalf("Score: %v", err)
			}

			want := Result{Total: 1}
			reason := ""
			if len(report.Mistakes) > 0 {
				reason = report.Mistakes[0].Reason
			}
			if tt.wantReason == "" {
				want.Right = 1
			}
			if tt.wantTooMany {
				want.TooMany = 1
			}
			if report.Open != want || !strings.Contains(reason, tt.wantReason) || (reason == "") != (tt.wantReason == "") {
				t.Errorf("result = %+v, reason = %q, want %+v and %q", report.Open, reason, want, tt.wantReason)
			}
		})
	}
}

// Otherwise the report would speak of briefs or of a prompt that Claude never saw.
func TestScoreRefusesOutdatedAnswers(t *testing.T) {
	pool := dbtest.New(t)
	samples := []Sample{{Brief: "brief", Want: fits(`"sms"`, istanbul)}}
	for want, answer := range map[string]Answer{
		"no answer":      {Brief: "another brief", Answer: samples[0].Want, Prompt: llm.ReadingPrompt()},
		"another prompt": {Brief: "brief", Answer: samples[0].Want, Prompt: "older"},
	} {
		if _, err := Score(t.Context(), pool, samples, []Answer{answer}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Score returned %v, want an error about %s", err, want)
		}
	}
}

func TestReportHidesMistakesInHeldOutSamples(t *testing.T) {
	samples := []Sample{
		{Brief: "gizli brief", HeldOut: true, Want: fits(`"sms"`, istanbul)},
		{Brief: "açık brief", Want: fits(`"sms"`, istanbul)},
	}
	wrong := fits(`"sms"`, bought)
	prompt := llm.ReadingPrompt()
	answers := []Answer{
		{Brief: "açık brief", Answer: wrong, Prompt: prompt, Model: "claude-opus-5-6", InputTokens: 100_000, OutputTokens: 5_000},
		{Brief: "gizli brief", Answer: wrong, Prompt: prompt, Model: "claude-opus-5-6", InputTokens: 150_000, OutputTokens: 0},
	}
	report, err := Score(t.Context(), seeded(t), samples, answers)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	var text strings.Builder
	if err := report.Write(&text); err != nil {
		t.Fatalf("Write: %v", err)
	}

	for _, want := range []string{"**0 of 1** | 1 |", "| 0 of 1 | 1 |", `- "açık brief"`, "claude-opus-5-6", "250000 input", "about 1.10 dollars"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("the report does not contain %q", want)
		}
	}
	if strings.Contains(text.String(), "gizli brief") {
		t.Error("the report shows a mistake in a held-out brief")
	}
	if t.Failed() {
		t.Log(text.String())
	}
}

// api stands in for the API of Claude. It answers a brief that is a number after
// that many milliseconds. Its first texts are always too long.
func api(t *testing.T, mostAtOnce *atomic.Int32) []option.RequestOption {
	var running atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mostAtOnce.Store(max(mostAtOnce.Load(), running.Add(1)))
		defer running.Add(-1)

		var request struct {
			Stream   bool
			Messages []struct {
				Content []struct{ Text string } `json:"content"`
			} `json:"messages"`
		}
		if err := json.UnmarshalRead(r.Body, &request, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Errorf("read request: %v", err)
			return
		}
		if request.Stream {
			sms := "Kısa"
			if len(request.Messages) == 1 {
				sms = strings.Repeat("Uzun ", 40)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, `event: message_start
data: {"type":"message_start","message":{"id":"1","type":"message","role":"assistant","model":"claude-opus-5-6","content":[],"usage":{"input_tokens":70,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"{\"sms\":\"%s\"}"}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":30}}

`, sms)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		stopReason := "end_turn"
		switch brief := request.Messages[0].Content[0].Text; brief {
		case "wrong key":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid"}}`)
			return
		case "refuse":
			stopReason = "refusal"
		default:
			delay, _ := time.ParseDuration(brief + "ms")
			time.Sleep(delay)
		}
		_, _ = fmt.Fprintf(w, `{"id":"1","type":"message","role":"assistant","model":"claude-opus-5-6","stop_reason":%q,
			"content":[{"type":"text","text":"{\"unsupported\":[\"x\"]}"}],"usage":{"input_tokens":100,"output_tokens":20}}`, stopReason)
	}))
	t.Cleanup(server.Close)
	return []option.RequestOption{option.WithBaseURL(server.URL), option.WithMaxRetries(0)}
}

func TestAskWritesAnswersInOrder(t *testing.T) {
	samples := []Sample{{Brief: "40"}, {Brief: "refuse"}}
	for i := range 18 {
		samples = append(samples, Sample{Brief: fmt.Sprint(20 - i)})
	}
	var out strings.Builder
	var mostAtOnce atomic.Int32

	if err := Ask(t.Context(), &out, samples, nil, "key", api(t, &mostAtOnce)...); err != nil {
		t.Fatalf("Ask: %v", err)
	}

	answers, err := ReadAnswers(strings.NewReader(out.String()))
	if err != nil {
		t.Fatalf("ReadAnswers: %v", err)
	}
	if len(answers) != len(samples) || strings.Count(out.String(), "\n") != len(samples) {
		t.Fatalf("%d answers to %d samples:\n%s", len(answers), len(samples), out.String())
	}
	for i, answer := range answers {
		if answer.Brief != samples[i].Brief || answer.Prompt != llm.ReadingPrompt() || answer.Model != "claude-opus-5-6" || answer.AskedAt.IsZero() ||
			answer.InputTokens != 100 || answer.OutputTokens != 20 {
			t.Errorf("answer %d = %+v", i, answer)
		}
		if refused := answer.Brief == "refuse"; refused != strings.Contains(answer.Error, "refusal") ||
			refused != (string(answer.Answer) != `{"unsupported":["x"]}`) {
			t.Errorf("answer %d = %s, error %q", i, answer.Answer, answer.Error)
		}
	}
	if mostAtOnce.Load() > parallelCalls {
		t.Errorf("%d calls at once, want at most %d", mostAtOnce.Load(), parallelCalls)
	}
}

// A failed call says nothing about Claude, so it must not count as a mistake. The
// answers that were paid for are kept.
func TestAskFailsWithoutAnAnswer(t *testing.T) {
	var out strings.Builder
	err := Ask(t.Context(), &out, []Sample{{Brief: "1"}, {Brief: "wrong key"}, {Brief: "2"}}, nil, "key", api(t, new(atomic.Int32))...)
	if err == nil || !strings.Contains(err.Error(), "1 of 3 questions") {
		t.Errorf("Ask returned %v", err)
	}
	if answers, err := ReadAnswers(strings.NewReader(out.String())); err != nil || len(answers) != 2 {
		t.Errorf("answers = %+v, %v, want the two others", answers, err)
	}
}

// The texts are what the marketer would get: Claude may correct them once.
func TestAskWritesTexts(t *testing.T) {
	samples := []Sample{{Brief: "1", Want: fits(`"sms"`, istanbul), Texts: &Texts{Say: []string{"kısa"}}}}
	var out strings.Builder
	if err := Ask(t.Context(), &out, samples, nil, "key", api(t, new(atomic.Int32))...); err != nil {
		t.Fatalf("Ask: %v", err)
	}

	answers, err := ReadAnswers(strings.NewReader(out.String()))
	if err != nil || len(answers) != 2 {
		t.Fatalf("ReadAnswers = %+v, %v, want 2 answers", answers, err)
	}
	texts := answers[1]
	if answers[0].Call != "" || answers[0].Rejected != nil || texts.Call != writeCall {
		t.Errorf("calls = %+v", answers)
	}
	// Whoever improves the prompt wants to know what was wrong with the first try.
	if texts.Rejected == nil || texts.Rejected.Reason != "sms: too_long" || !strings.Contains(texts.Rejected.Answer, "Uzun Uzun") {
		t.Errorf("rejected = %+v, want the first try", texts.Rejected)
	}
	if string(texts.Answer) != `{"sms":"Kısa","email_subject":"","email_body":""}` || texts.Error != "" {
		t.Errorf("texts = %s, error %q", texts.Answer, texts.Error)
	}
	if texts.InputTokens != 140 || texts.OutputTokens != 60 || texts.Model != "claude-opus-5-6" ||
		texts.Prompt != llm.ContentPrompt([]contact.Channel{contact.SMS}) {
		t.Errorf("texts = %+v", texts)
	}
}

// Every answer costs money, so nobody pays twice for the same one.
func TestAskKeepsKnownAnswers(t *testing.T) {
	want := fits(`"sms"`, istanbul)
	samples := []Sample{{Brief: "1", Want: want, Texts: &Texts{Say: []string{"a"}}}, {Brief: "2"}, {Brief: "wrong key"}}
	prompt := llm.ReadingPrompt()
	known := []Answer{
		{Brief: "a brief that is gone", Answer: want, Prompt: prompt},
		{Brief: "2", Answer: want, Prompt: "older"},
		{Brief: "1", Call: writeCall, Error: "refusal", Prompt: llm.ContentPrompt([]contact.Channel{contact.SMS})},
		{Brief: "wrong key", Answer: want, Prompt: prompt},
		{Brief: "1", Answer: want, Prompt: prompt},
	}
	var out strings.Builder

	if err := Ask(t.Context(), &out, samples, known, "key", api(t, new(atomic.Int32))...); err != nil {
		t.Fatalf("Ask: %v", err)
	}

	answers, err := ReadAnswers(strings.NewReader(out.String()))
	if err != nil {
		t.Fatalf("ReadAnswers: %v", err)
	}
	var got []string
	for _, answer := range answers {
		paid := "known"
		if answer.InputTokens > 0 {
			paid = "asked"
		}
		got = append(got, strings.TrimSpace(answer.Brief+" "+answer.Call)+" "+paid)
	}
	// If a later question fails, the known answers are already there.
	if want := "1 known, wrong key known, 1 write known, 2 asked"; strings.Join(got, ", ") != want {
		t.Errorf("answers = %s, want %s", strings.Join(got, ", "), want)
	}
}

func seeded(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := seed.Load(t.Context(), pool, time.Now()); err != nil {
		t.Fatalf("load the seed data: %v", err)
	}
	return pool
}

// reach counts the addresses that a reading reaches.
func reach(t *testing.T, pool *pgxpool.Pool, reading llm.Reading) map[contact.Channel]int {
	t.Helper()
	counts := map[contact.Channel]int{}
	err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
		reached, err := addresses(t.Context(), tx, reading)
		for a := range reached {
			counts[a.channel]++
		}
		return err
	})
	if err != nil {
		t.Fatalf("addresses: %v", err)
	}
	return counts
}
