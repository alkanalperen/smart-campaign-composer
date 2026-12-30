# How well Claude reads briefs and writes texts

Written by `make eval`, do not edit. The sample briefs and what is expected of Claude are in `backend/internal/eval/briefs.json`, its answers in `answers.jsonl` next to this file.

| Briefs | Read correctly | Would reach people whom the brief does not mean | Texts without a mistake |
|---|---|---|---|
| Held out: **the score** | **9 of 10** | 0 | **4 of 4** |
| For improving the prompts | 21 of 21 | 0 | 13 of 13 |

A brief is read correctly if the rule has the expected conditions. If something in the brief does not fit, the campaign has to stop and name every such request, and nothing else.

Texts are written for the briefs that fit. They are without a mistake if they pass the checks of the backend and say what the brief offers. They must not contain a number, a link or a promise that the brief does not have, markup, an internal detail of the brief, a hint how the readers were selected, or the name of the reader twice. This check does not find every invented statement and cannot say how a text sounds, so a person has to read them: they are below. The backend sent 0 of 17 first tries back.

Model `claude-opus-5-6`, asked between 29 December 2026 and 30 December 2026. 48 calls took 92723 input and 7922 output tokens, about 0.53 dollars.

## Mistakes in rules

Here and below are only the briefs for improving the prompts. The mistakes in the held-out briefs are counted but not shown: whoever fits the prompts to them makes the score worthless.

None.

## Texts

### Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.

SMS:

```text
Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor! %30 indirim fırsatını hatırlatalım dedik. Online mağazamıza bekleriz.
```

Email:

```text
Sepetindeki ürünler için %30 indirimi unutma

Merhaba {{first_name}},

Sepetine eklediğin ürünler hâlâ seni bekliyor. Küçük bir hatırlatma yapalım dedik: %30 indirim fırsatın var!

Aklın onlarda kaldıysa şimdi tam zamanı. Online mağazamıza uğra, sepetine bir göz at ve beğendiklerini indirimle al.

Keyifli alışverişler!
```

### Tüm kullanıcılara yeni yıl kutlaması gönder. Kampanya yok, sadece iyi dilek.

SMS:

```text
{{first_name}}, yeni yılınız kutlu olsun! Size ve sevdiklerinize sağlık, huzur ve mutluluk dolu bir yıl dileriz.
```

Email:

```text
Yeni yılınız kutlu olsun!

Merhaba {{first_name}},

Yeni bir yıla girerken size ve sevdiklerinize en içten dileklerimizi göndermek istedik.

Yeni yılın sağlık, huzur ve neşe getirmesini; güzel haberlerle, keyifli sofralarla ve sevdiklerinizle geçen bol bol zamanla dolmasını dileriz. Umarız kalbinizden geçen dilekler bu yıl bir bir gerçek olur.

Yeni yılınız kutlu olsun!

Sevgilerimizle
```

### istanbuldaki son 1 ayda sepete urun ekleyenlere mail at, kargo bedava

Email:

```text
Sepetinizdeki ürünler için kargo bedava

Merhaba {{first_name}},

Sepetinize eklediğiniz ürünleri hatırlatmak istedik. Üstelik size güzel bir haberimiz var: Kargo bedava!

Beğendiğiniz ürünlere yeniden göz atmak ve siparişinizi kargo ücreti ödemeden tamamlamak için online mağazamıza bekliyoruz.

Keyifli alışverişler dileriz.
```

### Antep'teki ve Diyarbakır'daki kullanıcılara Ramazan paketi duyurusu. SMS yeterli.

SMS:

```text
Merhaba {{first_name}}, Ramazan paketimiz online mağazamızda! Sofranıza bereket, evinize huzur dileriz. Paketi incelemek için sizi de bekleriz.
```

### Ankara'daki yeni mağazamızın açılışını tüm müşterilerimize duyur. Açılış 10 Ocak'ta.

SMS:

```text
Merhaba {{first_name}}, Ankara'daki yeni mağazamız 10 Ocak'ta açılıyor! Açılışımızda sizi de aramızda görmek isteriz.
```

Email:

```text
Ankara'daki yeni mağazamız 10 Ocak'ta açılıyor!

Merhaba {{first_name}},

Sizinle güzel bir haber paylaşmak istiyoruz: Ankara'daki yeni mağazamız 10 Ocak'ta açılıyor!

Bu heyecanı sizinle birlikte yaşamak isteriz. Yolunuz Ankara'ya düşerse açılışımıza bekleriz.

Ankara'ya gelemiyorsanız online mağazamızı dilediğiniz zaman ziyaret edebilirsiniz.

10 Ocak'ta Ankara'da görüşmek dileğiyle!
```

### Bir yıldır bizden alışveriş yapmayanlara e-postayla büyük indirim haberini ver.

Email:

```text
Büyük indirim haberimiz var!

Merhaba {{first_name}},

Size güzel bir haberimiz var: Online mağazamızda büyük indirim var!

Aklınızda olan bir ürün varsa ya da yalnızca yeni bir şeyler keşfetmek istiyorsanız, şimdi göz atmanın tam zamanı. Kahvenizi alın, online mağazamızda keyifle gezinin ve size en çok hitap edenleri seçin.

Sizi online mağazamıza bekliyoruz.

Keyifli alışverişler dileriz!
```

### Son 45 günde sepetine ürün eklememiş ve alışveriş de yapmamış kullanıcılara yeni koleksiyonu tanıt.

SMS:

```text
{{first_name}}, yeni koleksiyonumuz online mağazamızda! Yeni parçaları keşfetmek ve favorilerinizi seçmek için sizi bekliyoruz.
```

Email:

```text
Yeni koleksiyonumuzla tanışın

Merhaba {{first_name}},

Yeni koleksiyonumuz online mağazamızda sizi bekliyor. Yeni bir şeyler keşfetmek istiyorsanız, başlamak için güzel bir an.

Koleksiyona kendi temponuzda göz atın, parçaları yakından inceleyin ve size en çok hitap edenleri seçin. Belki de aklınızdaki o parça bu koleksiyondadır.

Online mağazamızı ziyaret edin, yeni koleksiyonu ilk bakışta değil, doya doya keşfedin.

Keyifli keşifler dileriz.
```

### Ege'nin incisi İzmir'de oturan müşterilere yaz indirimi duyurusu, SMS ve e-posta.

SMS:

```text
Merhaba {{first_name}}, yaz indirimi başladı! Yazın keyfini alışverişle çıkarmak için online mağazamıza bekliyoruz.
```

Email:

```text
Yaz indirimi başladı, sizi de bekliyoruz!

Merhaba {{first_name}},

Güneşli günlerin keyfine güzel bir haber daha ekliyoruz: Yaz indirimi başladı!

Yaz için aklınızda olanlara göz atmanın tam zamanı. Bir fincan kahvenizi ya da soğuk bir içeceğinizi alın, online mağazamızı rahatça gezin ve indirimin tadını çıkarın.

Sizi online mağazamıza bekliyoruz.

Keyifli bir yaz ve güzel alışverişler dileriz!
```

### Send an SMS to customers in Antalya who bought something in the last 14 days. Thank them and mention free returns.

SMS:

```text
{{first_name}}, alışverişiniz için teşekkür ederiz! İade etmek isterseniz iade ücretsiz. Online mağazamıza yine bekleriz.
```

### Antalya'daki müşterilere yaz indirimini İngilizce bir SMS ile duyur.

SMS:

```text
Our summer sale is here! Treat yourself to something new for the sunny days ahead. Visit our online shop and discover the offers.
```

### Merhaba ekip, yönetimle konuştuk, stok eritmemiz lazım. Depoda çok mont kaldı, o yüzden montlarda %40'a varan indirim yapıyoruz, stoklarla sınırlı. Trabzon, Konya ve Eskişehir'deki müşterilerimize duyuralım. Dili sıcak olsun, fazla uzatmayalım.

SMS:

```text
Merhaba {{first_name}}, içinizi ısıtacak bir haberimiz var: Montlarda %40'a varan indirim başladı! Stoklarla sınırlı.
```

Email:

```text
Montlarda %40'a varan indirim sizi bekliyor

Merhaba {{first_name}},

İçinizi ısıtacak bir haberimiz var: Montlarda %40'a varan indirim başladı!

İster kendinize yeni bir mont seçin, ister sevdiklerinize sıcacık bir sürpriz yapın. Online mağazamıza göz atın, size en çok yakışanı bulun.

Küçük bir hatırlatma: İndirim stoklarla sınırlı. Gözünüze kestirdiğiniz montu kaçırmamak için acele etmenizi öneririz.

Sıcacık günler dileriz!
```

### Son 10 günde alışveriş yapanlardan İstanbul ve Ankara'da yaşamayanlara iade sürelerini hatırlat.

SMS:

```text
Merhaba {{first_name}}, iade etmek istediğiniz bir ürün varsa iade sürenizi kontrol etmeyi unutmayın.
```

Email:

```text
İade sürenizi kaçırmayın

Merhaba {{first_name}},

Size küçük bir hatırlatma yapmak istedik: Satın aldığınız ürünlerin iadesi belirli bir süreyle sınırlıdır.

Ürünlerinizi henüz incelemediyseniz bunun için kısa bir zaman ayırmanızı öneririz. İade etmek istediğiniz bir ürün varsa sürenizi kontrol edin ve işlemi son ana bırakmayın.

Ürünlerinizden memnunsanız yapmanız gereken bir şey yok. Keyifle kullanmanızı dileriz.

Sevgiler
```

### Son 60 günde alışveriş yapan herkese memnuniyet anketi gönder. 3 gün içinde dolduranlara hediye çeki var.

SMS:

```text
Merhaba {{first_name}}, görüşünüz bizim için önemli. Memnuniyet anketimizi 3 gün içinde doldurun, hediye çeki sizin olsun!
```

Email:

```text
Görüşünüzü paylaşın, hediye çeki sizin olsun

Merhaba {{first_name}},

Alışveriş deneyiminiz hakkında ne düşündüğünüzü sizden duymak istiyoruz. Neleri beğendiniz, neleri daha iyi yapabiliriz? Memnuniyet anketimizde bizimle paylaşın.

Anketi 3 gün içinde dolduran herkese teşekkür olarak bir hediye çeki veriyoruz.

Olumlu ya da olumsuz, içten her yanıt bizim için değerli. Hediye çekinizi kaçırmamak için anketi 3 gün içinde doldurmayı unutmayın.

Zaman ayırdığınız için şimdiden teşekkür ederiz.

Sevgilerimizle
```
