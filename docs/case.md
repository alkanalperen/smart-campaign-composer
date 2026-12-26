# Smart Campaign Composer — Case Gereksinimleri

Kaynak: Insider One'ın case e-postası (24 Aralık 2026) ve case dokümanı. Kişisel bilgiler (isimler, e-posta adresleri) çıkarıldı. Metin özetlenmeden, gruplanarak aktarıldı.

## Problem

Pazarlamacının doğal dille yazdığı kampanya isteğini (brief) Claude ile hedef kitle segmentine ve SMS/e-posta içeriklerine dönüştüren, bu içerikleri kullanıcı onayına sunan, gönderim sürecini yöneten ve sonuçların canlı takip edilmesini sağlayan uçtan uca bir sistem.

Örnek brief:
> "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

Gerçek kimseye mesaj gitmez: alıcılar sahte kullanıcılar, gönderim mock provider'a yapılır.

## Kullanıcı akışı

1. **Kitle çıkarılır:** Claude brief'ten bir segment kuralı üretir, arayüz kaç kişiye gideceğini gösterir.
2. **Mesajlar üretilir:** SMS ve e-posta içeriği ekrana stream edilerek akar.
3. **İnsan onaylar:** Pazarlamacı önizler, gerekirse düzenler ve onaylar.
4. **Gönderilir:** Mesajlar kuyruk üzerinden mock provider'a gönderilir.
5. **Canlı izlenir:** Dashboard gönderim durumunu gösterir.

## Teknoloji

- Backend: Go veya PHP
- Frontend: Vue.js (dokümanda Vue.js, e-postada "seçim sende" deniyor)
- LLM: Claude API
- Veritabanı, kuyruk ve kütüphaneler: serbest

## Fonksiyonel gereksinimler

### Kitle
- Claude'un ürettiği segment kuralı backend'de doğrulanır; LLM çıktısı hiçbir zaman doğrudan SQL olarak çalıştırılmaz.
- İzni olmayan kullanıcıya o kanaldan mesaj gönderilmez.

### İçerik
- SMS en fazla 160 karakter, e-posta konusu en fazla 80 karakter.
- `{{first_name}}` gibi kişiselleştirme değişkenleri desteklenir.

### Gönderim
- Asenkron kuyruk, kanal başına saniyede en fazla 100 mesaj.
- Aynı kişiye aynı mesaj iki kez gitmez. Retry stratejisi aday tarafından tasarlanır.

### Takip
- Canlı gönderim durumu.
- Metrics ve health check endpoint'leri.

## AI gereksinimleri (case'in en önemli kısmı)

- Claude'un çıktısı yapılandırılmış (JSON) olmalı ve backend'de kontrol edilmeli.
- Testler gerçek API key olmadan, mock bir LLM ile çalışmalı.
- **Güvenli işleme:** Segment kuralı backend'de doğrulanır, SQL olarak çalıştırılmaz. Brief güvenilmeyen kullanıcı girdisidir (prompt injection); nasıl yönetildiği açıklanmalı.
- **Doğruluk:** Kuralın ve içeriğin doğruluğu ölçülmeli. Örnek: örnek brief'ler ve beklenen sonuçlardan oluşan küçük bir eval seti.

## Güvenilirlik gereksinimleri

- **İzinler:** İzni olmayana gönderilmez. Kullanıcı iznini kampanya onayından sonra geri çekerse sistemin davranışı düşünülmeli.
- **Eşzamanlılık:** Aynı onay iki kez gelirse veya birden fazla worker çalışırsa aynı kişiye aynı mesaj iki kez gitmez. Kanal başına 100 mesaj/saniye sınırı birden fazla worker çalışırken de korunur.
- **Hata ve retry:** Mock provider zaman zaman hata, gecikme ve 429 üretir. 429, Retry-After header'ı taşır; retry bu header'a uyar. Header saniye veya HTTP tarihi formatında gelebilir.
- **Kopan bağlantı:** Provider mesajı kabul edip yanıt veremeden bağlantı koparsa bu senaryo tasarımda ele alınmalı.
- **Uçtan uca:** Temel akış eksiksiz ve bütünlüklü çalışmalı; beklenmeyen durumlarda kontrollü ve öngörülebilir davranış.

## Kaynaklar (aday hazırlar)

- `ANTHROPIC_API_KEY`, `.env` dosyasından okunur; repoda `.env.example` bulunur.
- Sahte kullanıcı verisi: birkaç bin kullanıcılık seed; alanlar adayın kararı (ad, e-posta, telefon, şehir, alışveriş geçmişi, kanal izinleri gibi).
- Mock SMS/e-posta provider: zaman zaman hata, gecikme ve 429 döndürür.

## Teslim edilecekler

- Public GitHub veya GitLab repository (değerlendirme bitene kadar public kalır).
- `docker compose up` ile tek komutla kurulum: seed verisi ve mock provider dahil. `.env` olmadan ayağa kalkar; API key yoksa mock LLM ile uçtan uca çalışır.
- `make test`: Docker dışında hiçbir bağımlılık (Go, Node, PHP, Python, Playwright vb.) ve API key olmadan çalışır ve geçer.
- `README.md`: kurulum adımları, kısa mimari özeti, yetiştirilemeyen noktalar (sınırlamalar bölümü silinmez, güncel tutulur).
- `DECISIONS.md`: önemli teknik kararlar, değerlendirilen alternatifler, tercih nedenleri.
- Projeye özgü `CLAUDE.md` veya `AGENTS.md`: komutlar, mimari, projeye özgü kurallar; commit edilir, .gitignore'da olmaz. Kullanılıyorsa rules, skills, hooks gerçekten projeyi desteklemeli ve teslimde güncel olmalı.
- `ai-sessions/`: AI çalışma oturumlarının ham kayıtları.
- Teslim: repository linki, case e-postasına Reply All ile.

## AI oturum kayıtları ve commit geçmişi

- Claude Code: her oturumun ham `.jsonl` dosyası (`~/.claude/projects/<proje-klasörü>/`). `/export` tek başına yeterli değil (e-posta; doküman `/export` diyor, e-posta daha ayrıntılı).
- Claude.ai: sohbetlerin paylaşım linkleri.
- Başka araçlar: hangi araç, hangi amaçla; kayıtlar link veya export olarak. Prompt'lar başka bir AI aracına hazırlatıldıysa açıkça belirtilir.
- Orijinal kayıt istenir; özetlenmiş veya düzenlenmiş metin değil. API key, şifre ve kişisel bilgiler maskelenir, konuşma silinmez.
- Paylaşılamayan oturumun nedeni `ai-sessions/README.md`'de yazılır. Kayıtlar repoda commit edilir.
- Küçük ve anlamlı commit'ler; squash, rebase ile geçmiş silme, force push yok.
- Son session kaydından sonraki değişikliklerin de session kaydı bulunur.

## Değerlendirme

Ağırlıklar (case dokümanı):

| Alan | Ağırlık |
|---|---|
| LLM entegrasyonu | %25 |
| Mimari ve kararlar | %20 |
| Backend güvenilirliği | %20 |
| Frontend | %20 |
| Test ve kod kalitesi | %15 |

E-postadaki ölçütler:

1. **AI kullanımı ve problem çözme:** Problemi AI'a nasıl aktardığın, hangi aşamada nasıl yönlendirdiğin, önerileri sorgulaman, üretilen kodu anlayıp doğrulaman, gerektiğinde kendi kararınla yön değiştirmen. AI önerisini reddettiğin, diff'te hata bulduğun veya yön değiştirdiğin anlar kayıtlarda görünür olmalı. Oturum dışında yapılan incelemeler oturuma kendi cümlelerinle aktarılabilir. Test ve incelemeyi yalnızca AI'a yaptırmak senin doğrulamanın yerine geçmez.
2. **Mimari:** İhtiyaçla uyum, net sorumluluk ayrımı, güvenlik, ölçeklenebilirlik, sürdürülebilirlik, gereksiz karmaşıklık yok, trade-off'lar değerlendirilmiş. Çekirdek eksikken ek özellik artı puan getirmez.
3. **Fonksiyonel gereksinimler ve güvenilirlik:** yukarıdaki maddeler.
4. **Test ve çalışan ürün:** kritik senaryolar ve güvenilirlik maddeleri test edilmiş, olumlu ve olumsuz senaryolar, temiz ortamda `make test`, README ile ek müdahalesiz kurulum, mock'larla key'siz test, frontend-backend akışı bütünlüklü. Gerçek Claude API denemesi isteğe bağlı; yapıldıysa README'de kanıtla belirtilir.
5. **AI ile geliştirmeye uygun yapı:** anlaşılır, modüler yapı; güncel ve doğru doküman. Yanlış veya eskimiş bilgi (çalışmayan komut, yanlış dosya adı) olumsuz etkiler. Az ve doğru doküman tercih edilir.
6. **Kapsam:** Önce core akış, özellikler uçtan uca, eksikler README'de açıkça. Eksik belirtmek puan kaybettirmez, gizlemek kaybettirir.

## Bonus (isteğe bağlı, yapmamak puan kaybettirmez)

- Zamanlanmış gönderim
- A/B varyantları
- Kullanıcının diline göre içerik
- CI pipeline

## Teslim öncesi kontrol listesi

- [ ] Repo public; temiz kopyada `docker compose up`, `.env` olmadan çalışıyor.
- [ ] `make test` ek bağımlılık ve API key olmadan çalışıyor, testler geçiyor.
- [ ] README'de kurulum, mimari özeti ve bilinen sınırlamalar güncel.
- [ ] DECISIONS.md ve CLAUDE.md/AGENTS.md repoda ve kodla uyumlu.
- [ ] `ai-sessions/` son değişiklikler dahil tüm oturumların ham kayıtlarını içeriyor.
- [ ] Commit geçmişi küçük ve anlamlı adımlardan oluşuyor, yeniden yazılmamış.
- [ ] API key, şifre ve kişisel bilgiler maskelenmiş.

## Sonraki adım (bilgi)

Teslimden sonra bir hafta içinde dönüş. Olumluysa 30 dakikalık review görüşmesi: mimari tercihler, AI ile çalışma yaklaşımı, karşılaşılan problemler.
