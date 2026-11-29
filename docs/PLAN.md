# LibreChair: Proje Planı (v2: Go + React, onay bekliyor)

Açık kaynak, kendi sunucunuzda çalışan, EasyChair benzeri konferans yönetim sistemi.
Tek kurulumda birden çok konferans barındırılır. Düzenleme kurulları başvurur, site yöneticisi onaylar,
her konferans (ör. "XYZ 2027 Nisan", "XYZ 2027 Mayıs") kendi süreciyle ilerler:
çağrı → bildiri gönderimi → hakemlik → karar → kabul mektubu → katılım belgesi.

---

## 1. Roller

| Rol | Ne yapar |
|---|---|
| Site yöneticisi | Konferans başvurularını onaylar/reddeder, sistemi yönetir |
| Konferans başkanı (chair) | Konferansı yapılandırır, hakem davet eder, atama yapar, karar verir, mektup/belge üretir |
| Hakem (PC üyesi) | Bildiri tercihi (bidding) yapar, atanan bildirileri değerlendirir, tartışmaya katılır |
| Yazar | Bildiri gönderir, düzenler, geri çeker, son halini (camera-ready) yükler, sonuçları ve belgeleri görür |

---

## 2. Özellikler

### 2.1 Sizin istedikleriniz
- Düzenleme kurulunun konferans başvurusu yapması ve site yöneticisinin onayı
- Yılda birden fazla edisyon (Nisan/Mayıs), her birinin ayrı oluşturulması
- Yazar girişi ve bildiri (PDF) yükleme
- Hakem girişi ve değerlendirme süreci
- Gönderim sonrası "bildiriniz alındı" e-postası
- Hakem değerlendirme sonucunun yazara e-postayla bildirilmesi
- Hakemlere atama bildirimi ve süre hatırlatma e-postaları
- Şablonu sizin belirlediğiniz **Kabul Mektubu (PDF)**: ek olarak gönderme veya indirme linki
- "Sunum yapıldı" işaretlemesi sonrası şablona göre **Katılım Belgesi (PDF)**: e-posta veya link
- Her gönderimden sonra **AI özet + AI hakem taslağı**. Hakem bunu düzenleyip kendi değerlendirmesi olarak gönderir
- Üyelik, e-posta doğrulama, şifre sıfırlama/değiştirme

### 2.2 Benim eklemeyi önerdiklerim

**Temel (MVP'ye girmeli)**
- **Seri ve edisyon klonlama:** Mayıs konferansını Nisan'dan tek tıkla kopyalama (ayarlar, track'ler, konular, e-posta ve belge şablonları, isteğe bağlı hakem listesi)
- **Track ve konu (topic)** tanımları
- **Tek kör / çift kör hakemlik:** Çift körde hakem yazar adlarını görmez
- **Hakem daveti** e-postayla, kabul/ret linkiyle
- **Çıkar çatışması:** Yazar, hakem ve başkan beyan edebilir. Ayrıca otomatik çatışma (aynı e-posta, aynı kurum)
- **Bidding:** Hakemler bildirilere "istekliyim / olur / gerekirse / istemem" der
- **Otomatik atama:** Bidding, konu uzmanlığı, hakem yükü ve çatışmalar dikkate alınır. Elle düzeltme yapılabilir
- **Değerlendirme formu:** Genel puan (-3..+3), güven (1-5), özgünlük, teknik kalite, netlik, uygunluk. Yazara yorumlar ve kurula gizli yorumlar ayrı tutulur
- **Hakem tartışma alanı:** Bildiri başına, yazarlara görünmez
- **Karar ekranı:** Puan ortalaması ve sapmayla sıralı liste, toplu kabul/ret ve toplu bildirim
- **E-posta şablon editörü:** Konferans başına, `{{.YazarAdi}}`, `{{.BildiriBasligi}}` gibi yer tutucular ve canlı önizleme
- **E-posta kaydı ve toplu e-posta:** Ör. "tüm kabul edilen yazarlara" veya "değerlendirmesini bitirmeyen hakemlere"
- **Belge doğrulama:** Her mektup ve sertifikada QR kod ile "bu belge gerçek mi" sayfası. Belge iptal edilebilir
- **Camera-ready yükleme** aşaması
- **Dosyalar gizli:** Bildiriler herkese açık bir URL'de durmaz, yalnızca yetki kontrolüyle indirilir
- **AI konferans bazında açılıp kapatılabilir** (onay/aydınlatma süreci sizin tarafınızda, manuel)
- **Arayüz yalnızca İngilizce** (çok dillilik yok)

**AI tarafında ek fikirler**
- **Çift kör ihlal kontrolü:** PDF'te yazar adı, kurum veya kendine atıf izi var mı?
- **Kapsam uygunluğu:** Bildiri konferans konularına uyuyor mu?
- **Format kontrolü:** Sayfa sayısı, şablon, özet uzunluğu
- **Hakem önerisi:** Bildiri ile hakem uzmanlığı arasındaki benzerliğe göre atamaya yardım
- **Değerlendirme kalite uyarısı:** Çok kısa veya yüzeysel yorumlar başkana işaretlenir
- Başkan, konferansa özel AI değerlendirme talimatları yazabilir

**Sonraki sürümler**
- Program/oturum planlayıcı (hangi bildiri hangi salonda, saat kaçta)
- Bildiri kitabı veya özet kitabı PDF üretimi, CSV/Excel ve ZIP dışa aktarımı
- Kayıt ve ücret takibi
- ORCID ile giriş, Google/kurumsal SSO
- İntihal servisi entegrasyonu (iThenticate vb.)
- İstatistik paneli (ülke, kurum, kabul oranı, hakem performansı)
- Denetim kaydı (kim neyi ne zaman değiştirdi)

---

## 3. Mimari: Go backend + React ön yüz

### 3.1 Genel yaklaşım: modüler monolit

Tek bir Go uygulaması, içinde birbirinden net sınırlarla ayrılmış modüller. Mikroservis **değil**.
Bu ölçekte (yılda birkaç konferans, birkaç bin kullanıcı) mikroservis yalnızca operasyon yükü getirir.
Modüller yalnızca birbirlerinin servis arayüzleri ve olaylar (event) üzerinden konuşur,
veritabanı tablolarına doğrudan dokunmaz. İleride bir modül (ör. AI) ayrı servise çıkarılmak istenirse kolayca ayrılır.

```
┌────────────────────────── Tarayıcı ──────────────────────────┐
│  React SPA (TypeScript, Vite)  ← OpenAPI'den üretilmiş istemci │
└──────────────────────────────┬────────────────────────────────┘
                               │ HTTPS, REST/JSON, oturum çerezi
┌──────────────────────────────▼────────────────────────────────┐
│  librechair (tek Go binary'si, React build'i içine gömülü)     │
│  ┌─────────┐ ┌──────────┐ ┌──────────┐ ┌────────┐ ┌─────────┐  │
│  │identity │ │conference│ │submission│ │ review │ │   ai    │  │
│  └─────────┘ └──────────┘ └──────────┘ └────────┘ └─────────┘  │
│  ┌─────────────┐ ┌──────────┐   olay yolu (event bus)          │
│  │notification │ │ document │   ← "BildiriGönderildi" vb.      │
│  └─────────────┘ └──────────┘                                  │
│  platform: config · db · auth · storage · mailer · pdf · queue │
└──────┬───────────────┬──────────────────┬─────────────────────┘
       │               │                  │
  PostgreSQL     Dosya deposu        Gotenberg (HTML→PDF)
 (veri + iş       (disk veya         Anthropic API (AI)
   kuyruğu)        S3/MinIO)         SMTP (e-posta)
```

Aynı binary iki modda çalışır: `librechair serve` (web/API) ve `librechair worker`
(e-posta, AI, PDF ve hatırlatma işleri). Küçük kurulumda ikisi tek süreçte de çalışabilir.

### 3.2 Backend teknoloji seçimleri (Go)

| İhtiyaç | Seçim | Neden |
|---|---|---|
| Dil | Go 1.25+ | Hızlı, tek binary, kolay dağıtım |
| HTTP router | `chi` | Standart `net/http` uyumlu, hafif, middleware ekosistemi iyi |
| API sözleşmesi | **OpenAPI 3.1 (spec-first)** + `oapi-codegen` | Backend ve frontend aynı sözleşmeden kod üretir. Paralel geliştirmenin temeli |
| Veritabanı | PostgreSQL 17+ | Gerekçesi için 3.7'ye bakın |
| DB erişimi | `pgx` + **`sqlc`** | Düz SQL yazılır, tip güvenli Go kodu üretilir. ORM sihri yok |
| Migration | `goose` | Basit, SQL dosyalarıyla |
| İş kuyruğu + zamanlayıcı | **`river`** (PostgreSQL tabanlı) | Ek Redis gerekmez. Tekrar deneme ve periyodik işler (hatırlatmalar) hazır. İş, veritabanı işlemiyle aynı transaction'da kuyruğa girer, kaybolmaz |
| Kimlik doğrulama | Sunucu tarafı oturum (Postgres) + HttpOnly/Secure/SameSite çerez, `argon2id` şifre hash'i, CSRF koruması | Aynı alan adındaki SPA için JWT'den daha güvenli ve basit. Oturum anında iptal edilebilir |
| Yetkilendirme | Rol tabanlı (site admin / chair / PC / yazar), konferans bazında, middleware + servis katmanında kontrol | |
| E-posta | `wneessen/go-mail` + `text/template` / `html/template` | Şablonlar veritabanında, konferans bazında özelleştirilebilir |
| PDF | **Gotenberg** (Docker'da Chromium tabanlı HTML→PDF servisi) | Sizin verdiğiniz HTML/CSS şablonları birebir basılır. Saf Go PDF kütüphaneleri serbest şablon için yetersiz |
| QR kod | `skip2/go-qrcode` | |
| Dosya deposu | Arayüz: yerel disk veya S3 uyumlu (MinIO) | Sunucu seçiminize göre |
| AI | Resmî **Anthropic Go SDK** (`anthropic-sdk-go`) | PDF'i doğrudan modele verir, yapılandırılmış (JSON şemalı) çıktı alır |
| Loglama | `log/slog` (standart) | |
| Konfigürasyon | Ortam değişkenleri (`.env`) | |
| Test | `testing` + `testcontainers-go` (gerçek Postgres ile) | |

### 3.3 Ön yüz teknoloji seçimleri (React)

| İhtiyaç | Seçim |
|---|---|
| Temel | React 19 + TypeScript + Vite |
| Yönlendirme | TanStack Router (tip güvenli rotalar) |
| Sunucu verisi | TanStack Query + OpenAPI'den üretilmiş istemci (`orval` veya `openapi-typescript`) |
| Formlar | react-hook-form + zod |
| Arayüz bileşenleri | Tailwind CSS + shadcn/ui (modern, erişilebilir, özelleştirilebilir) |
| Tablolar | TanStack Table (bildiri listeleri, atama matrisi, karar ekranı) |
| Şablon editörü | CodeMirror ile HTML editörü, yer tutucu listesi ve canlı PDF önizleme |
| Dağıtım | `vite build` çıktısı Go binary'sine `embed` ile gömülür. Tek dosya, tek container |

### 3.4 Klasör yapısı

```
librechair/
├── cmd/librechair/main.go        # serve | worker | migrate | createadmin
├── api/openapi.yaml              # tek doğruluk kaynağı: tüm endpoint'ler ve tipler
├── internal/
│   ├── platform/                 # modüllerin ortak altyapısı
│   │   ├── config/  db/  httpx/  auth/  authz/
│   │   ├── storage/ mailer/  pdf/  queue/  events/
│   └── modules/
│       ├── identity/             # kullanıcı, oturum, doğrulama, şifre sıfırlama, profil
│       ├── conference/           # başvuru/onay, seri, edisyon, ayarlar, track, topic, üyeler, davet, klonlama
│       ├── submission/           # bildiri, yazarlar, dosyalar, geri çekme, camera-ready
│       ├── review/               # bidding, çatışma, atama, değerlendirme, tartışma, karar, hatırlatma
│       ├── notification/         # e-posta şablonları, outbox, toplu e-posta, e-posta kaydı
│       ├── document/             # mektup/sertifika şablonları, üretim, indirme, doğrulama
│       └── ai/                   # PDF → özet + taslak değerlendirme
│           # her modülde aynı iç düzen:
│           #   module.go  (rotaları, işleri ve olay aboneliklerini kaydeder)
│           #   handler.go (HTTP ↔ servis)   service.go (iş kuralları)
│           #   store.go + queries/*.sql (sqlc)   jobs.go   *_test.go
├── db/migrations/                # goose SQL migration'ları
├── web/                          # React uygulaması
│   └── src/ app/ routes/ features/{auth,conference,submission,review,chair,documents}/ components/
├── deploy/docker-compose.yml     # librechair + postgres + gotenberg (+ isteğe bağlı minio)
└── docs/
```

### 3.5 Modüller arası iletişim (olaylar)

| Olay | Kim yayınlar | Kim dinler → ne yapar |
|---|---|---|
| `ConferenceRequested` / `ConferenceApproved` | conference | notification → yöneticiye/başvurana e-posta |
| `SubmissionCreated` / `PaperUploaded` | submission | notification → "bildiriniz alındı"; ai → analiz işi kuyruğa |
| `ReviewerAssigned` | review | notification → hakeme atama e-postası |
| `ReviewDueSoon` / `ReviewOverdue` (periyodik iş) | review | notification → hatırlatma |
| `DecisionMade` | review | notification → sonuç e-postası (+ yorumlar); document → kabul mektubu üret, e-postaya ekle |
| `PaperPresented` | submission | document → sertifika üret; notification → link/ek ile e-posta |

Olaylar river kuyruğu üzerinden taşınır: işlem başarılıysa olay da garantili işlenir, sunucu çökse bile kaybolmaz.

### 3.6 Güvenlik temel kuralları
- Her endpoint'te konferans bazlı yetki kontrolü (ör. hakem yalnızca kendisine atanan bildiriyi görür)
- Çift körde yazar bilgisi API yanıtından **sunucu tarafında** çıkarılır, ön yüzde saklanmakla yetinilmez
- Dosyalar yetki kontrollü endpoint'ten akıtılır. Yükleme boyutu ve MIME tipi doğrulanır
- Giriş ve şifre sıfırlamada hız sınırı. E-posta doğrulama ve sıfırlama token'ları tek kullanımlık ve süreli
- Belge doğrulama linkleri tahmin edilemez UUID'lerle

### 3.7 Veritabanı seçimi: neden PostgreSQL (document DB değil)

- **Veri doğası gereği ilişkisel:** konferans → bildiri → yazarlar; bildiri ↔ hakem (atama, bidding, çatışma) → değerlendirme. Ekranların çoğu birleştirme (join) sorgusu: "bu hakemin çatışmasız, bidding'i olan, yükü dolmamış bildirileri", "puan ortalamasına göre sıralı karar listesi". Document DB'de bunlar ya veri tekrarıyla ya da uygulama kodunda elle birleştirmeyle çözülür.
- **Bütünlük kuralları veritabanında:** "bir hakem aynı bildiriye iki kez atanamaz", "bildiri numarası konferans içinde benzersiz", "silinen konferansın bildirileri de silinir". Bunlar PostgreSQL'de kısıt (constraint) olarak garanti edilir, uygulama hatası veriyi bozamaz.
- **Transaction:** Karar kaydı, e-posta işi ve mektup üretim işi tek işlemde ya hep birlikte yazılır ya hiç yazılmaz. İş kuyruğu (river) da aynı veritabanında olduğu için ayrı bir kuyruk sunucusu gerekmez.
- **Esnek veri gerektiğinde JSONB:** AI çıktısı, konferans ayarları ve ileride özelleştirilebilir değerlendirme formu alanları JSONB sütunlarında belge gibi saklanır ve sorgulanır. Yani document DB'nin esnekliği gerektiği yerde zaten var.
- **Lisans:** PostgreSQL gerçek anlamda özgür yazılım (PostgreSQL License, BSD benzeri). En bilinen document DB olan MongoDB ise 2018'den beri SSPL lisanslı; OSI bu lisansı açık kaynak kabul etmiyor, Debian ve Fedora da dağıtmıyor. Projeyi açık kaynak yayınlayacağımız için bu önemli.
- **Özgür lisanslı document DB alternatifleri** (FerretDB, CouchDB) var. Ama ilişkisel bu veri modelinde yukarıdaki dezavantajlar aynen geçerli. FerretDB zaten arka planda PostgreSQL kullanıyor.
- **Operasyon:** Her üniversite BT ekibi PostgreSQL'i tanır. Yedekleme (`pg_dump`) ve barındırma kolay, Docker imajı resmi.

**Sonuç:** PostgreSQL + gerektiği yerde JSONB.

---

## 4. AI hattı

1. PDF yüklenir. Konferansta AI açıksa `SubmissionCreated` olayı ai modülünde analiz işini başlatır
2. PDF doğrudan Claude'a doküman olarak gönderilir (şekil ve tablolarla birlikte okunur). Varsayılan model `claude-opus-5-5`, ayardan değiştirilebilir
3. JSON şemalı yapılandırılmış çıktı: özet, ana katkılar, güçlü ve zayıf yönler, yazara yorumlar, önerilen puanlar, çift kör ihlali ve kapsam uyarıları
4. Hakem formunda yan panelde gösterilir. "AI taslağını forma aktar" ile alanlar dolar, hakem düzenleyip gönderir
5. Değerlendirmenin AI taslağından başlayıp başlamadığı kaydedilir (başkan görür)
6. Başarısız olursa otomatik tekrar denenir. Başkan elle yeniden çalıştırabilir. API anahtarı yoksa özellik kendiliğinden gizlenir
7. Token kullanımı konferans bazında kaydedilir (maliyet takibi)

---

## 5. Geliştirme agent'ları

`.claude/agents/` altında tanımlanacak alt-agent'lar. Paralel çalışmanın anahtarı **OpenAPI sözleşmesi**:
backend ve frontend agent'ları aynı sözleşmeye karşı aynı anda çalışabilir.

| Agent | Sorumluluk |
|---|---|
| **lead-architect** | `openapi.yaml`, veritabanı şeması, `platform/` katmanı, olay listesi, entegrasyon. Diğer agent'ları yönlendirir |
| **go-identity-conference** | identity + conference modülleri |
| **go-submission-review** | submission + review modülleri (atama algoritması dahil) |
| **go-notification-document** | e-posta şablonları ve outbox, PDF üretimi (Gotenberg), QR doğrulama |
| **go-ai** | AI modülü: istem tasarımı, yapılandırılmış çıktı, hata ve maliyet yönetimi |
| **react-shell** | Tasarım sistemi, layout, auth sayfaları, yönlendirme, üretilen API istemcisi |
| **react-author-reviewer** | Yazar ekranları (gönderim, bildirilerim) ve hakem ekranları (bidding, AI panelli değerlendirme formu) |
| **react-chair** | Başkan ekranları: ayarlar, üyeler, atama matrisi, karar ekranı, şablon editörleri, toplu e-posta |
| **qa-tester** | Go entegrasyon testleri, Playwright ile uçtan uca senaryolar, yetki ve güvenlik kontrolleri |

Sıra:
1. lead sözleşmeyi, şemayı ve platformu kurar
2. 4 Go agent'ı ile 3 React agent'ı paralel çalışır (her biri kendi klasöründe)
3. lead entegre eder, QA test eder

---

## 6. Aşamalar

| Aşama | İçerik | Çıktı |
|---|---|---|
| 0. Karar | Bu planın onayı, açık soruların cevabı | Onay |
| 1. Temel | Repo, OpenAPI iskeleti, DB şeması, platform katmanı, auth (kayıt, giriş, doğrulama, şifre sıfırlama), React iskeleti ve tasarım sistemi | Giriş yapılabilen boş uygulama |
| 2. Konferans | Başvuru ve onay, seri ve edisyon, ayarlar, track ve topic, hakem daveti, klonlama | Konferans oluşturulabilir |
| 3. Gönderim | Bildiri gönderimi, dosyalar, e-posta altyapısı, "alındı" e-postası | Yazarlar bildiri yükleyebilir |
| 4. Hakemlik | Bidding, çatışma, atama, değerlendirme formu, hatırlatmalar, tartışma | Değerlendirme yapılabilir |
| 5. AI | Özet ve taslak değerlendirme, hakem panelinde gösterim | AI destekli hakemlik |
| 6. Karar ve belgeler | Kararlar, sonuç e-postaları, kabul mektubu, camera-ready, sunum işaretleme, sertifika, QR doğrulama | Konferans sonuna kadar tam akış |
| 7. Yayın | Docker Compose kurulum, dokümantasyon, uçtan uca testler, pilot (Nisan konferansı) | Canlıya hazır sürüm |

---

## 7. Sizden karar beklenenler

1. **Lisans:** AGPL-3.0 (önerim: kodu değiştirip sunucuda çalıştıranlar da açık tutmak zorunda) mı, MIT mi?
2. **Barındırma:** Üniversite sunucusu (Linux + Docker var mı?) mı, bulut mu? Dosyalar diskte mi, S3/MinIO'da mı?
3. **E-posta:** Üniversitenin SMTP sunucusu kullanılabilir mi?
4. **AI:** Anthropic API anahtarı kimin adına alınacak?
5. **EasyChair incelemesi:** Şifrenizi benim girmem mümkün değil. İsterseniz uygulama içindeki tarayıcıda kendiniz giriş yapın, ben o oturum üzerinden ekranları inceleyip eksik özellik var mı bakayım.
6. **Geliştirme ortamı:** Bu makinede Go kurulu değil (Node 26 var). Başladığımızda `brew install go` ile kurmam gerekecek.
