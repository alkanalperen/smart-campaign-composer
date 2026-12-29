package llm

import (
	"context"
	"encoding/json/v2"
	"iter"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
	"smartcampaign/internal/segment"
)

// Mock stands in for Claude when there is no API key. It looks for a few Turkish
// phrases and does not understand language. When it recognizes a topic but not
// the request, it reports the request as unsupported instead of guessing.
type Mock struct {
	// Delay is the pause between two pieces of text. It makes the stream visible.
	Delay time.Duration
}

// The patterns below run on folded text: lowercase, without Turkish letters.
const (
	smallNumbers = `bir|iki|uc|dort|bes|alti|yedi|sekiz|dokuz|on`
	people       = `(?:kullanici|musteri|kisi|uye|abone|takipci|herkes)`

	// Only forms that say what people did: "ekleyen", "ekleyip", "ekledi" and
	// "eklemiş". Other forms belong to the content, as in "alışveriş yapmaya davet
	// et" and "sepetine eklediği ürünler".
	cartPhrase = `\bsepet\w*(?: \w+){0,4} ekle(me)?(?:y(?:[ae]n|[iu]p)|d[iu](?:l[ae]r)?\b|mis)`
	buyPhrase  = `\b(?:alisveris yap|satin al|siparis ver)(m[ae])?(?:y(?:[ae]n|[iu]p)|[dt][iu](?:l[ae]r)?\b|mis|an|en|ip)`

	// laterPhrase is a time for sending. A day may also belong to the content, as in
	// "Efsane Cuma indirimi" and "29 Ekim için", so days need a word that makes them
	// a time. offerPhrase is the time of an offer, as in "31.12.2026'ya kadar
	// geçerli" and "bu gece bitiyor".
	weekday     = `(?:pazartesi|sali|carsamba|persembe|cuma|cumartesi|pazar)`
	month       = `(?:ocak|subat|mart|nisan|mayis|haziran|temmuz|agustos|eylul|ekim|kasim|aralik)`
	partOfDay   = `(?:gunu|sabah|ogle|aksam|gece)`
	laterPhrase = `\b(?:yarin|haftaya|saat|obur gun|onumuzdeki|gelecek (?:hafta|ay|yil)|bu (?:aksam|gece)|(?:gun|hafta|ay) sonra)` +
		`|\b` + weekday + ` (?:` + partOfDay + `|gonder|yolla|yaz|at\b)` +
		`|\b(?:\d{1,2} )?` + month + `(?: \d{4})?(?:'?[dt][ae]\b| (?:tarihinde|` + partOfDay + `))` +
		`|\b\d{1,2}[./]\d{1,2}[./]\d{4}\b`
	offerPhrase = `\S+(?: \S+)? (?:kadar (?:gecerli|sur|devam)|bitiyor|bitecek|sona er|basliyor|baslayacak)`

	// peopleWho connects a condition to the people it describes, as in "İzmir'de
	// yaşayan" and "alışveriş yapmış olanlar".
	peopleWho = `(?: (?:yasayan|oturan|bulunan|olan|ikamet eden)(?:l[ae]r\w*)?\b)?`
)

var (
	periodPattern   = regexp.MustCompile(`\b(\w+) (gun|hafta|ay|yil)(d[ae]n?|d[iu]r|l[iu]k|[iu]n?|yi|nin)?\b`)
	cartPattern     = regexp.MustCompile(cartPhrase)
	purchasePattern = regexp.MustCompile(buyPhrase)
	excludePattern  = regexp.MustCompile(`\b(?:disinda|haric)`)
	laterPattern    = regexp.MustCompile(laterPhrase)
	offerPattern    = regexp.MustCompile(offerPhrase)
	purchaseTopic   = regexp.MustCompile(`\b(?:alisveris|satin al|siparis)`)
	cartTopic       = regexp.MustCompile(`\bsepet`)
	everyonePattern = regexp.MustCompile(`\b(?:herkes|(?:tum|butun) (?:kullanici|musteri))`)
	smsOnlyPattern  = regexp.MustCompile(`\b(?:sadece|yalnizca) sms\b`)
	mailOnlyPattern = regexp.MustCompile(`\b(?:sadece|yalnizca) (?:e-?posta|e-?mail|mail)`)
	cityPatterns    = compileCityPatterns()
	excludedCities  = regexp.MustCompile(excludedCitiesPhrase())

	// understoodPatterns match everything that becomes a condition.
	understoodPatterns = []*regexp.Regexp{
		regexp.MustCompile(excludedCitiesPhrase() + `\w*` + peopleWho),
		regexp.MustCompile(cityPhrase() + peopleWho),
		regexp.MustCompile(cartPhrase + `\w*` + peopleWho),
		regexp.MustCompile(buyPhrase + `\w*` + peopleWho),
	}
	// narrowingPatterns match words that say which people are meant, as in "kayıt
	// olan kullanıcılar", "kayıt olanlara", "herkese değil", "Ege bölgesindeki
	// kullanıcılar", "Kadıköydekiler" and "Kadıköy'de". A # stands for a letter that
	// was understood.
	narrowingPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\b((?:[\w']+ )?[\w']*\w(?:[ae]n|m[iu]s)(?: olan)?) (?:(?:tum|butun) )?(?:#+ )?` + people),
		regexp.MustCompile(`\b((?:[\w']+ )?\w+[ae]nl[ae]r(?:[aeiu]| icin))\b`),
		regexp.MustCompile(`((?:#+|\b\w+l[ae]r[ae]|\bherkese) degil)\b`),
		regexp.MustCompile(`\b((?:\w+ )?\w+[dt][ae]ki) (?:(?:tum|butun) )?` + people),
		regexp.MustCompile(`\b(\w+[dt][ae]kil[ae]r\w*)`),
		regexp.MustCompile(`\b(\w+'[dt][ae](?:ki\w*)?)\b`),
	}
	// harmlessPattern matches phrases that only look like the ones above, such as
	// "lütfen tüm kullanıcılara", "indiriminden tüm müşterileri", "sepetindekiler",
	// "SMS'te" and "18.00'de". All users live in Türkiye, so that narrows nothing
	// either.
	harmlessPattern = regexp.MustCompile(`^(?:\d|turkiye|sepet|sms|posta|mail)|` +
		`\b(?:lutfen|hemen|yeniden|insan\w*|plan\w*|zaman\w*|armagan\w*|\w+(?:[nmz]d[ae]n|adan))$`)

	unsupportedPatterns = []struct {
		pattern *regexp.Regexp
		request string
	}{
		{regexp.MustCompile(`\bvip\b`), "VIP müşteri koşulu"},
		{regexp.MustCompile(`\b(?:kadin|erkek)`), "Cinsiyet koşulu"},
		{regexp.MustCompile(`\byas(?:in|lar|li|ustu|alti|\b)`), "Yaş koşulu"},
		{regexp.MustCompile(`\b(?:yasamayan|oturmayan|bulunmayan|olmayan)`), "“Olmayan” veya “yaşamayan” koşulu"},
		{regexp.MustCompile(`\bhic\b`), "Süresi olmayan “hiç” koşulu"},
		{regexp.MustCompile(`\ben (?:az|fazla) (?:\d|(?:` + smallNumbers + `)\b)|\b(?:kez|kere|defa)\b|\w[dt][ae]n fazla\b`), "Adet koşulu"},
		{regexp.MustCompile(`\bwhatsapp`), "WhatsApp kanalı"},
		{regexp.MustCompile(`\bpush\b`), "Push bildirimi kanalı"},
	}
)

// ReadBrief implements Model.
func (Mock) ReadBrief(_ context.Context, brief string) ([]byte, error) {
	text := fold(brief)

	unsupported := []string{}
	for _, u := range unsupportedPatterns {
		if u.pattern.MatchString(text) {
			unsupported = append(unsupported, u.request)
		}
	}
	if laterPattern.MatchString(offerPattern.ReplaceAllString(text, "")) {
		unsupported = append(unsupported, "İleri tarihli gönderim veya saat koşulu")
	}

	conditions := []segment.Condition{}
	cities := findCities(text)
	switch excluded := findCities(excludedCities.FindString(text)); {
	case excludePattern.MatchString(text) && (len(excluded) == 0 || len(excluded) != len(cities)):
		// The exclusion is about something else, or about some of the cities.
		unsupported = append(unsupported, "“Dışında” veya “hariç” koşulu")
	case len(excluded) > 0:
		conditions = append(conditions, condition("city", "not_in", cities))
	case len(cities) > 0:
		conditions = append(conditions, condition("city", "in", cities))
	}
	for _, event := range []struct {
		field, request string
		topic, pattern *regexp.Regexp
	}{
		{"cart_add", "Sepet koşulu", cartTopic, cartPattern},
		{"purchase", "Alışveriş koşulu", purchaseTopic, purchasePattern},
	} {
		matches := event.pattern.FindAllStringSubmatchIndex(text, -1)
		if matches == nil && event.topic.MatchString(text) {
			unsupported = append(unsupported, event.request+" (sahte LLM bu ifadeyi çözemedi)")
		}
		for _, match := range matches {
			days, ok := lastPeriod(text[:match[1]])
			if !ok {
				unsupported = append(unsupported, event.request+" için 1-365 gün arasında bir süre")
				continue
			}
			operator := "in_last_days"
			if negated := match[2] >= 0; negated {
				operator = "not_in_last_days"
			}
			conditions = append(conditions, condition(event.field, operator, days))
		}
	}

	if len(unsupported) == 0 {
		unsupported = append(unsupported, unexplained(brief, text)...)
	}
	everyone := len(conditions) == 0 && len(unsupported) == 0 && everyonePattern.MatchString(text)
	if len(conditions) == 0 && !everyone && len(unsupported) == 0 {
		unsupported = append(unsupported, "Brief’te tanınan bir kitle koşulu yok")
	}

	channels := []contact.Channel{contact.SMS, contact.Email}
	switch {
	case smsOnlyPattern.MatchString(text):
		channels = []contact.Channel{contact.SMS}
	case mailOnlyPattern.MatchString(text):
		channels = []contact.Channel{contact.Email}
	}

	return json.Marshal(map[string]any{
		"rule":        segment.Rule{AllUsers: everyone, Conditions: conditions},
		"channels":    channels,
		"unsupported": unsupported,
	})
}

// unexplained returns what the brief says about the audience beyond the conditions
// that were understood, in the marketer's own words. Dropping it silently would
// make the audience larger.
func unexplained(brief, text string) []string {
	for _, pattern := range understoodPatterns {
		text = pattern.ReplaceAllStringFunc(text, func(match string) string {
			return strings.Repeat("#", utf8.RuneCountInString(match))
		})
	}

	var phrases []string
	for _, pattern := range narrowingPatterns {
		for _, match := range pattern.FindAllStringSubmatchIndex(text, -1) {
			phrase := text[match[2]:match[3]]
			if harmlessPattern.MatchString(phrase) {
				continue
			}
			// Folding replaces letter by letter, so counted in letters the phrase
			// is at the same place in the brief.
			start := utf8.RuneCountInString(text[:match[2]])
			words := []rune(brief)[start : start+utf8.RuneCountInString(phrase)]
			phrases = append(phrases, "“"+string(words)+"” koşulu")
			// The next patterns must not report the same words again.
			text = text[:match[2]] + strings.Repeat("#", len(phrase)) + text[match[3]:]
		}
	}
	return phrases
}

var discountPattern = regexp.MustCompile(`%\s?(\d{1,2})\b|\b(?:yuzde) (\d{1,2})\b`)

// WriteContent implements Model. It fills a fixed text with the discount from the
// brief.
func (m Mock) WriteContent(ctx context.Context, request ContentRequest) iter.Seq2[string, error] {
	text := fold(request.Brief)
	offer := "sana özel bir sürprizimiz var"
	if match := discountPattern.FindStringSubmatch(text); match != nil {
		offer = "%" + match[1] + match[2] + " indirim seni bekliyor"
	}
	reminder := ""
	if cartTopic.MatchString(text) {
		reminder = "Sepetindeki ürünleri unutma. "
	}
	var texts content.Content
	if slices.Contains(request.Channels, contact.SMS) {
		texts.SMS = "Merhaba {{first_name}}, " + offer + "! " + reminder + "Kaçırma."
	}
	if slices.Contains(request.Channels, contact.Email) {
		texts.EmailSubject = "{{first_name}}, " + offer
		texts.EmailBody = "Merhaba {{first_name}},\n\n" + reminder + "Bugün " + offer +
			".\n\nBu metni sahte LLM yazdı. Göndermeden önce düzenleyebilirsin.\n\nSevgiler"
	}

	return func(yield func(string, error) bool) {
		answer, err := json.Marshal(texts)
		if err != nil {
			yield("", err)
			return
		}
		for piece := range slices.Chunk([]rune(string(answer)), 12) {
			select {
			case <-ctx.Done():
				yield("", ctx.Err())
				return
			case <-time.After(m.Delay):
			}
			if !yield(string(piece), nil) {
				return
			}
		}
	}
}

func condition(field, operator string, value any) segment.Condition {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err) // Only numbers and lists of city names get here.
	}
	return segment.Condition{Field: field, Operator: operator, Value: raw}
}

var (
	momentPattern = regexp.MustCompile(`^ once`)
	spanPattern   = regexp.MustCompile(`^ (?:sure|donem|zaman)`)
)

// lastPeriod returns the last period in text, in days. If that is not a period up
// to now, there is no result, because the period before it belongs to another
// condition. Examples are "geçen ay", "6 ay önce" and "6 aylık üyelik".
func lastPeriod(text string) (days int, ok bool) {
	matches := periodPattern.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return 0, false
	}
	last := matches[len(matches)-1]
	number, unit, rest := text[last[2]:last[3]], text[last[4]:last[5]], text[last[1]:]
	if momentPattern.MatchString(rest) {
		return 0, false
	}
	if strings.HasSuffix(text[:last[1]], "k") && !spanPattern.MatchString(rest) {
		return 0, false
	}
	if number == "bir" {
		number = "1"
	}
	n, err := strconv.Atoi(number)
	if err != nil || n < 1 || n > 365 {
		return 0, false
	}
	days = n * map[string]int{"gun": 1, "hafta": 7, "ay": 30, "yil": 365}[unit]
	return days, days <= 365
}

func findCities(text string) []string {
	var found []string
	for i, pattern := range cityPatterns {
		if pattern.MatchString(text) {
			found = append(found, segment.Cities[i])
		}
	}
	return found
}

// cityEnding accepts the usual endings of a city, as in "İstanbul'daki",
// "istanbuldakiler" or "İzmirli".
const cityEnding = `(?:'\w*|[dt][ae](?:ki\w*|n)?|l[iu](?:l[ae]r\w*)?)?\b`

func compileCityPatterns() []*regexp.Regexp {
	patterns := make([]*regexp.Regexp, len(segment.Cities))
	for i, city := range segment.Cities {
		patterns[i] = regexp.MustCompile(`\b` + fold(city) + cityEnding)
	}
	return patterns
}

// cityPhrase matches any city with its ending.
func cityPhrase() string {
	return `\b(?:` + fold(strings.Join(segment.Cities, "|")) + `)` + cityEnding
}

// excludedCitiesPhrase matches a list of cities that ends with "dışında" or
// "hariç", such as "İstanbul ve Ankara dışındaki".
func excludedCitiesPhrase() string {
	return cityPhrase() + `(?:(?:,| ve| veya| ile) ` + cityPhrase() + `)* (?:disinda|haric)`
}

var withoutTurkishLetters = strings.NewReplacer(
	"ı", "i", "ş", "s", "ç", "c", "ğ", "g", "ü", "u", "ö", "o", "â", "a", "’", "'")

func fold(text string) string {
	return withoutTurkishLetters.Replace(strings.ToLowerSpecial(unicode.TurkishCase, text))
}
