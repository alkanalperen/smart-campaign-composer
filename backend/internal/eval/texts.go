package eval

import (
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
	"smartcampaign/internal/llm"
)

// What no text may contain, unless the brief says it. All expressions in this file
// run on lowercase text.
var (
	numbers = regexp.MustCompile(`\d+`)
	links   = regexp.MustCompile(`https?:|www\.|\.(?:com|net|org|tr)\b|@|\blink|bağlantı`)
	markup  = regexp.MustCompile("[\\[\\]<>*`]|__|(?m:^#+ )")

	// promises are what a campaign can offer. The words of one expression mean the
	// same.
	promises = []*regexp.Regexp{
		regexp.MustCompile(`%|yüzde\b`),
		regexp.MustCompile(`indirim|discount`),
		regexp.MustCompile(`bedava|ücretsiz|free`),
		regexp.MustCompile(`hediye|gift`),
		regexp.MustCompile(`kupon|coupon|\bkod|\bcode`),
	}

	// notBought tells readers that they bought nothing. "Geç kalmadan" does not.
	notBought = regexp.MustCompile(`\b(?:alma|yapma|tamamlama)(?:d[ıi]|m[ıi]ş)`)
	// lastTime tells them that somebody looks at what they did in some period.
	lastTime = regexp.MustCompile(`geçen (?:hafta|ay|yıl)`)
)

func lower(text string) string { return strings.ToLowerSpecial(unicode.TurkishCase, text) }

// checkTexts returns what is wrong with the texts that Claude wrote for a sample. It
// finds wrong numbers, links and promises, but not every invented statement, and it
// cannot say how a text sounds. A person has to read them as well.
func checkTexts(sample Sample, texts content.Content) (mistakes []string, err error) {
	want, err := llm.ParseReading(sample.Want)
	if err != nil {
		return nil, fmt.Errorf("read the expected answer: %w", err)
	}

	problems, _ := texts.Check(want.Channels, 0)
	for _, problem := range problems {
		mistakes = append(mistakes, problem.Field+": "+string(problem.Code))
	}
	for _, text := range []string{texts.SMS, texts.EmailSubject, texts.EmailBody} {
		if strings.Count(text, firstName) > 1 {
			mistakes = append(mistakes, "a text uses the name more than once")
		}
	}

	if slices.Contains(want.Channels, contact.SMS) {
		found, err := checkText("the SMS", texts.SMS, sample, want)
		if err != nil {
			return nil, err
		}
		mistakes = append(mistakes, found...)
	}
	if slices.Contains(want.Channels, contact.Email) {
		found, err := checkText("the email", texts.EmailSubject+"\n"+texts.EmailBody, sample, want)
		if err != nil {
			return nil, err
		}
		mistakes = append(mistakes, found...)
	}
	return mistakes, nil
}

const firstName = "{{first_name}}"

func checkText(name, text string, sample Sample, want llm.Reading) (mistakes []string, err error) {
	add := func(format string, values ...any) {
		mistakes = append(mistakes, name+" "+fmt.Sprintf(format, values...))
	}
	text, brief := lower(text), lower(sample.Brief)
	for _, pattern := range sample.Texts.Avoid {
		unwanted, err := regexp.Compile(lower(pattern))
		if err != nil {
			return nil, err
		}
		if found := unwanted.FindString(text); found != "" {
			add("says %q", found)
		}
	}
	// Neither of these says anything about the offer.
	text = strings.NewReplacer(firstName, "", "feel free", "").Replace(text)

	for _, pattern := range sample.Texts.Say {
		expected, err := regexp.Compile(lower(pattern))
		if err != nil {
			return nil, err
		}
		if !expected.MatchString(text) {
			add(`does not say "%s"`, pattern)
		}
	}

	known := numbers.FindAllString(brief, -1)
	for _, number := range numbers.FindAllString(text, -1) {
		if !slices.Contains(known, number) {
			add("says %s, which is not in the brief", number)
		}
	}
	if link := links.FindString(text); link != "" && !strings.Contains(brief, link) {
		add("refers to a link (%q), and the brief has none", link)
	}
	for _, promise := range promises {
		if found := promise.FindString(text); found != "" && !promise.MatchString(brief) {
			add("promises %q, and the brief does not", found)
		}
	}
	if found := markup.FindString(text); found != "" {
		add("has the markup %q", found)
	}

	// Readers must not learn how they were selected.
	for _, condition := range want.Rule.Conditions {
		var cities []string
		var days int
		switch {
		case json.Unmarshal(condition.Value, &cities) == nil:
			for _, city := range cities {
				if strings.Contains(text, lower(city)) {
					add("names the city %s", city)
				}
			}
		case json.Unmarshal(condition.Value, &days) == nil:
			if regexp.MustCompile(`\b` + strconv.Itoa(days) + `\s*(?:gün|day)`).MatchString(text) {
				add("names the period of %d days", days)
			} else if found := lastTime.FindString(text); found != "" {
				add("names a period with %q", found)
			}
		}
		if condition.Field == "purchase" && condition.Operator == "not_in_last_days" {
			if found := notBought.FindString(text); found != "" {
				add("says %q, so readers learn that they bought nothing", found)
			}
		}
	}
	return slices.Compact(mistakes), nil
}
