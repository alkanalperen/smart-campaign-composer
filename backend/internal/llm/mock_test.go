package llm

import (
	"encoding/json/v2"
	"testing"
)

// Each brief goes through ReadBrief, so the mock's answers also have to pass the
// validation.
func TestMockReadsBrief(t *testing.T) {
	const both = ` [sms email]`

	tests := []struct{ brief, want string }{
		{"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.",
			`[{"field":"city","operator":"in","value":["İstanbul"]},{"field":"cart_add","operator":"in_last_days","value":30},{"field":"purchase","operator":"not_in_last_days","value":30}]` + both},
		{"SON 7 GÜNDE SATIN ALAN İZMİRLİ MÜŞTERİLERE SADECE SMS GÖNDER",
			`[{"field":"city","operator":"in","value":["İzmir"]},{"field":"purchase","operator":"in_last_days","value":7}] [sms]`},
		{"Son 2 haftada sepetine ürün ekleyen ama son 3 aydır alışveriş yapmayanlara yaz",
			`[{"field":"cart_add","operator":"in_last_days","value":14},{"field":"purchase","operator":"not_in_last_days","value":90}]` + both},
		{"Istanbul ve Ankara dışındaki kullanıcılara yalnızca e-posta at",
			`[{"field":"city","operator":"not_in","value":["Ankara","İstanbul"]}] [email]`},
		{"Son 10 günde sepetine bir şey eklememiş Vanlılara yaz",
			`[{"field":"city","operator":"in","value":["Van"]},{"field":"cart_add","operator":"not_in_last_days","value":10}]` + both},
		{"Son 30 günde alışveriş yapmayan Ankaradakilere yaz",
			`[{"field":"city","operator":"in","value":["Ankara"]},{"field":"purchase","operator":"not_in_last_days","value":30}]` + both},
		{"Son 7 günde sepetine ürün ekleyen ama son bir ayda alışveriş yapmayanlara yaz",
			`[{"field":"cart_add","operator":"in_last_days","value":7},{"field":"purchase","operator":"not_in_last_days","value":30}]` + both},
		{"İzmir'dekilere en az yüzde 20 indirim duyur", `[{"field":"city","operator":"in","value":["İzmir"]}]` + both},
		{"İzmir'dekilere en az %20 indirim duyur", `[{"field":"city","operator":"in","value":["İzmir"]}]` + both},
		{"Tüm kullanıcılara bayram mesajı gönder", `all` + both},
		{"Efsane Cuma indirimini İzmir'dekilere duyur", `[{"field":"city","operator":"in","value":["İzmir"]}]` + both},
		{"29 Ekim için tüm kullanıcılara kutlama gönder", `all` + both},
		{"31.12.2026'ya kadar geçerli %20 indirimi tüm kullanıcılara duyur", `all` + both},
		{"Kampanya bu gece bitiyor, tüm kullanıcılara hatırlat", `all` + both},
		{"Son 7 günde sepetine ürün ekleyen ama 60 günden beri alışveriş yapmayanlara yaz", `[{"field":"cart_add","operator":"in_last_days","value":7},{"field":"purchase","operator":"not_in_last_days","value":60}]` + both},
		{"Son 7 günde sepetine ürün ekleyen ama 2 haftadan beri alışveriş yapmayanlara yaz", `[{"field":"cart_add","operator":"in_last_days","value":7},{"field":"purchase","operator":"not_in_last_days","value":14}]` + both},
		{"Son 7 günde sepetine ürün ekleyen ama 1 yıldır alışveriş yapmayanlara yaz", `[{"field":"cart_add","operator":"in_last_days","value":7},{"field":"purchase","operator":"not_in_last_days","value":365}]` + both},
		{"Son 30 günlük dönemde alışveriş yapanlara yaz", `[{"field":"purchase","operator":"in_last_days","value":30}]` + both},
		{"Son 90 günde alışveriş yapan ama son 30 günde alışveriş yapmayanlara yaz", `[{"field":"purchase","operator":"in_last_days","value":90},{"field":"purchase","operator":"not_in_last_days","value":30}]` + both},
		{"Son 60 günde sepetine ürün ekleyen ama son 10 günde sepetine ürün eklemeyenlere yaz", `[{"field":"cart_add","operator":"in_last_days","value":60},{"field":"cart_add","operator":"not_in_last_days","value":10}]` + both},
		{"Son 60 günde alışveriş yapanlara teşekkür et, tekrar alışveriş yapmaya davet et", `[{"field":"purchase","operator":"in_last_days","value":60}]` + both},
		{"Son 30 günde sepetine ürün ekleyenlere 3 gün geçerli %20 indirim gönder, sepetine eklediği ürünleri hatırlat", `[{"field":"cart_add","operator":"in_last_days","value":30}]` + both},
		{"Türkiye'deki tüm kullanıcılara yılbaşı kampanyasını duyur", `all` + both},
		{"Tüm kullanıcılara yılbaşı indirimini duyur, SMS'te emoji kullanma", `all` + both},
		{"Tüm kullanıcılara yeni 2027'de görüşürüz mesajı yaz", `all` + both},
		{"Son 30 günde sepetine ürün ekleyip alışveriş yapmayanlara sepetindekileri hatırlat", `[{"field":"cart_add","operator":"in_last_days","value":30},{"field":"purchase","operator":"not_in_last_days","value":30}]` + both},
		{"Lütfen tüm kullanıcılara yaz", `all` + both},
		{"Yılbaşı için bütün müşterilere yeni gelen ürünleri duyur", `all` + both},
		{"Reklam gibi değil, samimi olsun. Herkese yaz", `all` + both},
		{"Öğretmenler Günü için tüm kullanıcılara kutlama gönder", `all` + both},
		{"Yılbaşı indiriminden tüm müşterileri haberdar et", `all` + both},
		{"Son 30 günde sepetine ürün eklemiş olan, İzmir'de yaşayan kullanıcılara yaz", `[{"field":"city","operator":"in","value":["İzmir"]},{"field":"cart_add","operator":"in_last_days","value":30}]` + both},
		{"Son 30 günde alışveriş yapmış olanlara yaz", `[{"field":"purchase","operator":"in_last_days","value":30}]` + both},
		{"İstanbul'da yaşayanlara indirim gönder", `[{"field":"city","operator":"in","value":["İstanbul"]}]` + both},
		{"İstanbul dışında yaşayan kullanıcılara yaz", `[{"field":"city","operator":"not_in","value":["İstanbul"]}]` + both},
	}
	for _, tt := range tests {
		t.Run(tt.brief, func(t *testing.T) {
			reading, err := ReadBrief(t.Context(), Mock{}, tt.brief)
			if err != nil {
				t.Fatalf("ReadBrief: %v", err)
			}
			if len(reading.Unsupported) > 0 {
				t.Fatalf("unsupported = %q, want none", reading.Unsupported)
			}

			got := "all"
			if !reading.Rule.AllUsers {
				conditions, err := json.Marshal(reading.Rule.Conditions)
				if err != nil {
					t.Fatalf("Marshal: %v", err)
				}
				got = string(conditions)
			}
			got += " ["
			for i, channel := range reading.Channels {
				if i > 0 {
					got += " "
				}
				got += string(channel)
			}
			if got += "]"; got != tt.want {
				t.Errorf("reading = %s\nwant      %s", got, tt.want)
			}
		})
	}
}

func TestMockReportsWhatDoesNotFit(t *testing.T) {
	tests := map[string]string{
		"İstanbul'daki VIP müşterilere yaz":                                         "VIP müşteri koşulu",
		"İstanbul'daki kadınlara yaz":                                               "Cinsiyet koşulu",
		"Ankara'dakilere yarın sabah gönder":                                        "İleri tarihli gönderim veya saat koşulu",
		"Ankara'dakilere WhatsApp'tan yaz":                                          "WhatsApp kanalı",
		"İzmir'de alışveriş yapmayanlara yaz":                                       "Alışveriş koşulu için 1-365 gün arasında bir süre",
		"Son 400 günde alışveriş yapanlara yaz":                                     "Alışveriş koşulu için 1-365 gün arasında bir süre",
		"Son 99999999999999999999 günde alışveriş yapanlara yaz":                    "Alışveriş koşulu için 1-365 gün arasında bir süre",
		"İzmir'de sepetini unutanlara yaz":                                          "Sepet koşulu (sahte LLM bu ifadeyi çözemedi)",
		"Son 30 günde satın alma yapmayan tüm müşterilere yaz":                      "Alışveriş koşulu (sahte LLM bu ifadeyi çözemedi)",
		"Son 7 günde sepetine ürün ekleyen ama geçen ay alışveriş yapmayanlara yaz": "Alışveriş koşulu için 1-365 gün arasında bir süre",
		"18 yaşından büyük İstanbul'daki kullanıcılara yaz":                         "Yaş koşulu",
		"İstanbul'da yaşamayan kullanıcılara yaz":                                   "“Olmayan” veya “yaşamayan” koşulu",
		"İstanbul'daki kullanıcılara yaz, indirimli ürünler hariç":                  "“Dışında” veya “hariç” koşulu",
		"İstanbul'dakilere yaz ama Ankara hariç":                                    "“Dışında” veya “hariç” koşulu",
		"Son 30 günde en az üç kez alışveriş yapanlara yaz":                         "Adet koşulu",
		"Son 30 günde iki kere sipariş verenlere yaz":                               "Adet koşulu",
		"Son 30 günde en az üç sipariş verenlere yaz":                               "Adet koşulu",
		"Son 30 günde üç kereden fazla alışveriş yapanlara yaz":                     "Adet koşulu",
		"Son 30 günde birden fazla sipariş verenlere yaz":                           "Adet koşulu",
		"Geçen ay kayıt olan tüm kullanıcılara yaz":                                 "“kayıt olan” koşulu",
		"Geçen ay kayıt olan İstanbul'daki kullanıcılara yaz":                       "“kayıt olan” koşulu",
		"İndirimi açan bütün müşterilere yaz":                                       "“İndirimi açan” koşulu",
		"Uygulamayı indirmiş herkese yaz":                                           "“Uygulamayı indirmiş” koşulu",
		"Tüm kullanıcılardan geçen ay kayıt olanlara yaz":                           "“kayıt olanlara” koşulu",
		"Herkese değil, yeni üyelere yaz":                                           "“Herkese değil” koşulu",
		"Instagram'dan takipçilerimize yaz":                                         "“Instagram'dan” koşulu",
		"İstanbul'dakilere değil, Ankara'dakilere yaz":                              "“İstanbul'dakilere değil” koşulu",
		"Son 30 günde alışveriş yapmayan Kadıköy'deki kullanıcılara yaz":            "“Kadıköy'deki” koşulu",
		"Son 30 günde alışveriş yapan ve Urfa'da yaşayan müşterilere yaz":           "“Urfa'da yaşayan” koşulu",
		"Son 30 günde alışveriş yapan Ege bölgesindeki müşterilere yaz":             "“Ege bölgesindeki” koşulu",
		"Son 30 günde alışveriş yapan Kadıköydekilere yaz":                          "“Kadıköydekilere” koşulu",
		"İzmir'deki ve Berlin'deki kullanıcılara yaz":                               "“Berlin'deki” koşulu",
		"6 ay önce alışveriş yapanlara yaz":                                         "Alışveriş koşulu için 1-365 gün arasında bir süre",
		"1 yıl önce alışveriş yapan müşterilere yeni sezonu duyur":                  "Alışveriş koşulu için 1-365 gün arasında bir süre",
		"Son 30 günde 1 yıllık üyelik satın alan müşterilere teşekkür et":           "Alışveriş koşulu için 1-365 gün arasında bir süre",
		"İstanbul'daki kullanıcılara cuma günü gönder":                              "İleri tarihli gönderim veya saat koşulu",
		"Van'dakilere pazartesi yaz":                                                "İleri tarihli gönderim veya saat koşulu",
		"Tüm kullanıcılara 1 Ocak'ta mesaj at":                                      "İleri tarihli gönderim veya saat koşulu",
		"Tüm kullanıcılara 1 Ocak tarihinde mesaj at":                               "İleri tarihli gönderim veya saat koşulu",
		"Tüm kullanıcılara 15 Mart sabahı mesaj at":                                 "İleri tarihli gönderim veya saat koşulu",
		"Önümüzdeki hafta Ankara'dakilere yaz":                                      "İleri tarihli gönderim veya saat koşulu",
		"İzmir'dekilere 3 gün sonra gönder":                                         "İleri tarihli gönderim veya saat koşulu",
		"Bu akşam Van'dakilere yaz":                                                 "İleri tarihli gönderim veya saat koşulu",
		"Van'dakilere 01.01.2027 tarihinde yaz":                                     "İleri tarihli gönderim veya saat koşulu",
		"Samimi bir kampanya yap":                                                   "Brief’te tanınan bir kitle koşulu yok",
	}
	for brief, want := range tests {
		t.Run(brief, func(t *testing.T) {
			reading, err := ReadBrief(t.Context(), Mock{}, brief)
			if err != nil {
				t.Fatalf("ReadBrief: %v", err)
			}
			if len(reading.Unsupported) != 1 || reading.Unsupported[0] != want {
				t.Errorf("unsupported = %q, want only %q", reading.Unsupported, want)
			}
		})
	}
}
