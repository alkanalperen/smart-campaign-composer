package llm

import (
	"context"
	"errors"
	"iter"
	"strings"
	"testing"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
)

// writer gives one answer per attempt, one byte at a time, so that the stream
// breaks off at every possible place.
type writer struct {
	Model
	answers  []string
	err      error
	requests []ContentRequest
}

func (w *writer) WriteContent(_ context.Context, request ContentRequest) iter.Seq2[string, error] {
	w.requests = append(w.requests, request)
	return func(yield func(string, error) bool) {
		answer := w.answers[len(w.requests)-1]
		for i := range len(answer) {
			if !yield(answer[i:i+1], nil) {
				return
			}
		}
		if w.err != nil {
			yield("", w.err)
		}
	}
}

// tooLong is a check that rejects an SMS of more than 5 bytes.
func tooLong(c content.Content) []content.Problem {
	if len(c.SMS) > 5 {
		return []content.Problem{{Field: "sms", Code: content.TooLong}}
	}
	return nil
}

func TestWriteContentShowsTextAsItGrows(t *testing.T) {
	model := &writer{answers: []string{`{"sms":"a\n\"\u015f😀","email_subject":"{\"","email_body":"b"}`}}
	var shown []content.Content

	got, err := WriteContent(t.Context(), model, "", nil,
		func(content.Content) []content.Problem { return nil },
		func(c content.Content) { shown = append(shown, c) })
	if err != nil {
		t.Fatalf("WriteContent: %v", err)
	}

	want := content.Content{SMS: "a\n\"ş😀", EmailSubject: `{"`, EmailBody: "b"}
	if got != want {
		t.Errorf("content = %+q, want %+q", got, want)
	}
	if len(shown) != 8 || shown[0] != (content.Content{SMS: "a"}) || shown[7] != want {
		t.Errorf("shown = %+q, want 8 steps from the first letter to the whole text", shown)
	}
	for _, c := range shown {
		if !strings.HasPrefix(want.SMS, c.SMS) || !strings.HasPrefix(want.EmailSubject, c.EmailSubject) {
			t.Errorf("shown text %+q is not the beginning of the final text", c)
		}
	}
	if len(model.requests) != 1 {
		t.Errorf("the model was asked %d times, want once", len(model.requests))
	}
}

func TestWriteContentGivesSecondChance(t *testing.T) {
	const good = `{"sms":"kısa","email_subject":"","email_body":""}`

	tests := map[string]struct{ first, wantReason string }{
		"text with a problem": {`{"sms":"çok uzun","email_subject":"","email_body":""}`, "sms: too_long"},
		"not JSON":            {`İşte metin: merhaba`, "invalid JSON"},
		"unknown key":         {`{"sms":"a","push":"b"}`, `"push"`},
		"breaks off":          {`{"sms":"a`, "invalid JSON"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			model := &writer{answers: []string{tt.first, good}}

			got, err := WriteContent(t.Context(), model, "brief", []contact.Channel{contact.SMS}, tooLong, func(content.Content) {})
			if err != nil {
				t.Fatalf("WriteContent: %v", err)
			}
			if got.SMS != "kısa" {
				t.Errorf("SMS = %q, want the second answer", got.SMS)
			}
			second := model.requests[1]
			if second.Brief != "brief" || second.Rejected == nil || second.Rejected.Answer != tt.first ||
				!strings.Contains(second.Rejected.Reason, tt.wantReason) {
				t.Errorf("second request = %+v, rejected = %+v", second, second.Rejected)
			}
		})
	}
}

func TestWriteContentStopsAfterSecondAnswer(t *testing.T) {
	const long = `{"sms":"çok uzun"}`

	t.Run("a problem is left to the marketer", func(t *testing.T) {
		model := &writer{answers: []string{long, long}}
		got, err := WriteContent(t.Context(), model, "", nil, tooLong, func(content.Content) {})
		if err != nil || got.SMS != "çok uzun" {
			t.Errorf("WriteContent = %+v, %v, want the long text", got, err)
		}
	})
	t.Run("unreadable text is an error", func(t *testing.T) {
		model := &writer{answers: []string{long, "merhaba"}}
		if got, err := WriteContent(t.Context(), model, "", nil, tooLong, func(content.Content) {}); err == nil {
			t.Errorf("WriteContent = %+v, want an error", got)
		}
	})
}

func TestWriteContentReportsBrokenStream(t *testing.T) {
	want := errors.New("connection lost")
	model := &writer{answers: []string{`{"sms":"a`}, err: want}
	if _, err := WriteContent(t.Context(), model, "", nil, tooLong, func(content.Content) {}); !errors.Is(err, want) {
		t.Errorf("error = %v, want %v", err, want)
	}
}

func TestMockWritesValidContent(t *testing.T) {
	const cartBrief = "Son 30 günde sepetine ürün ekleyenlere %30 indirim hatırlatması gönder"

	// The texts go out as they are if nobody edits them, so they must not talk to
	// the marketer.
	const cartEmail = "Merhaba {{first_name}},\n\nSepetindeki ürünleri unutma. Bugün %30 indirim seni bekliyor.\n\nSevgiler"

	tests := map[string]struct {
		brief     string
		channels  []contact.Channel
		wantSMS   string
		wantEmail string
	}{
		"discount and cart": {cartBrief, []contact.Channel{contact.SMS, contact.Email},
			"Merhaba {{first_name}}, %30 indirim seni bekliyor! Sepetindeki ürünleri unutma. Kaçırma.", cartEmail},
		"nothing recognized": {"Bayram mesajı", []contact.Channel{contact.SMS},
			"Merhaba {{first_name}}, sana özel bir sürprizimiz var! Kaçırma.", ""},
		"email only": {cartBrief, []contact.Channel{contact.Email}, "", cartEmail},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var problems []content.Problem
			got, err := WriteContent(t.Context(), Mock{}, tt.brief, tt.channels, func(c content.Content) []content.Problem {
				problems, _ = c.Check(tt.channels, 20)
				return problems
			}, func(content.Content) {})
			if err != nil {
				t.Fatalf("WriteContent: %v", err)
			}
			if len(problems) > 0 {
				t.Errorf("problems = %v, want none", problems)
			}
			if got.SMS != tt.wantSMS {
				t.Errorf("SMS = %q, want %q", got.SMS, tt.wantSMS)
			}
			if got.EmailBody != tt.wantEmail {
				t.Errorf("email = %q, want %q", got.EmailBody, tt.wantEmail)
			}
		})
	}
}

func TestMockStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := WriteContent(ctx, Mock{Delay: 1 << 40}, "", nil, tooLong, func(content.Content) {})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want %v", err, context.Canceled)
	}
}
