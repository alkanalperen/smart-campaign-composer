package llm

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"testing"

	"smartcampaign/internal/contact"
)

// answer is a model that always returns the same text.
type answer string

func (a answer) ReadBrief(context.Context, string) ([]byte, error) { return []byte(a), nil }

func (answer) WriteContent(context.Context, ContentRequest) iter.Seq2[string, error] { return nil }

const van = `{"all_users":false,"conditions":[{"field":"city","operator":"in","value":["Van"]}]}`

func TestReadBriefAcceptsValidAnswer(t *testing.T) {
	reading, err := ReadBrief(t.Context(), answer(`{"rule":`+van+`,"channels":["email"],"unsupported":[]}`), "")
	if err != nil {
		t.Fatalf("ReadBrief: %v", err)
	}
	if len(reading.Rule.Conditions) != 1 || reading.Rule.Conditions[0].Field != "city" {
		t.Errorf("rule = %+v, want the condition on the city", reading.Rule)
	}
	if want := []contact.Channel{contact.Email}; !slices.Equal(reading.Channels, want) {
		t.Errorf("channels = %v, want %v", reading.Channels, want)
	}
}

// The rest of the rule must not be usable once a request did not fit. The request is
// shown to the marketer, so nothing in it may turn the line around.
func TestReadBriefDropsRuleWhenSomethingIsUnsupported(t *testing.T) {
	reading, err := ReadBrief(t.Context(), answer(`{"rule":`+van+`,"channels":["sms"],"unsupported":["\u202eVIP"]}`), "")
	if err != nil {
		t.Fatalf("ReadBrief: %v", err)
	}
	if !slices.Equal(reading.Unsupported, []string{"VIP"}) {
		t.Errorf("unsupported = %q, want VIP", reading.Unsupported)
	}
	if len(reading.Rule.Conditions) != 0 || len(reading.Channels) != 0 {
		t.Errorf("rule %+v and channels %v are still set", reading.Rule, reading.Channels)
	}
}

func TestReadBriefRejectsBadAnswer(t *testing.T) {
	tests := map[string]struct{ answer, wantError string }{
		"text instead of JSON":  {`Elbette! İşte kural:`, "check the model's reading"},
		"unknown key":           {`{"rule":` + van + `,"channels":["sms"],"unsupported":[],"sql":""}`, `"sql"`},
		"no rule":               {`{"channels":["sms"],"unsupported":[]}`, "segment rule"},
		"empty rule":            {`{"rule":{"all_users":false,"conditions":[]},"channels":["sms"],"unsupported":[]}`, "no conditions"},
		"no unsupported list":   {`{"rule":` + van + `,"channels":["sms"]}`, "unsupported requests is missing"},
		"null unsupported list": {`{"rule":` + van + `,"channels":["sms"],"unsupported":null}`, "unsupported requests is missing"},
		"no channel":            {`{"rule":` + van + `,"channels":[],"unsupported":[]}`, "no channel"},
		"unknown channel":       {`{"rule":` + van + `,"channels":["push"],"unsupported":[]}`, `unknown channel "push"`},
		"repeated channel":      {`{"rule":` + van + `,"channels":["sms","sms"],"unsupported":[]}`, "selected twice"},
		// The screen would stop the campaign without a reason.
		"blank request":     {`{"rule":` + van + `,"channels":["sms"],"unsupported":["VIP"," "]}`, "without text"},
		"invisible request": {`{"rule":` + van + `,"channels":["sms"],"unsupported":["\u200d\ufe0f\u2800"]}`, "without text"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			reading, err := ReadBrief(t.Context(), answer(tt.answer), "")
			if err == nil {
				t.Fatalf("ReadBrief accepted the answer: %+v", reading)
			}
			if !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantError)
			}
		})
	}
}

type failing struct {
	Model
	err error
}

func (f failing) ReadBrief(context.Context, string) ([]byte, error) { return nil, f.err }

func TestReadBriefReportsModelFailure(t *testing.T) {
	want := errors.New("overloaded")
	if _, err := ReadBrief(t.Context(), failing{err: want}, ""); !errors.Is(err, want) {
		t.Errorf("error = %v, want %v", err, want)
	}
}
