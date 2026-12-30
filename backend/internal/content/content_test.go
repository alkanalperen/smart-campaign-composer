package content

import (
	"slices"
	"strings"
	"testing"

	"smartcampaign/internal/contact"
)

var both = []contact.Channel{contact.SMS, contact.Email}

func TestCheck(t *testing.T) {
	valid := Content{SMS: "Merhaba", EmailSubject: "Konu", EmailBody: "Metin"}
	with := func(change func(*Content)) Content {
		c := valid
		change(&c)
		return c
	}
	// The variable counts as 18 characters, the length of the fallback name.
	const name = "{{first_name}}"

	tests := map[string]struct {
		content Content
		want    []Problem
	}{
		"valid":                         {valid, nil},
		"longest SMS":                   {with(func(c *Content) { c.SMS = strings.Repeat("ş", 160) }), nil},
		"SMS too long":                  {with(func(c *Content) { c.SMS = strings.Repeat("ş", 161) }), []Problem{{"sms", TooLong}}},
		"longest SMS with a name":       {with(func(c *Content) { c.SMS = name + strings.Repeat("a", 142) }), nil},
		"SMS too long only with a name": {with(func(c *Content) { c.SMS = name + strings.Repeat("a", 143) }), []Problem{{"sms", TooLong}}},
		"every variable counts":         {with(func(c *Content) { c.SMS = name + name + strings.Repeat("a", 125) }), []Problem{{"sms", TooLong}}},
		"longest subject":               {with(func(c *Content) { c.EmailSubject = strings.Repeat("a", 80) }), nil},
		"subject too long":              {with(func(c *Content) { c.EmailSubject = strings.Repeat("a", 81) }), []Problem{{"email_subject", TooLong}}},
		"body too long":                 {with(func(c *Content) { c.EmailBody = strings.Repeat("a", 5001) }), []Problem{{"email_body", TooLong}}},
		"unknown variable":              {with(func(c *Content) { c.EmailBody = "Merhaba {{last_name}}" }), []Problem{{"email_body", UnknownVariable}}},
		"misspelled variable":           {with(func(c *Content) { c.SMS = "Merhaba {{ first_name }}" }), []Problem{{"sms", UnknownVariable}}},
		"half a variable":               {with(func(c *Content) { c.SMS = "Merhaba {{first_name}" }), []Problem{{"sms", UnknownVariable}}},
		"everything empty": {Content{SMS: " \n"}, []Problem{
			{"sms", Empty}, {"email_subject", Empty}, {"email_body", Empty}}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got, _ := tt.content.Check(both, 5); !slices.Equal(got, tt.want) {
				t.Errorf("problems = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCheckCountsLongestName(t *testing.T) {
	c := Content{SMS: "{{first_name}}!", EmailSubject: "Şşş"}

	_, lengths := c.Check(both, 30)

	if want := (Lengths{SMS: 31, EmailSubject: 3}); lengths != want {
		t.Errorf("lengths = %+v, want %+v", lengths, want)
	}
}

func TestCheckIgnoresUnusedChannels(t *testing.T) {
	smsOnly := []contact.Channel{contact.SMS}
	if problems, _ := (Content{SMS: "Merhaba"}).Check(smsOnly, 5); len(problems) > 0 {
		t.Errorf("problems = %v, want none", problems)
	}
	emailOnly := []contact.Channel{contact.Email}
	if problems, _ := (Content{EmailSubject: "Konu", EmailBody: "Metin"}).Check(emailOnly, 5); len(problems) > 0 {
		t.Errorf("problems = %v, want none", problems)
	}
}

func TestClean(t *testing.T) {
	dirty := Content{
		SMS:          "  Merhaba\r\nAyşe\x00\r%30\tindirim ",
		EmailSubject: "İndirim\r\nBcc: someone@example.com",
		EmailBody:    "Birinci\n\nİkinci\x1b[31m\n",
	}

	want := Content{
		SMS:          "Merhaba\nAyşe\n%30 indirim",
		EmailSubject: "İndirim Bcc: someone@example.com",
		EmailBody:    "Birinci\n\nİkinci[31m",
	}
	if got := dirty.Clean(both); got != want {
		t.Errorf("Clean = %+q, want %+q", got, want)
	}
	if got := dirty.Clean([]contact.Channel{contact.SMS}); got != (Content{SMS: want.SMS}) {
		t.Errorf("Clean for SMS only = %+q", got)
	}
	if got := dirty.Clean([]contact.Channel{contact.Email}); got.SMS != "" {
		t.Errorf("Clean for email only keeps the SMS %q", got.SMS)
	}
}

func TestCleanKnowsEveryLineBreak(t *testing.T) {
	for _, lineBreak := range []string{"\n", "\r\n", "\r", "\v", "\f", "\u0085", "\u2028", "\u2029"} {
		text := "Ankara" + lineBreak + "Van"
		got := Content{SMS: text, EmailSubject: text}.Clean(both)
		if want := (Content{SMS: "Ankara\nVan", EmailSubject: "Ankara Van"}); got != want {
			t.Errorf("%+q: Clean = %+q, want %+q", lineBreak, got, want)
		}
	}
}

// The marketer approves what the screen shows, so nothing else may be in the text.
func TestCleanDropsInvisibleCharacters(t *testing.T) {
	tests := map[string]struct{ text, want string }{
		"zero width space":   {"Se\u200blam", "Selam"},
		"reversed direction": {"%\u202e05\u202c indirim", "%05 indirim"},
		"hidden ASCII":       {"Selam\U000e0068\U000e0069", "Selam"},
		"hidden bytes":       {"Selam 😀\U000e0158\U000e0159", "Selam 😀"},
		"nothing to see":     {"\ufeff\u3164\u200b \u2800", ""},
		"visible sign":       {"\u06dd", "\u06dd"},
		// Without its invisible parts, a family falls apart and a heart turns black.
		"emoji":                     {"👨\u200d👩\u200d👧 ❤\ufe0f\u200d🔥", "👨\u200d👩\u200d👧 ❤\ufe0f\u200d🔥"},
		"emoji that are no symbols": {"1\ufe0f\u20e3 ‼\ufe0f ℹ\ufe0f", "1\ufe0f\u20e3 ‼\ufe0f ℹ\ufe0f"},
		"parts of an emoji alone":   {"\u200d\ufe0f Selam \ufe0f\u200d", "Selam"},
		"hidden between letters":    {"V\u200dI\ufe0fP", "VIP"},
		"more parts than an emoji":  {"😀\u200d\u200d\ufe0f\u200d\ufe0f", "😀\u200d"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := (Content{SMS: tt.text}).Clean(both).SMS; got != tt.want {
				t.Errorf("Clean = %+q, want %+q", got, tt.want)
			}
		})
	}
}

func TestPersonalize(t *testing.T) {
	c := Content{SMS: "{{first_name}}, {{first_name}}!", EmailSubject: "{{first_name}}", EmailBody: "Selam {{first_name}}"}

	if got, want := c.Personalize("Ayşe"), (Content{"Ayşe, Ayşe!", "Ayşe", "Selam Ayşe"}); got != want {
		t.Errorf("with a name = %+v, want %+v", got, want)
	}
	if got, want := c.Personalize("").EmailBody, "Selam Değerli müşterimiz"; got != want {
		t.Errorf("without a name = %q, want %q", got, want)
	}
}
