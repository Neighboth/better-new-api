# Round 6 — dağıtım önkoşulları ve doğrulanmamış ortamlar

Bu kayıt yerel uygulama tesliminin production'a aktarılmasında gereken
yapılandırmayı açıklar. Güncel test sonuçları ve 36 madde için
[Round 6 kabul kaydı](ROUND6-ACCEPTANCE-2026-12-30.md) kullanılır. Önceden alınan
yerel tarayıcı görüntüleri sentetik fixture verisidir; canlı sağlayıcı kabulü
sayılmaz. Kullanıcının son isteğiyle yeni SS turu yapılmaz.

## Sandbox ve JS sayfa okuyucu

- Linux'ta non-root servis hesabı, bubblewrap/user namespace ve delege edilmiş
  cgroup-v2 `cpu`, `memory`, `pids` controller'ları gerekir. Ayrılmış runtime
  `PLAYGROUND_SANDBOX_RUNTIME_ROOT` altında, root dizini ve içerikleri
  güvenilir/non-writable olmalıdır. Cgroup kökü
  `PLAYGROUND_SANDBOX_CGROUP_ROOT` ile verilir. Eksik sınırda yürütme kapalıdır.
- Dockerfile ayrı pinned runtime stage'i içerir. WSL kullanıcı scope'u ve ayrı
  Debian Bookworm runtime ile gerçek kaynak/paket/kalıcılık testleri geçti;
  Docker engine/image build ve üretim container kabulü yapılmadı.
- `memory.max`, swap kapatma, `pids.max=128`, `cpu.max`, `CLONE_INTO_CGROUP`,
  süre aşımında tüm descendant grubunu öldürme ve boş cgroup'u bekleme hedef
  sunucuda da çalışmalıdır. Sanal V8 CodeRange rezervasyonu RAM cgroup
  limitinin yerine geçmez.
- İzinli public HTTP/HTTPS yalnız DNS-pinned broker'dan geçer. Üretim site,
  sibling tenant ve yönetim hostname'leri için
  `PLAYGROUND_SANDBOX_DENY_HOSTS` dahil ağ politikası gözden geçirilmelidir.
- `/proc` host-global girdileri maskelenmiştir; ortak kernel syscall'ları
  kapasite bilgisi verebilir. MicroVM düzeyinde host/sibling gizliliği
  sağlandığı iddia edilmez. Daha güçlü ayrım için ayrı execution fleet tasarımı
  [Playground izolasyon belgesindedir](playground-isolation.md).
- JS reader gerçek Chromium ile DOM hydration testinden geçti. Pinned renderer
  image, production CPU/RAM/PID yükü, container removal ve uzun süreli ağ kabulü
  ayrıca doğrulanmalıdır. Üçüncü taraf challenge/403/429 sonucu başarı diye
  gizlenmez veya başka kimlikle aşılmaz.

## Deepgram native, async callback ve ücret

- `/deepgram` altında sekiz native HTTP/WebSocket route'u vardır. Routing
  modeli query `model` üzerinden seçilir; upstream'e kanal mapping uygulanır.
  İstemcinin rastgele callback URL'si ve özel Voice Agent endpoint/credentials
  alanları reddedilir. Ürün/parametre sınırları
  [relay entegrasyon belgesindedir](round6-relay-integration.md).
- Async STT için `DEEPGRAM_CALLBACK_BASE_URL=https://<public-gateway-origin>`
  gerekir. HTTP yalnız loopback test içindir. Userinfo/query/fragment/raw path
  kabul edilmez. Reverse proxy `POST /deepgram/v1/callbacks/:callback_token`
  yolunu ve HTTP Basic header'ını gateway'e ulaştırmalıdır.
- Callback'in yetkisi rastgele path token + job'a özel Basic secret'tır;
  sağlayıcı dijital imzası değildir. Uygulama yalnız digest saklar; proxy ve
  başka erişim günlükleri de token, query ve auth bilgisini kaydetmemelidir.
- `GET /deepgram/v1/jobs/:job_id` aynı kullanıcı ve aynı API token'ıyla okunur;
  sonuç `private, no-store` döner. `DeepgramAsyncRetention=72h` sorguda
  uygulanır ve saatlik cleanup eski job/result satırlarını fiziksel siler.
  Çok instance ve harici log/backup saklama politikaları buna göre ayarlanır.
- Açık `ModelPrice` flat native ücreti, async submit'te geçerli upstream
  `request_id` kalıcı bağlandıktan sonra bir kez settle edilir. Başarılı submit
  sonrasındaki callback failure otomatik iade oluşturmaz. Belirsiz submit,
  sağlayıcıda kabul edilip gateway'de saklanamayan yanıt veya itiraz için
  reconciliation süreci gerekir; otomatik ikinci submit yapılmaz.
- Gerçek Deepgram entitlement, callback delivery, ses kalitesi ve sağlayıcı
  faturalaması ile NVIDIA kesinti/fallback kabulü bu ortamda doğrulanmadı.

## Ödeme ve model bağışı

- Restart ve instance'lar arasında aynı güçlü, en az 32 karakterlik açık env
  `CRYPTO_SECRET`; yoksa aynı nitelikte `SESSION_SECRET` gerekir. Gateway/order
  doğrulama snapshot'ları buna bağlı şifrelenir; sırları veya ham callback
  gövdelerini operasyon raporuna yazmayın.
- Site ödeme uygunluğu onayı, etkin yöntem ve modelin bağış sağlayıcı listesi
  birlikte uygulanır. Site/yöntem/sağlayıcı/dinamik minimumunun maksimumu
  sunucuda yukarı cent'e yuvarlanır; manuel kriptoda ağ/cüzdan tabanı da vardır.
  Destek listesi [ödeme entegrasyon matrisindedir](round6-payments-integration.md).
- PayGate dedicated merchant API + merchant checkout ve imzalı olumlu callback
  kanıtı gerekir; belgelenmiş sandbox yoktur. NOWPayments ve ePayVista ayrı
  sandbox credentials/profilleri kullanır. NOWPayments sandbox bakım uyarısı
  nedeniyle production eşdeğerliği varsayılmaz. ePayVista callback origin'i
  merchant portalında her ortam için kaydedilmelidir.
- CryptoNow doğru resmi merchant auth/create/signature/sandbox sözleşmesi
  sağlanana kadar kapalıdır. Benzer isimli consumer ürün merchant gateway
  protokolü olarak kullanılmaz.
- EPay, Stripe, manuel kripto ve dokuz hosted bağış yöntemi uygulanmıştır.
  EPay `money` tutarının ISO kodu bilinmez; merchant currency olarak gösterilir.
  Bağış muhasebesi USD, cüzdana eklenecek kota sıfırdır.
- Direct Link'te doğrulanabilir ödeme callback'i yoktur; Shopier mevcut imzası
  tahsil edilen tutarı kapsamaz. Bu siparişler review durumunda tutulur;
  redirect/tıklama veya yalnız referans imzası otomatik ödeme onayı değildir.
- Manuel kriptoda TxID bildirimi ödeme kanıtının kullanıcı beyanıdır. Unique
  claim, sahip/model/tutar/ağ/adres bağı ve transaction bütünlüğü yerelde
  sınanmıştır; admin zincir ve merchant incelemesini ayrıca yapar.
- Hosted sandbox/test kayıtları gerçek bağış/bakiye oluşturmaz. Aynı UUID ile
  recovery ikinci invoice açmaz; `creation_unknown`/`review_required` siparişte
  talimatlar gizlenir. Belirsiz creation, partial/excess/refund ve belgesiz
  expiry için merchant reconciliation gerekir.
- Canlı merchant hesabı, charge, ödeme veya sağlayıcı imzalı olumlu callback
  kullanılmadı. Yerel signature fixture'ları yalnız protokol regresyonudur.

## Veritabanı, kalıcılık ve dış erişim

- Normal/hızlı SQLite migration, restart/idempotency ve kritik migration hata
  yayılımı doğrulandı. MySQL/PostgreSQL runtime migration, özellikle büyük
  Deepgram result alanı, uzun prompt ve concurrent ledger işlemleri gerçek
  sürüm/veri setiyle staging'de doğrulanmalıdır. Dağıtımdan önce yedek alınır.
- Blog grant store bounded ve process-local'dır; çok instance için sticky
  routing veya aynı güvenlik bağlarını koruyan ortak bounded store gerekir.
  Playback/download/media dosyaları için private containment ve cleanup aynı
  depolama köküne uygulanmalıdır.
- Canlı Discord guild izinleri/medya wizard'ı/72 saat operasyonu, Artificial
  Analysis credentials ve resmi sağlayıcı entitlement kabulü yerel fixture'ın
  dışında kalır. Production Studio 401 için deployed binary/header/proxy
  zincirinin incelenmesi gerekir; yerel login-session zinciri çalışmaktadır.
- Saklanmamış veya redacted/truncated tarihsel IP/payload geri üretilemez.
  Canlı WebSocket medya ve tüm provider formatlarının capture'ı doğrulanmadı.
