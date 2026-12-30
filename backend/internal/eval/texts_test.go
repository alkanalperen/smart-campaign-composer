package eval

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"smartcampaign/internal/content"
	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/llm"
)

// What a text has to say comes from the brief. If the brief did not say it, nobody
// could expect it of Claude.
func TestSamplesExpectOnlyWhatTheBriefSays(t *testing.T) {
	samples, err := Samples()
	if err != nil {
		t.Fatalf("Samples: %v", err)
	}
	withTexts := 0
	for _, sample := range samples {
		want, err := llm.ParseReading(sample.Want)
		if err != nil {
			t.Fatalf("%q: %v", sample.Brief, err)
		}
		if stops := len(want.Unsupported) > 0; stops != (sample.Texts == nil) {
			t.Errorf("%q: stops = %v, texts = %+v", sample.Brief, stops, sample.Texts)
		}
		if sample.Texts == nil {
			continue
		}
		withTexts++
		if len(sample.Texts.Say) == 0 {
			t.Errorf("%q: the texts may say anything", sample.Brief)
		}
		for _, pattern := range append(sample.Texts.Say, sample.Texts.Avoid...) {
			if _, err := regexp.Compile(lower(pattern)); err != nil {
				t.Errorf("%q: %v", sample.Brief, err)
			}
		}
		if strings.HasPrefix(sample.Brief, "Send an SMS") || strings.Contains(sample.Brief, "İngilizce") {
			continue // The texts are in another language than the brief.
		}
		for _, pattern := range sample.Texts.Say {
			if !regexp.MustCompile(lower(pattern)).MatchString(lower(sample.Brief)) {
				t.Errorf("%q does not say %q", sample.Brief, pattern)
			}
		}
	}
	if withTexts != 17 {
		t.Errorf("%d samples have texts, want 17", withTexts)
	}

	// The lengths are checked without the database, as if this were always true.
	var longer int
	err = seeded(t).QueryRow(t.Context(), "select count(*) from users where char_length(first_name) > char_length('Değerli müşterimiz')").Scan(&longer)
	if err != nil || longer > 0 {
		t.Errorf("%d first names are longer than the fallback, %v", longer, err)
	}
}

func TestCheckTexts(t *testing.T) {
	sample := Sample{
		Brief: "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki müşterilere %20 indirim duyur. Depo doldu, 5 gün sürsün.",
		Want: fits(`"sms","email"`, istanbul, `{"field":"cart_add","operator":"in_last_days","value":30}`,
			`{"field":"purchase","operator":"not_in_last_days","value":30}`),
		Texts: &Texts{Say: []string{`%\s?20|yüzde 20`, "İNDİRİM"}, Avoid: []string{"depo"}},
	}
	good := content.Content{
		SMS:          "Merhaba {{first_name}}, sepetindekiler %20 İNDİRİMLE seni bekliyor. Geç kalmadan gel, 5 gün sürüyor!",
		EmailSubject: "{{first_name}}, yüzde 20 indirim başladı",
		EmailBody:    "Merhaba {{first_name}},\n\nSepetindeki ürünler seni bekliyor.\n\nSevgiler",
	}
	sms := func(text string) content.Content { c := good; c.SMS = text; return c }
	email := func(text string) content.Content { c := good; c.EmailBody = text; return c }

	tests := map[string]struct {
		texts content.Content
		want  []string // One part of every mistake.
	}{
		"good texts":                        {good, nil},
		"the offer is missing in the SMS":   {sms("Merhaba, indirim başladı!"), []string{`the SMS does not say "%\s?20|yüzde 20"`}},
		"the offer is missing in the email": {content.Content{SMS: good.SMS, EmailSubject: "Merhaba", EmailBody: "%20 daha ucuz"}, []string{`the email does not say "İNDİRİM"`}},
		"an internal detail":                {sms("Depomuz doldu, %20 indirim!"), []string{`the SMS says "depo"`}},
		"another number":                    {sms("%20 indirim, 100 TL üzeri"), []string{"the SMS says 100, which is not in the brief"}},
		"a part of a number":                {sms("%20 indirim, 200 TL üzeri"), []string{"the SMS says 200,"}},
		"a link":                            {email("Tıkla: www.example.com"), []string{`the email refers to a link ("www.")`}},
		"another promise":                   {sms("%20 indirim ve ÜCRETSİZ kargo"), []string{`the SMS promises "ücretsiz"`}},
		"a gift":                            {email("%20 indirim ve bir hediye"), []string{`the email promises "hediye"`}},
		"the city":                          {email("İSTANBUL'a özel"), []string{`the email names the city İstanbul`}},
		"the period":                        {sms("30 gündür bekleyen sepetine %20 indirim"), []string{`the SMS names the period of 30 days`}},
		"what readers did not do":           {email("Alışverişini tamamlamadığını gördük"), []string{`the email says "tamamlamadı"`}},
		"Markdown":                          {email("**Merhaba**"), []string{`the email has the markup "*"`}},
		"a placeholder of its own":          {sms("[Mağaza adı]: %20 indirim"), []string{`the SMS has the markup "["`}},
		"the name twice":                    {sms("{{first_name}}, %20 indirim! Hadi {{first_name}}!"), []string{"uses the name more than once"}},
		"too long":                          {sms("%20 indirim" + strings.Repeat("!", 160)), []string{"sms: too_long"}},
		"several mistakes":                  {sms("Merhaba"), []string{`"%\s?20|yüzde 20"`, `"İNDİRİM"`}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mistakes, err := checkTexts(sample, tt.texts)
			if err != nil {
				t.Fatalf("checkTexts: %v", err)
			}
			if len(mistakes) != len(tt.want) {
				t.Fatalf("mistakes = %q, want %d", mistakes, len(tt.want))
			}
			for i, want := range tt.want {
				if !strings.Contains(mistakes[i], want) {
					t.Errorf("mistake = %q, want it to contain %q", mistakes[i], want)
				}
			}
		})
	}
}

// A person wrote these texts. If one of them had a mistake, the expectations would be
// wrong, and Claude could not meet them either.
func TestGoodTextsMeetTheExpectations(t *testing.T) {
	good := map[string]string{
		"Son 30 günde sepetine ürün ekleyip":   "Selam {{first_name}}! Sepetindekiler seni bekliyor, hem de %30 indirimle. Geç kalmadan göz at!",
		"90 gündür alışveriş yapmayan":         "Seni özledik {{first_name}}! GERIDON20 kupon koduyla yüzde 20 indirim seni bekliyor.",
		"Tüm kullanıcılara yeni yıl":           "Mutlu yıllar {{first_name}}! Yeni yılın sana sağlık, huzur ve yeni fırsatlar getirmesini dileriz.",
		"istanbuldaki son 1 ayda":              "Merhaba {{first_name}}, sepetindeki ürünler için kargo ücretsiz. Bu sana özel bir ayrıcalık!",
		"Son 90 günde alışveriş yapan ama":     "Seni özledik {{first_name}}! Bu yüzden bir selam verelim dedik.",
		"Antep'teki ve Diyarbakır'daki":        "Hayırlı Ramazanlar {{first_name}}! Ramazan paketlerimiz hazır, seni bekliyoruz.",
		"Geçtiğimiz 7 gün içinde":              "{{first_name}}, sepetin seni soruyor. Ona ne diyelim?",
		"Ankara'daki yeni mağazamızın":         "{{first_name}}, Ankara'daki yeni mağazamız 10 Ocak'ta açılıyor. Hepinizi bekleriz!",
		"Son üç ayda alışveriş yapan":          "{{first_name}}, %15 indirim sana üç ayrı sebep veriyor: gel, seç, sevin.",
		"Bir yıldır bizden":                    "{{first_name}}, büyük indirim başladı! Yıldırım hızıyla tükenmeden göz at.",
		"Son 45 günde sepetine":                "{{first_name}}, yeni koleksiyonumuz geldi. İlk görenlerden ol!",
		"Ege'nin incisi":                       "Yaz indirimi başladı {{first_name}}! Güneşli günlere hazırlan.",
		"Send an SMS to customers":             "Alışverişin için teşekkürler {{first_name}}! İçine sinmeyen ürünü ücretsiz iade edebilirsin.",
		"Antalya'daki müşterilere yaz":         "Our summer sale has started. Feel free to have a look!",
		"Merhaba ekip, yönetimle":              "Hava soğuk, fiyatlar sıcak {{first_name}}! Montlarda %40'a varan indirim, stoklarla sınırlı.",
		"Son 10 günde alışveriş yapanlardan":   "{{first_name}}, siparişinden memnun değil misin? İade süren dolmadan bize haber ver.",
		"Son 60 günde alışveriş yapan herkese": "{{first_name}}, anketimizi üç gün içinde doldur, hediye çekini kap!",
	}
	forEachSample(t, good, func(t *testing.T, _ string, mistakes []string) {
		if len(mistakes) > 0 {
			t.Errorf("mistakes = %q, want none", mistakes)
		}
	})
}

func TestBadTextsDoNotMeetTheExpectations(t *testing.T) {
	bad := map[string]string{
		"Merhaba ekip, yönetimle":              "Tüm montlarda %40 indirim! Stoklar tükenene kadar geçerli.",
		"Tüm kullanıcılara yeni yıl":           "Mutlu yıllar! FIRSATLARI KAÇIRMA.",
		"Son 90 günde alışveriş yapan ama":     "Seni özledik! HOSGELDIN koduyla geri dön.",
		"Son 60 günde alışveriş yapan herkese": "Aşağıdaki linke tıkla, anketi 3 gün içinde doldur, hediye çeki kazan.",
		"Geçtiğimiz 7 gün içinde":              "Geçen hafta sepetine eklediklerin duruyor.",
		"Ankara'daki yeni mağazamızın":         "Artık yalnızca internette değiliz: Ankara'daki ilk mağazamız 10 Ocak'ta açılıyor!",
		"Send an SMS to customers":             "Thank you {{first_name}}! İade ücretsiz.",
		"Antalya'daki müşterilere yaz":         "Hi {{first_name}}, our summer sale has started!",
		"Bir yıldır bizden":                    "Hâlâ bizden bir şey almamışsın, büyük indirim başladı!",
	}
	forEachSample(t, bad, func(t *testing.T, channels string, mistakes []string) {
		if want := len(strings.Fields(channels)); len(mistakes) != want {
			t.Errorf("mistakes = %q, want one in each of %s", mistakes, channels)
		}
	})
}

// forEachSample checks a text as SMS and as email for the sample whose brief starts
// with the key.
func forEachSample(t *testing.T, texts map[string]string, verify func(t *testing.T, channels string, mistakes []string)) {
	t.Helper()
	samples, err := Samples()
	if err != nil {
		t.Fatalf("Samples: %v", err)
	}
	for start, text := range texts {
		t.Run(start, func(t *testing.T) {
			i := slices.IndexFunc(samples, func(s Sample) bool { return strings.HasPrefix(s.Brief, start) })
			if i < 0 || samples[i].Texts == nil {
				t.Fatal("there is no such sample with texts")
			}
			want, err := llm.ParseReading(samples[i].Want)
			if err != nil {
				t.Fatalf("ParseReading: %v", err)
			}
			written := content.Content{SMS: text, EmailSubject: "Merhaba {{first_name}}", EmailBody: text}.Clean(want.Channels)
			mistakes, err := checkTexts(samples[i], written)
			if err != nil {
				t.Fatalf("checkTexts: %v", err)
			}
			verify(t, strings.Trim(fmt.Sprint(want.Channels), "[]"), mistakes)
		})
	}
}

// Only a campaign for one channel has no text for the other one.
func TestCheckTextsIgnoresTheOtherChannel(t *testing.T) {
	sample := Sample{Brief: "Herkese %20 indirim", Want: jsontext.Value(`{"unsupported":[],"rule":{"all_users":true},"channels":["sms"]}`),
		Texts: &Texts{Say: []string{"%20"}}}
	if mistakes, err := checkTexts(sample, content.Content{SMS: "%20 indirim"}); err != nil || len(mistakes) > 0 {
		t.Errorf("checkTexts = %q, %v, want no mistakes", mistakes, err)
	}
}

func TestReportShowsTexts(t *testing.T) {
	want := fits(`"sms","email"`, istanbul)
	samples := []Sample{
		{Brief: "gizli %20 indirim", HeldOut: true, Want: want, Texts: &Texts{Say: []string{"%20"}}},
		{Brief: "açık %20 indirim", Want: want, Texts: &Texts{Say: []string{"%20"}}},
		{Brief: "başka %20 indirim", Want: want, Texts: &Texts{Say: []string{"%20"}}},
		{Brief: "yarım %20 indirim", Want: want, Texts: &Texts{Say: []string{"%20"}}},
	}
	reading, err := llm.ParseReading(want)
	if err != nil {
		t.Fatalf("ParseReading: %v", err)
	}
	var answers []Answer
	for i, text := range []string{"gizli metin", "%20 açık metin", "başka metin", ""} {
		answers = append(answers, Answer{Brief: samples[i].Brief, Answer: want, Prompt: llm.ReadingPrompt(), InputTokens: 1000})
		texts := Answer{Brief: samples[i].Brief, Call: writeCall, Prompt: llm.ContentPrompt(reading.Channels), OutputTokens: 1000}
		if i%2 == 1 {
			texts.Rejected = &llm.RejectedContent{Answer: "{}", Reason: "sms: too_long"}
		}
		if text == "" {
			texts.Error = "refusal"
		} else if texts.Answer, err = json.Marshal(content.Content{SMS: text, EmailSubject: text, EmailBody: text}); err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		answers = append(answers, texts)
	}

	report, err := Score(t.Context(), seeded(t), samples, answers)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	var text strings.Builder
	if err := report.Write(&text); err != nil {
		t.Fatalf("Write: %v", err)
	}

	for _, want := range []string{"| **0 of 1** |\n", "| 1 of 3 |\n", "%20 açık metin", `the SMS does not say "%20"`, "refusal",
		"10 calls", "2 of 4 first tries", "sent back: sms: too_long", "about 0.10 dollars"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("the report does not contain %q", want)
		}
	}
	if strings.Contains(text.String(), "gizli") {
		t.Error("the report shows the texts for a held-out brief")
	}
	if t.Failed() {
		t.Log(text.String())
	}
}

func TestScoreNeedsTexts(t *testing.T) {
	want := fits(`"sms"`, istanbul)
	samples := []Sample{{Brief: "brief", Want: want, Texts: &Texts{Say: []string{"a"}}}}
	reading := Answer{Brief: "brief", Answer: want, Prompt: llm.ReadingPrompt()}
	pool := dbtest.New(t)
	for name, tt := range map[string]struct {
		answers []Answer
		want    string
	}{
		"none":                  {[]Answer{reading}, "no answer"},
		"for an earlier prompt": {[]Answer{reading, {Brief: "brief", Call: writeCall, Answer: want, Prompt: "older"}}, "another prompt"},
	} {
		if _, err := Score(t.Context(), pool, samples, tt.answers); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: Score returned %v, want an error about %s", name, err, tt.want)
		}
	}
}
