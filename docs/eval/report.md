# How well Claude reads briefs and writes texts

Written by `make eval`, do not edit. The sample briefs and what is expected of Claude are in `backend/internal/eval/briefs.json`, its answers in `answers.jsonl` next to this file.

| Briefs | Read correctly | Would reach people whom the brief does not mean | Texts without a mistake |
|---|---|---|---|
| Held out: **the score** | **9 of 10** | 0 | **4 of 4** |
| For improving the prompts | 20 of 20 | 0 | 11 of 12 |

A brief is read correctly if the rule has the expected conditions. If something in the brief does not fit, the campaign has to stop and name every such request, and nothing else.

Texts are written for the briefs that fit. They are without a mistake if they pass the checks of the backend and say what the brief offers. They must not contain a number, a link or a promise that the brief does not have, markup, an internal detail of the brief, a hint how the readers were selected, or the name of the reader twice. This check does not find every invented statement and cannot say how a text sounds, so a person has to read them: they are below. The backend sent 0 of 16 first tries back.

Model `claude-opus-5-6`, asked between 29 December 2026 and 30 December 2026. 46 calls took 88031 input and 8451 output tokens, about 0.52 dollars.

## Mistakes in rules

Here and below are only the briefs for improving the prompts. The mistakes in the held-out briefs are counted but not shown: whoever fits the prompts to them makes the score worthless.

None.

## Texts

### Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.

SMS:

```text
Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor! %30 indirim fırsatını hatırlatalım dedik. Sepetine göz atmaya ne dersin?
```

Email:

```text
Sepetindeki ürünler için %30 indirim hatırlatması

Merhaba {{first_name}},

Sepetine eklediğin ürünler hâlâ seni bekliyor. Küçük bir hatırlatma yapalım istedik: %30 indirim fırsatın var!

Beğendiklerine yeniden göz atmak için güzel bir zaman. Sepetine dön, seçimlerini gözden geçir ve alışverişini gönül rahatlığıyla tamamla.

Şimdiden keyifli alışverişler!

Sevgiler
```

### Tüm kullanıcılara yeni yıl kutlaması gönder. Kampanya yok, sadece iyi dilek.

SMS:

```text
{{first_name}}, yeni yılınız kutlu olsun! Sağlık, huzur ve mutluluk dolu bir yıl dileriz.
```

Email:

```text
Yeni yılınız kutlu olsun!

Merhaba {{first_name}},

Bir yılı daha geride bırakırken, bizimle olduğunuz için size içtenlikle teşekkür ederiz.

Yeni yılın size ve sevdiklerinize sağlık, huzur ve mutluluk getirmesini diliyoruz. Güzel haberlerle, keyifli anlarla ve gerçekleşen hayallerle dolu bir yıl olsun.

Mutlu yıllar!
```

### istanbuldaki son 1 ayda sepete urun ekleyenlere mail at, kargo bedava

Email:

```text
Sepetinizdeki ürünler için kargo bedava

Merhaba {{first_name}},

Sepetinize eklediğiniz ürünleri hatırlatmak istedik. Üstelik güzel bir haberimiz var: Kargo bedava!

Beğendiğiniz ürünlere yeniden göz atmak için sepetinizi ziyaret edebilir, siparişinizi kargo ücreti ödemeden tamamlayabilirsiniz.

Keyifli alışverişler dileriz.
```

### Antep'teki ve Diyarbakır'daki kullanıcılara Ramazan paketi duyurusu. SMS yeterli.

SMS:

```text
Merhaba {{first_name}}, Ramazan paketimiz hazır! Sofranıza bereket katacak paketimizi mağazamızda keşfedin. Hayırlı Ramazanlar dileriz.
```

### Ankara'daki yeni mağazamızın açılışını tüm müşterilerimize duyur. Açılış 10 Ocak'ta.

SMS:

```text
Merhaba {{first_name}}, Ankara'daki yeni mağazamız 10 Ocak'ta açılıyor! Açılışta sizi de aramızda görmek isteriz.
```

Email:

```text
Ankara'daki yeni mağazamız 10 Ocak'ta açılıyor

Merhaba {{first_name}},

Sizinle güzel bir haber paylaşmak istiyoruz: Ankara'daki yeni mağazamız 10 Ocak'ta kapılarını açıyor!

Bugüne kadar internet üzerinden buluşuyorduk. Şimdi sizi mağazamızda da ağırlayacağımız için çok heyecanlıyız.

10 Ocak'ta yolunuz Ankara'ya düşerse açılışımıza bekleriz. O gün gelemezseniz de sorun değil, sizi daha sonra mağazamızda görmekten mutluluk duyarız.

Bu heyecanı bizimle paylaştığınız için teşekkür ederiz.

Görüşmek üzere!
```

### Bir yıldır bizden alışveriş yapmayanlara e-postayla büyük indirim haberini ver.

Email:

```text
Büyük indirim başladı, sizi de bekleriz

Merhaba {{first_name}},

Size güzel bir haberimiz var: Mağazamızda büyük indirim var!

Aklınızda olan bir ürün varsa ya da yalnızca yeni bir şeylere göz atmak istiyorsanız, şimdi tam zamanı. Online mağazamızı ziyaret edin, indirimli ürünleri rahatça inceleyin ve beğendiklerinizi sepetinize ekleyin.

Sizi mağazamızda görmekten mutluluk duyarız.

Keyifli alışverişler dileriz.
```

### Son 45 günde sepetine ürün eklememiş ve alışveriş de yapmamış kullanıcılara yeni koleksiyonu tanıt.

SMS:

```text
Merhaba {{first_name}}, yeni koleksiyonumuz sizi bekliyor! Yeni parçaları keşfetmek için mağazamıza göz atın.
```

Email:

```text
Yeni koleksiyonumuzla tanışın

Merhaba {{first_name}},

Yeni koleksiyonumuzu sizinle paylaşmaktan mutluluk duyuyoruz.

Belki uzun zamandır aradığınız bir parça, belki de hiç aklınızda olmayan bir favori sizi bekliyor. Koleksiyona dilediğiniz zaman göz atabilir, beğendiğiniz ürünleri kendi temponuzda inceleyebilirsiniz.

Yenilikleri keşfetmek için online mağazamızı ziyaret etmeniz yeterli.

Keyifli keşifler dileriz!
```

### Ege'nin incisi İzmir'de oturan müşterilere yaz indirimi duyurusu, SMS ve e-posta.

SMS:

```text
{{first_name}}, yaz indirimi sizi bekliyor! Yaz alışverişiniz için online mağazamıza göz atın.
```

Email:

```text
Yaz indirimi sizi bekliyor

{{first_name}}, size güzel bir haberimiz var: Online mağazamızda yaz indirimi zamanı!

Uzun günlerin ve güneşli havanın keyfini çıkarırken alışverişinizi de indirimli yapabilirsiniz. Aklınızda olan bir şey varsa şimdi bakmak için güzel bir fırsat.

Online mağazamızı ziyaret edin, yaz indirimini keşfedin ve beğendiklerinizi sepetinize ekleyin.

Keyifli alışverişler ve güzel bir yaz dileriz!
```

### Send an SMS to customers in Antalya who bought something in the last 14 days. Thank them and mention free returns.

- Mistake: the SMS does not say "thank"
- Mistake: the SMS does not say "free"
- Mistake: the SMS does not say "return"

SMS:

```text
{{first_name}}, alışverişiniz için teşekkür ederiz! Ürününüz içinize sinmezse ücretsiz iade hakkınız var.
```

### Merhaba ekip, yönetimle konuştuk, stok eritmemiz lazım. Depoda çok mont kaldı, o yüzden montlarda %40'a varan indirim yapıyoruz, stoklarla sınırlı. Trabzon, Konya ve Eskişehir'deki müşterilerimize duyuralım. Dili sıcak olsun, fazla uzatmayalım.

SMS:

```text
{{first_name}}, içinizi ısıtacak bir haberimiz var: Montlarda %40'a varan indirim başladı! Stoklarla sınırlı, kaçırmayın.
```

Email:

```text
Montlarda %40'a varan indirim sizi bekliyor

Merhaba {{first_name}},

İçinizi ısıtacak bir haberimiz var: Montlarda %40'a varan indirim başladı!

Soğuk günlerde sizi sıcacık tutacak yeni montunuzu şimdi avantajlı fiyatlarla seçebilirsiniz. İster kendiniz için, ister sevdikleriniz için.

İndirim stoklarla sınırlı. Beğendiğiniz modeli kaçırmamak için mağazamıza göz atmayı unutmayın.

Sıcacık günler dileriz!
```

### Son 10 günde alışveriş yapanlardan İstanbul ve Ankara'da yaşamayanlara iade sürelerini hatırlat.

SMS:

```text
{{first_name}}, iade süresini hatırlatmak isteriz. Ürününüzü iade etmeyi düşünüyorsanız lütfen süre dolmadan işlemlerinizi başlatın.
```

Email:

```text
İade sürenizi kaçırmayın

{{first_name}}, alışverişiniz için teşekkür ederiz.

Ürünlerinizden memnun kaldığınızı umuyoruz. Yine de iade etmek istediğiniz bir ürün varsa, iade süresini gözden kaçırmamanız için size kısa bir hatırlatma yapmak istedik.

Ürünlerinizi henüz incelemediyseniz bunun için biraz zaman ayırmanızı öneririz. İade etmeye karar verirseniz, siparişiniz için geçerli olan iade süresini kontrol edip işlemlerinizi süre dolmadan başlatabilirsiniz.

Ürünlerinizden memnunsanız herhangi bir işlem yapmanıza gerek yok. Güle güle kullanın!

Sevgilerimizle
```

### Son 60 günde alışveriş yapan herkese memnuniyet anketi gönder. 3 gün içinde dolduranlara hediye çeki var.

SMS:

```text
{{first_name}}, görüşünüz bizim için değerli. Memnuniyet anketimizi 3 gün içinde doldurun, hediye çeki kazanın!
```

Email:

```text
Görüşünüzü paylaşın, hediye çekiniz bizden

Merhaba {{first_name}},

Bizi tercih ettiğiniz için teşekkür ederiz. Size daha iyi hizmet verebilmek için alışveriş deneyiminizi sizden dinlemek istiyoruz.

Nelerden memnun kaldınız, neleri daha iyi yapabiliriz? Memnuniyet anketimizi doldurarak düşüncelerinizi bizimle paylaşabilirsiniz.

Anketi 3 gün içinde dolduran herkese teşekkür olarak bir hediye çeki veriyoruz.

Zaman ayırdığınız için şimdiden teşekkür ederiz.

Sevgiler
```
