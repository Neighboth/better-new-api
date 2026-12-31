# 13 Aralık 2026 — kullanıcı isteği, yeniden denetim ve devam kaydı

**Son durum — Round 7, 1 Ocak 2027:** Kullanıcının sonraki 33 maddelik onarım
talebi ve güncel sonuçlar [Round 7 raporunda](docs/ROUND7-REPAIRS.md) tutulur.
Çalışma ana ajan tarafından yapıldı; yeni subagent veya kapsamlı SS/tam suite
başlatılmadı. Üretim CasaOS/Docker ortamı doğrudan incelendi, renderer ve
cgroup/AppArmor sandbox yolu kuruldu. WARP UDP dönüş trafiği, Aepi 401,
Sub2API resmi istemci şartı ve tam host kapasitesi gizliliği açık sınırlardır.
Aşağıdaki Round 6 ve daha eski kayıtlar tarihseldir; özellikle CryptoNow doğru
cryptnow.io v2 sözleşmesiyle bu turda güncellendi. Round 6 kabul ve test geçmişi
[kabul kaydında](docs/ROUND6-ACCEPTANCE-2026-12-30.md) ve
[teslim raporunda](docs/ROUND6-DELIVERY-2026-12-31.md) korunur.

**Güncel kapsam notu (Dilim 51):** 20 Aralık'taki genişletilmiş proxy/tünel isteği nedeniyle R29–R32 yeniden `IN_PROGRESS`. Hourly uncapped public-list ingestion, automatic pinned Psiphon runtime provisioning, and the SMTP timeout-fixture repair are implemented and pass local Go/build checks. Psiphon clientlib Go-kütüphanesi gömme araştırması 21 Aralık'ta tamamlandı ve **uygulanmadı**: process-global notice writer/datastore per-channel yaşam döngüsüyle çakışıyor, kurulu Go 1.27.0'da runtime panic var, GPL-3.0 kararı çözülmedi; üretim alt süreç olarak kalıyor. Bilinmeyen proxy türleri artık ayrı `proxy_protocol` metadatasından gelir ve tür hücresi boş gösterilir (URL scheme'den türetilmez). The full frontend suite remains 1 test short of green. Tor/WARP/WireGuard transports, channel-target admission, and live evidence of 24 distinct exits remain incomplete. `VERIFIED_LOCAL` applies only to the stated environment and behavior. GitHub push is not production deployment.

[Madde bazında sonuçlar](#kabul-listesi-yeniden-gönderilen-isteğin-tekrarları-birleştirildi) · [Eski rapordaki düzeltmeler](#eski-raporla-karşılaştırma) · [Engeller ve gereken kanıt](#devam-kaydı)

## Bağlam kaybına karşı çalışma sözleşmesi

- Bu dosya 13 Aralık'ta yeniden gönderilen isteğin kalıcı kabul listesidir.
  Önceki 30 maddelik rapordaki DONE etiketleri bu isteğin karşılandığına kanıt değildir.
- Her bağlam yenilenmesinde/compact sonrasında önce bu dosyanın tamamını, sonra
  `git status` ve son diff'i oku. Bir sonraki işi aşağıdaki devam kaydından seç.
- Aynı maddenin UI, backend, gerçek çağıranı ve testini ayrı ayrı izle. Kodda bir
  yardımcı fonksiyon bulunması veya mock testinin geçmesi özelliğin tamamlandığı
  anlamına gelmez. İstenen davranışı daha dar bir davranışla değiştirip DONE deme.
- Durumlar: OPEN, IN_PROGRESS, VERIFIED_LOCAL, BLOCKED, NOT_SUPPORTED. Gerçek
  Linux/production kanıtı olmayan iddialar VERIFIED_LOCAL ile bile kapatılamaz.
- Her değişiklikte önce sorunu yeniden üreten testi çalıştır, sonra çözüm ve test
  komutunu/sonucunu bu dosyaya yaz. Çalıştırılmamış testi geçmiş gibi gösterme.
- Her tamamlanan bağımsız dilimi test et, commit et, GitHub'a pushla ve uzak ref'i
  doğrula. Son raporda bütün kimlikleri ve açık/engelli maddeleri tek tek listele.
- Üçüncü taraf 429 yanıtını IP/kimlik değiştirerek aşma. Retry-After/cooldown'a uy.
  Sıfır hata, Gmail kutusu kesin varlık kontrolü, sınırsız kaynak garantisi verme.
- İzolasyon hatasında host execution, --privileged veya ana site origin'inde blog
  scripti çalıştırma. Gerçek veritabanı/yükleme/dağıtım binary'lerini silme.

## Kabul listesi (yeniden gönderilen isteğin tekrarları birleştirildi)

| ID | Durum | Tam kabul ölçütü / kullanıcı beklentisi |
| --- | --- | --- |
| R01 | VERIFIED_LOCAL | Gerçek send/reset/register yollarında daima açık atomik global/IP ve ortak alıcı bütçeleri, bounded concurrency, CAPTCHA config/store fail-closed, replay ve tek kullanımlık mail kodu doğrulandı. Canlı Cloudflare/proxy/Redis deployment ve production yük kanıtı yok; botları tamamen durdurma garantisi değil. |
| R02 | NOT_SUPPORTED | Keyfi Gmail adresinin varlığını mail göndermeden kesin doğrulayan destekli public API bulunmuyor. Yetkili kullanıcı Google ID token doğrulaması alternatif; SMTP/login/recovery enumerasyonu uygulanmayacak. Resmi kaynaklar Dilim 5'te. |
| R03 | VERIFIED_LOCAL | Canlı destekte misafir ve oturumlu kullanıcı için yalnız CAPTCHA gösteriliyor. Ek çerçeve, panel, başlık ve yönlendirme cümlesi kaldırıldı; doğrulama hâlâ zorunlu. |
| R04 | VERIFIED_LOCAL | Arada görünür yanıt yoksa düşünce → araç → düşünce tek açılır blokta. Canlı akışta ve kaydı yeniden açınca araç kartı aynı sırada kalıyor. |
| R05 | BLOCKED | Filigran upload `permission denied`: yerel preflight ve yol sızdırmayan hata düzeltildi; gerçek production mount/UID/ACL kanıtı ve host onarımı bekleniyor. 0777/host-root workaround yok. |
| R06 | VERIFIED_LOCAL | Filigran kaldırma/değiştirmede eski logo ve rendered damgalar yalnız başarılı save sonrası temizlenir; failed save ve yeni manifestte paylaşılan/ilgisiz dosyalar korunur. Çok instance ve terk edilmiş draft GC kapsamı doğrulanmadı. |
| R07 | VERIFIED_LOCAL | Görünür video önizlemeleri ortak oynatıcıda. Önce oranı koruyarak sığdırma, dar alanda ortalı contain/letterbox. Portre, yatay, iki aşırı oran, küçük kutular, tam ekran ve kaynak değişimi yerel Chromium'da doğrulandı (Dilim 2 ve 44). |
| R08 | VERIFIED_LOCAL | Model/koşul prompt limiti ayar UI'sinde kaydedilir; composer UTF-16 sınırında surrogate bölmez, validator reddeder, optimizer giriş/çıkışı aynı kuralla sınırlar. Varsayılan seçim koşulları da uygulanır. Gerçek relay + loopback provider doğrulandı; ücretli production çağrısı yapılmadı. |
| R09 | VERIFIED_LOCAL | Görüntü oran seçenekleri/varsayılanı ve oran koşulları UI/backend'de uygulanır; görüntü kurallarında süre alanları gizlidir. Seçim kalıcı girdilerde saklanır, recreate'e aktarılır; Imagen/MiniMax explicit oranı korur. Diğer provider'ların bütün oran desteği iddia edilmez. |
| R10 | VERIFIED_LOCAL | Tür başına sınırlar, referans varlığı/sayısı koşulları ve tür başına ağırlıklı ortak havuz ayar/composer/backend/optimizer/recreate yollarında uygulanır. Gerçek optimizer relay + loopback provider ve React etkileşimleri doğrulandı; dosya içeriği/tür doğrulaması R11 kapsamındadır. |
| R11 | VERIFIED_LOCAL | Model/tür/format MiB ayarı; upload, kaynak/frame ve URL snapshot aynı byte sınırını uygular. Varsayılan 8 MiB, üst sınır 256 MiB; format override önceliklidir. SSRF/DNS-pin, içerik sniff, owned-upload, gerçek byte okuma ve 429 cooldown yerel testlerle doğrulandı; production/provider erişilebilirliği ve tam codec doğrulaması iddia edilmez. |
| R12 | VERIFIED_LOCAL | Ana dizin/source gerçek listelendi; Go metadata ve TestSandbox sembolleriyle kanıtlanan tek disposable `sandbox-regression.test` (94.071.520 byte) silindi. Worker dağıtımları, uploads, loglar, bağımlılıklar ve belirsiz kullanıcı dosyaları korundu. Envanter: `docs/workspace-cleanup-2026-12-13.md`. |
| R13 | VERIFIED_LOCAL | Kalıcı claim sonrası 202, optimizer/provider öncesi kabul, disconnect/remount ve kayıp 202'yi exact item ID ile recovery yerel doğrulandı. Stale browser sync generation/optimizer gerçeklerini değiştirmez; inline data/blob medya alias'ları reddedilir. Process restart sonrası image işi otomatik replay edilmez; production crash/disk/provider sürekliliği R43 kapsamında açık. |
| R14 | VERIFIED_LOCAL | Gerçek ana sayfa/konsol başlıklarında 320, 390 ve 700 px genişlikte aynı 48 px yükseklik ve solda 32×32 menü düğmesi doğrulandı. Kaydırma, Esc, odak ve masaüstüne geçiş de kontrol edildi. |
| R15 | VERIFIED_LOCAL | Blogda açık onaylı script/iframe/form ve dış HTTPS API test aracı, elle girilen ayrı Bearer anahtarı, credentialless ve opaque origin, Blog API popup kılavuzu. Yerel Chromium + TLS fixture ile CORS reddi ve 429 dahil doğrulandı. |
| R16 | BLOCKED | JS renderer için 429 kontrolü ve Linux worker entegrasyon testi eklendi. Linux Docker servisi yok; CPU/RAM/PID, süre aşımı, egress ve cleanup gerçek host üzerinde bekliyor. |
| R17 | VERIFIED_LOCAL | Ayarlardan SearXNG, DuckDuckGo HTML, Wikipedia (EN) veya kapalı seçilir. :online, Playground, Studio, canlı destek ve Discord AI ortak seçimi kullanır. Sadece SearXNG görsel araması sunar. Yerel ağ fixture'larıyla doğrulandı. |
| R18 | VERIFIED_LOCAL | Studio indirme düğmesi geçmişte ve sahnede komşu düğmelerin çerçevesiz `ghost` stilini ve metin rengini kullanıyor. |
| R19 | VERIFIED_LOCAL | Yeniden oluşturma onayı özgün model, referans, kare ve ayarlarla hemen yeni iş başlatıyor. Eski sonuç yalnız yeni sonuç hazır olduğunda kaldırılıyor; başarısızlıkta korunuyor. |
| R20 | VERIFIED_LOCAL | Düzenleme penceresi talimat ve model alıyor. Önce uyumlu özgün model, yoksa ilk uyumlu model, ad yoksa ID gösteriliyor. Uyumsuzluk açıklanıyor. Onay, kaynak sonucu koruyarak işi başlatıyor. |
| R21 | VERIFIED_LOCAL | Studio geçmişinde kaynak, kareler ve türe ayrılmış referanslar kalıcı. Paylaşılan dosyalar son kayıt silinene kadar korunur. SQLite ve geçici dosyalarda doğrulandı. |
| R22 | VERIFIED_LOCAL | Composer ve ayrıntılar ortak büyük önizlemeyi açar. Video ortak player, ses kontrolleri, görüntü contain; klavye, odak dönüşü ve kapatma React testlerinde doğrulandı. |
| R23 | VERIFIED_LOCAL | Moderasyon, otomatik yönlendirme, medya, asistan ve kullanıcı engellerinde gerçek site kataloğu ve görünen ad/ID. Kanal düzenleme sağlayıcı kataloğunu korur. |
| R24 | VERIFIED_LOCAL | Moderasyon ve filigran muafiyetlerinde kompakt, açıklamalı seçimler; filigran modelleri site kataloğundan. Sekiz dil kontrol edildi. |
| R25 | VERIFIED_LOCAL | Ayrı sohbet/görüntü/video kanalları, model ve video anahtarı; prefix/slash komutlarında görüntü referansı ve video başlangıç karesi. Discord REST taklidi ve gerçek relay → SQLite → yerel Aepi HTTP kontratı ayrı ayrı doğrulandı. Canlı bot, ücretli üretim ve tüm adaptörler denenmedi. |
| R26 | VERIFIED_LOCAL | Görüntü/video kanalındaki yeni mesajlardan sonra yönerge altta yeniden gönderilir ve sabitlenir; ardından eski bot yönergesi silinir. Yeniden bağlanma, izin ve 429 davranışı yerel Discord REST taklidiyle doğrulandı. |
| R27 | VERIFIED_LOCAL | Discord OAuth kapalıysa UI ve backend botu etkinleştirmez. OAuth kapatılınca bot bayrağı aynı işlemde kapanır ve yerel bot durur. |
| R28 | VERIFIED_LOCAL | Discord /link özel yanıtı, beş dakikalık tek kullanımlık kod ve bağlantı, profil kod girişi ve OAuth doğrulaması. Yanlış hesap, oturum, tekrar ve ikinci sahip reddi yerelde doğrulandı. Canlı Discord denenmedi. |
| R29 | IN_PROGRESS | **222 kaynak** (206 GitHub URL'si / 32 depo + 16 API) korunuyor. Dilim 50 WIP: listeler saatlik yenileniyor; public liste toplamında/kaynak başına aday sayısında tavan yok, akışlı özel geçici spool + 500 satırlık kalıcı DB transaction batch kullanılıyor. Geonode advertised pagination metadata zorunlu. Automatic Psiphon process-runtime installer is implemented but not yet fully released; it is not embedded Go. Clientlib embedding was investigated on 2026-12-21 and is blocked: package-global notice writer/datastore conflict with the per-channel lifecycle, the pinned clientlib test binary panics under installed Go 1.27.0 (`tls.ConnectionState doesn't match`), and the GPL-3.0 licensing decision is unresolved — no production dependency on psiphon-tunnel-core was added. Unknown proxy protocols are stored separately (`proxy_protocol`) and displayed blank instead of inferred from the URL scheme. Tor/WARP/WireGuard integration remains absent. Four public API families weren't live-verified from this machine. |
| R30 | IN_PROGRESS | Source acquisition is capped by concurrency (≤4 simultaneous source downloads), per-source duration and page/malformed-record guards, not by the number of endpoints per source or sweep. HTTP 429 halts pending requests; Retry-After is preserved. Health checks use serialized 64-row due-queue keyset batches and a 55-second cycle budget (no hourly-per-record guarantee under load). DB spool import is transactional in batches; cross-process uniqueness/scaling remains unproven. |
| R31 | IN_PROGRESS | Yönetilen havuz atamaları yalnız Anon kanallarda; legacy non-Anon key binding'i fail-closed. Normal elle ayarlanan kanal proxy'si korunur. Güncel ipify çıkış kontrolü gerçek kanal yanıtı değildir: kanal/model-hedefi ön doğrulama ve tüm transportlarda kabul kapısı hâlâ eksik. 429 beklemesi korunur; sıfır hata/dağıtık cooldown garantisi yok. |
| R32 | IN_PROGRESS | Public bölüm gerçek egress/protokol/host/port/gecikme ve yalnız mevcutsa pasif uygulama hızını gösterir; kapsam açıkça `egress_only`. Psiphon gözlenen farklı IP'leri, VPNGate slotları gösterir; hedef 24 gerçek farklı IP'yi kanıtlamaz. Tor/WARP/WireGuard için canlı bölüm/ölçüm henüz uygulanmadı; eksik satır veya hız üretilmez. |
| R33 | VERIFIED_LOCAL | Altı relay fallback alanında aramalı site modeli seçimi; görünen ad/ID, sıralama ve katalogdan kaldırılmış ID'ler korunuyor. |
| R34 | VERIFIED_LOCAL | Custom nav sidebar ve ayar önizlemesi aynı lazy icon wrapper'ını kullanır; paket yüklenene/isim geçersiz olana kadar Link2 fallback'i ilk boyamada görünür. |
| R35 | VERIFIED_LOCAL | Destek/admin ve reklam seçicileri, dokunarak closed PUT ve ayrı SQLite okuması, portal/z-index/odak ve kart tıklaması Dilim 27. Fiziksel telefon denenmedi. |
| R36 | VERIFIED_LOCAL | Yalnız misafir IP/gün, hesap/gün ve ortak IP beklemesi; genel throttle ve aktif kayıt sınırı yok. Tek süreçte doğrulandı. |
| R37 | VERIFIED_LOCAL | Relay üzerinden ilk SSE parçası karardan önce okundu; ret sağlayıcı isteğini iptal etti, bekleyen parça ve son işaret çıkmadı. Nonstream kapısı ayrıca sınandı. |
| R38 | VERIFIED_LOCAL | Hesap grubu ve site modeli veya regex için birden fazla sabit UTC penceresi; paylaşılan istek sayısı, en geç açılan engelin Retry-After süresi. Dilim 30. |
| R39 | VERIFIED_LOCAL | Giriş/çıkış/toplam VEYA eşiği, rezervasyon, iade, model detayı, metin çıktı sınırı, eksik kullanım, fallback ve asenkron mutabakat yerel doğrulandı. Linux'ta iki süreç ve üç DB sınandı. Dilim 30, 33–35. |
| R40 | VERIFIED_LOCAL | Site modeli veya RE2 eşleşmesi için Discord üyeliği: API, Playground ve Studio reddi, üyelik doğrulaması ve modal yerelde doğrulandı. Bir sunucu ve tek üyelik koşulu desteklenir. Dilim 31. |
| R41 | VERIFIED_LOCAL | Playground'da kullanıcı balonu dönüşümlü düzende sağda, sol düzende solda. Paragraf ve Markdown listesi iki düzende de sola hizalı. Dilim 32. |
| R42 | VERIFIED_LOCAL | Sağdaki iki seçicide dokuz bit/byte birimi; dönüşüm, taşma, SQLite kaydı ve çalıştırma başına iki yönün ortak bağlantı bütçesi doğrulandı. HTTP/CONNECT bağlam aktarımı kodda izlendi, gerçek internet hızı ölçülmedi. Dilim 36. |
| R43 | BLOCKED | Kalıcı video saklama işi, indirme/kota/disk/DB hataları, restart ve yayınlama sınırı yerelde doğrulandı (Dilim 37). Geç hatanın production nedeni için olay ve canlı sağlayıcı kanıtı eksik. |
| R44 | VERIFIED_LOCAL | Geçerli tool gövdesiyle üç ayrı 400 yeniden üretildi. HTTP sınıflandırması, çevrilebilir hata ve Linux worker sonucu Dilim 38. Bildirilen production isteğinin hangi dala düştüğü bilinmiyor. |
| R45 | BLOCKED | Linux userns içinde yetkisiz UID/GID 0 ve broker üzerinden HTTPS çalıştı. Host/sibling/site Docker üretim ayrımı, toplam kaynak ve dış ağ politikası kanıtı eksik. MicroVM tasarımı ve yerel testler Dilim 39. |
| R46 | VERIFIED_LOCAL | Model suffix açıklaması etkin dil → İngilizce → orijinal → başka dolu dil. Yeni etiket taslağı dil başına saklanır. Dahili ve özel etiketler, ret/tekrar kayıt, DB ve status doğrulandı (Dilim 40). |
| R47 | VERIFIED_LOCAL | SSS, API bilgisi, duyuru ve bildirim editörleri; panel, ayrıntı ve zaman çizelgesinde alan başına dil seçimi. Dil değişimi okundu bilgisini bozmaz. Sekiz dil, ret/tekrar kayıt ve üç DB için Dilim 41. |
| R48 | BLOCKED | Status kilidi, havuz ve kur beklemeleri ile Linux olay kaydı yerelde doğrulandı (Dilim 42–43). Restart ile düzelen olayın kök nedeni için olay sırasındaki iki stack örneği, DB ve kaynak ölçümleri eksik. Periyodik loglar neden kanıtı değil. |
| R49 | VERIFIED_LOCAL | R01–R49 tek tabloda. Eski 30 madde güncel kimlik ve doğrulama dilimleriyle eşleştirildi. Test, commit ve uzak ref denetimi Dilim 45'te; açık kanıt ihtiyaçları devam kaydında. |

## Başlangıç bulguları — 2026-12-13

- Çalışma ağacı temiz; başlangıç HEAD `ee74f9d` (önceki push).
- R03: widget'ta border/panel ve yasaklanan yardım cümlesi hâlâ var.
- R04: grouping yalnız `kind !== text` ile çalışıyor; salt whitespace veya sonradan
  görünmez yapılan think-tag metni de grup sınırı sayılabiliyor. UI render testine ihtiyaç var.
- R05: upload handler raw os.WriteFile hatasını dönüyor. Docker USER 10001, fakat
  eski volume içeriği/dizinleri için startup ownership/permission preflight yok.
- R19/R20: mevcut dialog açıkça 'Load into composer' diyor, orijinali koruyor;
  yeniden gönderilen istekteki immediate recreate/edit davranışı uygulanmamış.
- R15: mevcut blog CSP connect/form/frame tamamen kapalı; dış ağ API tester isteği
  karşılanmamış. Eski rapordaki DONE bu kapsam için geçersiz.
- Diğer maddeler yeniden denetlenmeden tamamlanmış sayılmadı.

## Doğrulama kaydı

### Dilim 1 — R03, R04, R18

- Önce 3 test dosyası çalıştırıldı: yeni 4 regresyon FAIL (oturumlu ve misafir
  CAPTCHA, whitespace düşünce aralığı, stage download stili). Sonra düzeltildi.
- CAPTCHA paneli ve yardım cümlesi kaldırıldı; token gerekliliği değişmedi.
- Görünür olmayan metin grup sınırı değil; araç çalışırken düşünme açık kalır;
  yeni düşünce eklenmesi aynı disclosure'ı remount etmez. Gerçek message UI testi
  araç konumunu, tek tetikleyiciyi, kapat/aç ve running → done geçişini doğrular.
- Download her iki biçimde ghost ve muted-foreground kullanır.
- `bun run test ...live-support-widget.test.tsx ...render-items.test.ts
  ...reasoning-flow.test.tsx ...download-action.test.tsx --maxWorkers=1`:
  4 dosya / 29 test PASS (2026-12-13).
- `bun run typecheck`: PASS. `bun run build`: PASS (64.1 MB tüm lazy chunk'lar;
  var olan büyük index/vendor paketleri performans garantisi değildir).
- Değişen dosyalara doğrudan `bunx --no-install oxlint -c .oxlintrc.json ...`:
  sıfır error; live-support-widget'ta önceden var olan 5 `any` warning.
- `bun run lint ...` script'i içinde `.` bulunduğundan tüm projeyi de taradı:
  değişmeyen dosyalarda çok sayıda mevcut error nedeniyle genel lint FAIL.
  Bu genel başarısızlık gizlenmedi ve ilgisiz dosyalara otomatik fix uygulanmadı.

### Dilim 2 — R07 ortak oynatıcı (kısmi)

- Dilim 1 `9b7ecd8` ile commit/push edildi; uzak `main` ref'i
  `9b7ecd88c2e7861094ac867a5e20d8b370bac2d3` olarak doğrulandı.
- Önce yeni oran/gerçek player testi FAIL; oran hesaplama, ResizeObserver,
  ölçüm güncelleme, explicit contain ve fullscreen ölçü serbest bırakma eklendi.
- Gerçek Chromium fixture'ında 720×1280 medya: 476.8×266.8 alanda skin
  150.075×266.8; 136.8×96.8 alanda 54.45×96.8; serbest yükseklikte
  275.625×490. Her üçünde video `object-fit: contain`, kırpma yok.
- Küçük alanda kütüphanenin intrinsic boyutu kökü büyütmesin diye skin absolute;
  boyut değişiminde ilk ölçüm de yenileniyor. Fixture dosyaları yalnız temp altında.
- `bun run test ...video-layout.test.ts ...video-player-layout.test.tsx
  ...live-support-widget.test.tsx ...render-items.test.ts ...reasoning-flow.test.tsx
  ...download-action.test.tsx --maxWorkers=1`: 6 dosya / 38 test PASS.
- `bun run typecheck`, `bun run build`, değişen dosyalarda oxfmt check PASS;
  oxlint sıfır error, önceden var olan 2 prefer-const warning.
- Fullscreen giriş/çıkış ve source reset gerçek component ile jsdom'da PASS.
  Browser penceresi görünür olmadığından screenshot/gerçek fullscreen testi
  yapılamadı. Diğer ham video/reference preview çağıranları da henüz denetlenmedi;
  R07 bu nedenle tamamlandı sayılmadı.

### Dilim 3 — R19/R20 onaydan doğrudan üretim

- R07 ortak player değişikliği `3868959` ile commit/push edildi; uzak ref
  `3868959be06a5a8a75980e43d1312567c7e85077` önceki dilimde doğrulandı.
  R07 tüm ham video bağlamları için hâlâ kısmi; eski özetin “tamamlandı” ifadesi
  bu kabul listesi için geçerli değil.
- Önce immediate recreate/edit testleri eski “Load into composer” akışında FAIL;
  hesaplar arası replacement / pending replacement ve başarı sonrası silme
  backend testleri de FAIL. Remount merge testi eski kartı koruduğu için FAIL.
- Stage ve history onayları artık composer'a taşımadan aynı generation hook'una
  gider. Recreate orijinal `inputs` snapshot'ını (optimizer'ın sonradan eklediği
  referansları değil), sıfır seed dahil ayarları ve modelini korur.
- Edit textarea boşken başlamaz; modelin karakter sınırını uygular. İlk tercih
  orijinal gönderilen uyumlu model, sonra ilk uyumlu modeldir; boş display name
  model ID'ye düşer. Uyumlu model yoksa açıklama ve disabled onay vardır.
- Yeni iş `ready` olmadan eski sonuç kaldırılmaz. Backend transaction, yeni
  sonucu ve eski satırın server-only tombstone'unu birlikte kaydeder; gecikmiş
  browser sync eski kartı diriltemez. Başarısız iş ve video task submission eski
  sonucu korur. Paylaşılan girdiler tutulur, yalnız kullanılmayan eski sonuç
  dosyası temizlenir; başka hesabın veya pending kartın yerine iş başlatılamaz.
- Kalıcı video görevi history yeniden açıldığında reconcile edilip başarılıysa
  replacement tamamlanır. Bu test asset URL'sindeki eksik kullanıcı dizinini de
  ortaya çıkardı; URL artık `/uploads/videos/<user>/<basename>` biçimindedir.
- Altı yeni UI metni en/tr/zh/zh-TW/fr/ru/ja/vi dosyalarına eklendi.
- Güncel doğrulama (Windows, Go 1.27.0; 2026-12-13):
  - `bun run test src/features/studio --maxWorkers=1`: 16 dosya / 79 test PASS.
  - `go test ./controller -run 'TestStudio|TestGetStudioItems' -count=1`: PASS.
  - `bun run typecheck`, `bun run build`: PASS (64.14 MB tüm lazy chunk'lar).
  - `go build ./...`: PASS; `relaykit/` içinde `GOWORK=off go build ./...`: PASS.
  - Değişen 10 TS/TSX dosyasında oxlint: sıfır error, 7 mevcut warning.
  - Provider endpoint'ine ücretli gerçek üretim yapılmadı; SQLite/controller ve
    gerçek React UI + mock ağ sınırı doğrulandı. MySQL/PostgreSQL runtime testi
    bu dilimde yapılmadı; sorgular paylaşılan GORM/lockForUpdate yolunu kullanır.

### Dilim 4 — R05/R06 inceleme

- Dilim 3 `b5abb00` ile commit/push edildi; uzak `main`
  `b5abb00a169dc3a3ae6612ed0b01651e0f342d43` olarak doğrulandı.
- Docker image/compose UID:GID 10001:10001 ile `/data` içinde çalışır.
  Image içindeki chown bind mount'ın eski sahipliğini düzeltmez. Handler gerçek
  mkdir/write hatasını ham yollarla UI'ye döndürür; startup yazma testi yoktur.
  Production volume stat/mount bilgisi olmadığı için olayın kesin sahibi/ACL'i
  kanıtlanmış sayılmaz.
- Render endpoint ayarlar kaydedilmeden sabit stamp dosyalarını siler/değiştirir;
  logo geçerli ama text geçersiz olduğunda kısmi değişiklik olur. Save sonrası
  cleanup yeni yazılmış sabit stamp'i de silebilir. Çözüm yönü: immutable staged
  stamp URL'leri, config içinde referans, yalnız başarılı config commit sonrası
  eski ve artık kullanılmayan dosyaların temizliği.
- Yeni controller testleri eski kodda aktif stamp'in değişmesi/silinmesi,
  immutable manifest'in bulunmaması ve dosya yolunun UI'ye sızması ile FAIL oldu.
  Dört frontend save testi de eski render hatasını yutan akışta FAIL oldu.
- Bütün render katmanları önce doğrulanır; yeni rastgele ve immutable draft'lar
  oluşturulur. Config dönen basename manifest'ini commit eder. Tek process'te
  config save + cleanup mutex ile sıralıdır; DB başarısızlığında eski asset'ler
  korunur. Single-option DB hatalarının yutulması da giderildi.
- Başlangıçta ve upload/render öncesinde gerçek create/write/rename/remove
  preflight vardır. Ayrıcalık yükseltme, alternatif dizin veya chmod fallback'i
  yoktur. Hata UI'de path içermez; storage mesajı sekiz locale'e eklendi.
- Son kontrolde legacy logo fallback'inde `/uploads/videos/../../private.png`
  traversal testi FAIL oldu; fallback yalnız watermark logo basename resolver'ına
  geçirildi, aynı test PASS. Keyfi dosyalar ve unrelated test fixture korunur.
- `docs/watermark-storage.md` read-only teşhis ve hedefli UID/GID onarımı içerir.
  Dockerfile watermark dizinini image içinde oluşturur; mevcut bind mount'ın
  sahipliğini düzelttiği iddia edilmez. Linux Docker daemon bu makinede yoktur.
- Güncel doğrulama (2026-12-13, Windows / Go 1.27.0 / SQLite):
  - `go test ./controller -run 'TestWatermark|TestUpdateOption|TestStudio|TestGetStudioItems' -count=1`: PASS.
  - `go test ./service -run 'TestWatermark|TestCleanupUnusedVideoWatermark|TestComputeOverlay|TestShouldApplyVideoWatermark' -count=1`: PASS.
  - `go test ./model ./setting/operation_setting -run 'Test.*(Option|Watermark)' -count=1`: model PASS; setting paketinde eşleşen test yok (coverage iddiası değil).
  - `bun run test src/features/system-settings/operations/__tests__/watermark-save.test.tsx --maxWorkers=1`: 4 test PASS.
  - `bun run typecheck`, `bun run build` (64.15 MB tüm lazy chunk'lar), `go build ./...`: PASS.
  - Değişen iki TSX dosyasında oxfmt check PASS; oxlint sıfır error, 3 mevcut event-handler warning.
- R05 production incident kesin nedeni/onarıldı iddiası BLOCKED. R06 yalnız tek
  process gerçek filesystem + SQLite commit ve gerçek React/mock ağ sınırında
  VERIFIED_LOCAL. MySQL/PostgreSQL, eşzamanlı çok instance save, FFmpeg/Linux
  runtime ve terk edilmiş hiç commit edilmemiş draft GC doğrulanmadı.

### Dilim 5 — R01/R02 inceleme

- Dilim 4 `ddce4d2` ile commit/push edildi; local HEAD ve uzak `main`
  `ddce4d20d837cffbe657e9865cdc8919c64f6fe1` eşitliği doğrulandı.
- Gerçek `/api/verification` ve `/api/user/register` CAPTCHA middleware kullanır;
  ancak legacy açık toggle + eksik site key CAPTCHA'yı off'a düşürebiliyor.
- Mail limiti yalnız IP bazlı; Redis hatasında per-process hafızaya düşüyor.
  Global/alıcı bütçesi veya eşzamanlı SMTP sınırı yok. Registration günlük IP
  kontrolü asenkron IP loglarını sayar ve DB hatasını 0 sayar; atomik limit değil.
  SMTP dial/read için açık deadline yok; verification code tüketilmiyor.
- R02 resmi kaynak araştırması (2026-12-13):
  - https://developers.google.com/gmail/api/reference/rest/v1/users/getProfile
    yalnız mevcut kullanıcının Gmail profili + OAuth scope ister; keyfi kutu
    sorgulama API'si değildir.
  - https://developers.google.com/identity/gsi/web/guides/verify-google-id-token
    imza/aud/iss/exp doğrulanan, kullanıcının giriş yaptığı Google ID token'ı ile
    Gmail sahipliğini kanıtlamak mümkündür. Bu keyfi adresin sessiz varlık sorgusu
    değildir; yeni OAuth entegrasyonu bu araştırma diliminde eklenmedi.
  - DNS/MX yalnız domain mail routing bilgisidir, kutu/sahiplik kanıtı değildir.
    SMTP RCPT/login/password-reset enumerasyonu ve üçüncü taraf “kesin var”
    iddiaları güvenilir ürün kontratı olarak kullanılmadı.
- Cloudflare resmi Siteverify dokümanı 300 saniye/2048 karakter ve replay
  kontrolünün eventual consistency sınırını açıklar; yerel/Redis tek-kullanım
  bariyeri gereklidir:
  https://developers.cloudflare.com/turnstile/get-started/server-side-validation/
- Önce yeni regresyonlarda eksik CAPTCHA config'inin handler'a ulaşması,
  aşırı Siteverify yanıtının kabul edilmesi, tekrar kullanılan mail kodu ve sınırsız
  SMTP greeting/TLS beklemesi FAIL ile yeniden üretildi. IPv6 /64 adres değişimi
  yeni IP bütçesi alabiliyordu; ayrı regresyon FAIL oldu ve normalize edildi.
- Global mail/register, günlük IP, mail/reset ortak alıcı cooldown/günlük bütçe
  eklendi. Redis Lua atomik; Redis açıkken hata hafızaya düşmez ve 503 döner.
  Redis kapalıysa 20.000 kayıt sınırında fail-closed per-process map kullanılır.
  Sekiz yerel slot ve sekiz Redis inflight lease bekleme kuyruğu oluşturmadan sınırlar.
  Günlük IP sınırı artık asenkron registration log'una bağımlı değildir.
- CAPTCHA legacy toggle + eksik site key artık off değildir; eksik provider config
  network öncesi reddedilir. Siteverify JSON okuması 16 KiB ile sınırlıdır.
  SMTP dial/greeting/TLS/auth ve mesaj başına 30 saniye, QUIT iki saniye deadline'ı
  ile abandon edilen soketler kapanır. Mail otomatik retry eklenmedi.
- Mail kodları SHA-256 digest, on dakika TTL, beş yanlış tahmin ve atomik tek
  kullanımla saklanır. Store hatasında send handler 503 döner; tüketim sonrası DB
  hatası kodu yeniden kullanılabilir yapmaz. Detaylar `docs/public-auth-abuse-controls.md`.
- Frontend PUBLIC_AUTH_UNAVAILABLE/LIMIT mesajları mevcut sekiz locale üzerinden
  çevrilir; 429 kalan Retry-After süresini gösterir. Auth dışı maintenance 503
  yönlendirme/toast davranışı korunur.
- Güncel doğrulama (2026-12-13; Windows / Go 1.27.0 / SQLite + miniredis):
  - `go test ./common ./middleware ./router -count=1`: PASS.
  - `go test ./controller -run 'TestRegistrationConsumes|TestUnauthenticatedEmailBind|TestAuth|TestWatermark|TestUpdateOption|TestStudio|TestGetStudioItems' -count=1 -timeout=90s`: PASS.
  - `bun run test src/lib/__tests__/public-auth-errors.test.ts src/lib/__tests__/public-auth-http.test.ts src/lib/server-error-message.test.ts --maxWorkers=1`: 3 dosya / 7 test PASS.
  - `bun run typecheck`, değişen dört TS dosyasında oxlint: PASS / sıfır error.
  - `bun run build`: PASS (64.15 MB bütün lazy chunk'lar).
  - `go build ./...`: önce eşzamanlı web build'in dist temizliği sırasında embed
    index bulunamadığından FAIL; web build bittikten sonra aynı komut PASS.
  - Tam `go test ./controller -count=1 -timeout=90s`: mevcut
    `TestManual300DetailedScenarios` websocket beklemesinde timeout; tüm controller
    paketinin geçtiği iddia edilmez. Bu dilimde o bağımsız fixture değiştirilmedi.
- R01 yalnız yerel route/controller + sentetik loopback SMTP sınırında doğrulandı.
  Cloudflare gerçek credentials/hostname, proxy güven zinciri, Redis eviction/failover,
  çok instance production yükü ayrıca ölçülmelidir. Lease 120 saniyedir; sonsuz DB
  beklemesini onarmaz. Hafıza store çok instance ortak kotası değildir.

### Dilim 6 — R08/R09 prompt ve görüntü oranları

- R01/R02 dilimi `f7351c0` ile commit/push edildi; önceki dilimde uzak ref doğrulandı.
- Önce yeni testler görüntü kuralında süre alanları, eksik oran seçici/iletim,
  explicit oran yerine size kullanan Imagen/MiniMax ve sekiz locale'de eksik prompt
  metinleri nedeniyle FAIL oldu. Oran alias çakışması/non-string girdi de reddedilir.
- Gerçek optimizer → relay → loopback HTTP testi boş upstream base URL ile FAIL
  oldu: internal relay normal route'un `Distribute` middleware'ini hiç çalıştırmıyordu.
  Şimdi user/group/token bağlamı ve cleanup ile gerçek middleware zincirinden geçer;
  parent'ın medya kanalını miras almaz. Hem image hem video prompt rewrite PASS.
- Omitted seçimde default quality/ratio/duration koşullarını atlama iki resolver'ın
  doğrudan regresyonunda FAIL oldu; backend/frontend aynı default semantiğine geçirildi.
- Güncel doğrulama (2026-12-13; Windows / Go 1.27.0 / SQLite / loopback provider):
  - `go test ./controller ./service ./relay/channel/gemini ./relay/channel/minimax -run 'TestStudio|TestGetStudioItems|TestResolve|TestImagen|TestMiniMax|TestConvertImageRequest' -count=1 -timeout=90s`: PASS.
  - `bun run test src/features/studio src/features/system-settings/operations/__tests__/media-model-rules.test.tsx src/features/system-settings/operations/__tests__/media-model-rules-i18n.test.ts --maxWorkers=1`: 19 dosya / 91 test PASS.
  - `bun run typecheck`, dokuz TS/TSX dosyasında oxfmt check: PASS.
  - Aynı dosyalarda oxlint: sıfır error, Studio index'te altı mevcut warning.
  - `bun run build`: PASS (64.15 MB bütün lazy chunk'lar).
  - `go build ./...`; `relaykit/` içinde `GOWORK=off go build ./...`: PASS.
- R10/R11 bu commit'in tamamlanma iddiası değildir: koşullu kota motoru/kombine
  havuz mevcut olsa da tür koşulları, URL içerik sınırı ve format bazlı MiB henüz açık.

### Dilim 7 — R10 koşullu ve ağırlıklı referans bütçesi

- R08/R09 `5be43ff4e577b7495614a51493c91b9659bc725a` ile commit/push edildi;
  uzak ref önceki dilimde doğrulandı.
- Tür başına maliyet (1–50), görüntü/ses/video minimum referans koşulları,
  koşullu maliyet ve ortak bütçe ayar UI'sine ve sekiz locale'e eklendi.
  Backend ve browser resolver aynı koşulları/varsayılanları kullanır; kapasite
  ve recreate/edit uygunluğu ağırlıklı bütçeyi hesaba katar.
- Yeni gerçek video handler regresyonu kesirli counter ile relay'e ilerleyip
  hazırlanmamış cache'e ulaşarak FAIL oldu. Negatif/kesirli/nonfinite/taşan/string
  counter ve tutarsız toplam artık reddedilir. Bütçe hesabı taşmaz.
- Ayar/i18n testleri eksik alanlarda FAIL oldu. Upload composer testi ağırlık ve
  ses eklenince video cap'inin daralmasını doğrular. Optimizer'ın eski beş görüntü
  kırpması kaldırıldı; yalnız model limiti geçerli. Kullanıcı girdisi sessizce
  kesilmez; arama referansları kalan ağırlıklı bütçeye ve yeni koşullara göre eklenir.
  Son metadata counter'ları güncellenir ve generation handler kuralları tekrar uygular.
- Güncel doğrulama (2026-12-13; Windows / Go 1.27.0 / SQLite / loopback provider):
  - `go test ./controller ./service -run 'TestStudio|TestGetStudioItems|TestResolve' -count=1 -timeout=90s`: PASS.
  - `go build ./...`: PASS.
  - `bun run test src/features/studio src/features/system-settings/operations/__tests__/media-model-rules.test.tsx src/features/system-settings/operations/__tests__/media-model-rules-i18n.test.ts --maxWorkers=1`: 20 dosya / 94 test PASS.
  - `bun run typecheck`, değişen TS/TSX dosyalarında oxfmt check: PASS.
  - Aynı dosyalarda oxlint: sıfır error, Studio index'te altı mevcut warning.
  - `bun run build`: önceki bağlamda aynı değişikliklerle PASS (24.9 saniye).
- R11 tamamlanmadı: format/model/tür bazlı MiB ve URL içerik kontrolü bu dilimde
  eklenmedi. Önceki otomatik bağlam özetinin R10/R11 birlikte tamamlandı ifadesi
  yanlıştır; gerçek kabul listesinde yalnız R10 yerel doğrulanmıştır.

### Dilim 8 — R11 model/tür/format dosya sınırları

- R10 `6a3fea511b6a53a189d392f9bf0a8368a3a0c82e` ile commit/push edildi;
  uzak ref önceki bağlamda doğrulandı.
- İlk yeni testlerde mutlak provider URL'si, legacy frame/source sınırı ve sekiz
  locale çevirileri eksik olduğu için FAIL görüldü. Geçersiz ayar DB'ye ulaşarak
  nil fixture panic üretti; model option katmanında save öncesi doğrulama eklendi.
- Ayar UI'si görüntü/ses/video ve format override MiB değerlerini kaydeder.
  Composer kaynak, referans ve frame yüklemesini seçili modele göre sınırlar;
  recreate legacy blob/data dönüşümünde de aynı upload target'ını taşır.
- Backend upload streaming/immutable dosya kullanır; multipart geçici dosyaları
  temizler. Generation öncesi ve optimizer'ın eklediği referanslar sonrasında
  owned-upload boyutu/türü tekrar denetlenir. Uzak URL HEAD kontrolüyle bırakılmaz,
  public-only DNS-pinned GET üzerinden yerel snapshot'a alınır; eksik veya sahte
  Content-Length dahil gerçek okunan byte sınırı uygulanır. Başarısız snapshot'ın
  kısmi dosyası silinir. Yeni snapshot'ların history lifecycle takibi R21'de kalır.
- URL fetch 8 eşzamanlı slot, 30 saniye HTTP / 60 saniye normalizasyon deadline'ı
  ve en fazla 1024 host cooldown kaydı kullanır. Otomatik retry, proxy/kimlik
  değiştirme, Cookie/Authorization veya insecure TLS override yoktur.
  429 Retry-After uzun süreleri kısaltılmaz; uint64 dışı süre regresyonu önce
  86400'e kısaldığı için FAIL oldu, taşma güvenli fail-closed sınıra geçirildi.
- Yeni UI frame testi başlangıçta model menüsü açılmadığı için FAIL oldu; gerçek
  kullanıcı menü/advanced tıklaması ile düzeltildi (üretim UI'si değiştirilmedi).
- Güncel doğrulama (2026-12-13; Windows / Go 1.27.0 / SQLite / loopback HTTP):
  - `go test ./controller ./service ./model -run 'TestStudio|TestUploadStudioReference|TestGetStudioItems|TestResolve|TestWebpageRender' -count=1 -timeout=90s`: controller/service PASS; model eşleşen test yok.
  - `bun run test src/features/studio src/features/system-settings/operations/__tests__/media-model-rules.test.tsx src/features/system-settings/operations/__tests__/media-model-rules-i18n.test.ts --maxWorkers=1 --testTimeout=20000`: 22 dosya / 99 test PASS.
  - `bun run typecheck`: PASS; değişen 10 TS/TSX dosyasında oxlint sıfır error,
    Studio index'te önceki altı warning. oxfmt check: PASS.
  - `bun run build`: PASS (64.17 MB tüm lazy chunk'lar); `go build ./...`: PASS;
    `relaykit/` içinde `GOWORK=off go build ./...`: PASS.
- Bu dilim tam medya decoder/antivirüs veya production egress/CDN kanıtı değildir.
  İçerik kontrolü container/header sniff düzeyindedir. Çok instance cooldown ortak
  store değildir; Linux/production ve gerçek ücretli provider çağrısı yapılmadı.

### Dilim 9 — R12 çalışma alanı envanteri

- R11 `32e689815c2d656c620c8f457c81b10f7f7fcc1e` ile commit/push edildi;
  local HEAD ve uzak `main` eşitliği doğrulandı.
- Ana dizin, source üst seviyesi, work/logs/bin/uploads/worker-binaries listelendi.
  Recursive aday taraması bağımlılık/vendor/Git ağaçlarını ve reparse point'leri
  atladı. Source'ta bulunan iki exe izlenen worker dağıtımıydı; silinmedi.
- Ana dizindeki `sandbox-regression.test` salt-okunur Go build metadata/symbol
  araçlarıyla Linux service test çıktısı olarak kanıtlandı; SHA-256 ve byte sayısı
  kaydedildi, yalnız o dosya silindi. `Test-Path` ve yeni ana dizin listesi yokluğunu
  doğruladı. DB/uploads/log/dependency/vendor/deployment binary silinmedi.
- Tam karar/istisna/kanıt kaydı: `docs/workspace-cleanup-2026-12-13.md`.

### Dilim 10 — R13 kalıcı kabul ve gezinme/recovery

- R12 `a02cb013a68e167df7df5a42d815e36154055400` ile commit/push edildi;
  uzak main eşitliği önceki dilimde doğrulandı.
- Var olan async kabul/worker testlerine eklenen regresyonlar eski davranışta
  FAIL: claim öncesi browser payload'ı gerçek prompt/model/mode'u ezdi; geç sync
  optimizer referanslarını sildi; data/blob medya alias'ları 202 aldı; kayıp 202
  network/gateway hatası recovery yerine hata oldu; gecikmiş boş history yeni
  tamamlanan kartı sildi; unmount poller'ı açık bıraktı.
- Claim tam gerçek request snapshot'ını kullanır. Claimed satırların hiçbir
  generation alanı browser PUT ile değiştirilmez; legacy unmanaged history merge
  kontratı korunur. Bütün bilinen medya alias'ları data/blob için kontrol edilir;
  prompt içinde `data:` kelimesi yasaklanmaz. DB write başarısızsa 202/iş yoktur.
- Kayıp network/502/504 yanıtları yalnız exact item ID'yi poll eder. Studio video
  submission tek POST'tur; otomatik tekrar faturalı iş başlatmaz. 400/429/503 gibi
  açık retler recovery diye yutulmaz. User/IP/provider değiştirerek limit aşma yok.
- History response fetch başlangıcından sonra değişen/yeni local kartı ezmez.
  Navigation snapshot'ı flush eder ve yalnız tab poller'ını kapatır; pending işi
  Cancelled yapmaz. Yeniden mount server history'den, yeni POST olmadan iyileşir.
- Yeni gerçek `middleware.Distribute → PlaygroundImages → Relay → ImageHelper →
  loopback OpenAI HTTP` testi provider beklerken önce 202 + DB running görür;
  dashboard disconnect ve duplicate POST sonrası tek provider çağrısı ile durable
  ready sonucunu doğrular. Test modeli sıfır fiyatlıdır; gerçek ücretli billing
  veya production sağlayıcı kanıtı değildir.
- Güncel doğrulama (2026-12-13; Windows / Go 1.27.0 / SQLite):
  - `go test ./controller ./service ./model -run 'TestStudio|TestUpsertStudio|TestListStudio|TestMergeStudio|TestUploadStudioReference|TestGetStudioItems|TestResolve|TestWebpageRender' -count=1 -timeout=90s`: PASS.
  - `bun run test src/features/studio src/features/playground/lib/tools/__tests__/video-task-utils.test.ts --maxWorkers=1 --testTimeout=20000`: 21 dosya / 104 test PASS.
  - `bun run test src/features/playground/lib/__tests__/video-submission.test.ts --maxWorkers=1 --testTimeout=20000`: 4 test PASS.
  - `bun run typecheck`, beş TS/TSX dosyasında oxfmt check: PASS; oxlint sıfır
    error, Playground API'de altı mevcut warning. Formatter aynı dosyadaki eski
    satırları da normalize etti; işlevsel değişiklik Studio retry sayısıdır.
  - `bun run build`: PASS (64.168 MB tüm lazy chunk'lar);
    `go build ./...` ve `relaykit/` içinde `GOWORK=off go build ./...`: PASS.
- Process restart'ta bellekte çalışan image işi resume edilmez; süre sonunda
  interrupted hata saklanır, belirsiz provider submission otomatik replay edilmez.
  Bu dilim Linux/production job recovery, CDN dayanıklılığı, disk/DB crash atomicity
  veya storage-full IndexedDB senaryosunun R43 kabulünü kapatmaz.

### Dilim 11 — R14 mobil başlıklar

- R13 `e0c3a855edd1d0c776e7fcebf9d8f1a07c8b9efa` uzak main ile eşit.
- Mobil navigasyon ve konsol 768 px altındaki tüm genişliklerde aynı sol boşluğu
  ve menü konumunu kullanır. Önce Chromium ve yeni Vitest regresyonu açık menüyle
  masaüstüne geçişte kaydırma kilidinin kalkmadığını gösterdi. Breakpoint değişince
  menü artık kapanıyor ve önceki overflow geri yükleniyor.
- `python %TEMP%\opencode\mobile-header-r14-check.py` (geçici Playwright fixture,
  Chromium): 320/390/700 px × 640 px, her iki başlık 48 px, düğmeler (8,8) 32×32,
  yatay taşma yok. Kaydırma, Esc, odağın iadesi, 700→1000 px kilit kontrolü PASS.
- `bun run test src/components/layout --maxWorkers=1`: 2 dosya/4 test PASS;
  `bun run typecheck`, değişen beş dosyada oxlint ve oxfmt check, `bun run build`
  (64.169 MB tüm chunk'lar) ve `git diff --check` PASS.

### Dilim 12 — R15 çevrimiçi blog örnekleri ve ayrı API testi

- R14 `70e50a9779cf87f05039fd1b8799b47077da8031` GitHub main ile eşit.
- Önce dört React testi ve sekiz dil testi FAIL. `BlogPost → BlogMarkdown` ve
  `ScopedApiDialog → BlogInteractiveGuide` yolları kontrol edildi. `interactive-html`
  çevrimdışı kalır; aynı belirteçten sonra tek harici HTTPS origin verilirse hedef
  gösterilir ve okur onayından sonra inline JS, fetch, iframe ve form etkinleşir.
  Yazar kodu kendi alanına yazılanları okuyabilir; gizli bilgi girilmemesi belirtilir.
- Ayrı `api-tester https://api.example.org/v1/echo` bloğunda yazar kodu çalışmaz.
  Boş veri GET, JSON POST; isteğe bağlı Bearer alanı başlangıçta boş ve gönderince
  temizlenir. Site API istemcisi, anahtar aktarımı, storage veya mesaj köprüsü yok.
  Redirect reddedilir; 15 s, 256 KiB ve 429 sonrası aynı frame'de gönderim kilidi
  uygulanır. Otomatik tekrar yok. Tarayıcı sekmeleri arasında ortak kota değildir.
- `bun run test src/features/blog --maxWorkers=1 --testTimeout=20000`: 4 dosya,
  37 test PASS. `bun run typecheck`, yedi dosyada oxfmt check, `git diff --check`
  PASS; oxlint sıfır hata ve üç mevcut warning. `bun run build` PASS (64.181 MB).
- `bun %TEMP%\opencode\r15-build.ts`, `python %TEMP%\opencode\r15-check.py`:
  ilk Playwright route taklidi credentialless alt belgeye ulaşmadı; iki yerel HTTPS
  origin ve geçici fixture sertifikasıyla Chromium'da opaque origin, form, iframe,
  JSON doğrulama, sentetik Bearer ile tek POST, cookie/referrer olmaması, 429 ve
  Retry-After, aşırı yanıt, CORS izinsiz GET yanıtının okunamaması PASS.
  Bu test production endpoint, tüm tarayıcılar veya tam ağ/CPU izolasyonu kanıtı
  değildir. CSP belge kaynaklarını sınırlar; frame navigasyonu ağ güvenlik duvarı
  değildir. Credentialless desteklenmiyorsa başlatma kapalıdır.

### Dilim 13 — R16 renderer ve Linux testi

- R15 `b3efe1f7c2af3ab8f427558188131e84ee0baa67` uzak main ile eşit.
- Önce `go test ./service -run TestWebpageRenderRespectsProviderCooldown -count=1`
  FAIL: alt kaynak 429 olsa bile renderer başarılı içerik döndürebiliyordu. Artık
  render durur; metin ve render istekleri redirect dahil aynı process içinde host
  başına bekler. 1024 kayıt, süre dolmadan tahliye yok, Retry-After saniye/tarih
  ve uzun süre kontrolü Studio ile ortak. HTTP API 429/Retry-After döndürür.
- `go test ./controller ./service -run 'TestPlaygroundFetch|TestWebpageRender|TestStudioReference|TestRetryAfterCooldown|TestProtectedFetch' -count=1 -timeout=90s -v`: yerel testler PASS;
  `TestWebpageRenderLinuxWorker` SKIP. `go build ./...`, bağımsız relaykit build
  ve `git diff --check` PASS.
- `docker info --format '{{.OSType}} {{.CgroupVersion}}'`: Windows Docker Desktop
  Linux engine named pipe bulunamadı. `tools/webpage-renderer/README.md` opt-in
  test komutu gerçek worker ile JS, kaynak ayarları, iptal ve cleanup kontrolü
  içerir. Henüz Linux'ta koşmadı; limitlerin yük altında uygulanışı, DNS/egress,
  deadline ve OOM ayrıca kanıtlanmalı. İzolasyonsuz çalıştırma eklenmedi.

### Dilim 14 — R17 ortak arama motoru

- R16 `622f8e43a0e7676e93f9c07a066d5c7135491c6b` uzak main ile eşit.
- Önce yeni UI seçici testi ve 429 regresyonu FAIL. Eski akış SearXNG'de
  hata/boş sonuçtan sonra sorguyu farklı motorlara gönderiyordu. Artık yalnız
  seçili motor kullanılır; redirect ve otomatik tekrar yok. Sekiz slot, 15 s,
  yanıt boyutu sınırı ve host bazlı 429 beklemesi var. Arama başarısız olsa da
  :online sohbetin ve Studio optimizasyonunun mevcut hata toleransı korunur.
- Ayar toplu kayda dahil; eski kurulumlarda varsayılan SearXNG, adres yoksa
  kapalı. Görsel aramada img_src öncelikli, metin motorlarında araç sunulmaz.
  Surface toggle'ları korunur. 8 dilde seçim ve açıklama kontrol edildi.
- `go test ./controller ./service ./service/discordbot ./model -run 'TestOnlineSearch|TestSearchOnline|TestSearchImages|TestUnwrapDDG|TestStudioOptimizer|TestPlaygroundFetch|TestWebpageRenderRespects' -count=2 -timeout=90s`: dört paket PASS.
  SQLite ayar kaydı/ret, :online mesaj ekleme, Playground, canlı destek,
  Discord araç çağrısı, optimizer ile loopback ve sentetik HTTP yanıtları.
- `bun run test src/features/system-settings/operations/__tests__/online-search-settings.test.tsx --maxWorkers=1 --testTimeout=20000`: PASS. Typecheck, oxfmt check,
  `bun run build` (64.186 MB), `go build ./...`, bağımsız relaykit build ve
  `git diff --check` PASS; oxlint sıfır hata, bir mevcut any uyarısı.
- Kamu servislerine canlı sorgu yapılmadı. DuckDuckGo HTML biçimi değişebilir;
  erişilebilirlik, kullanım izni ve gerçek sonuç kalitesi kurulumda doğrulanmalı.

### Dilim 15 — R21/R22 Studio medya geçmişi ve önizleme

- R17 `9dc95d9106188e9b81fa6f9567db880dada07397` uzak main ile eşit.
- Önce üç Go regresyonu FAIL: optimizer hatasında uzak URL ve düz liste kaldı,
  500 kayıt sonrasında temizlik durdu, yarım kalan toplu işlem dosya bıraktı.
  Worker doğrulanmış URL'leri optimizer öncesinde `details` ve `inputs.details`
  içine yazar; ikinci geçiş yalnız etkin detayları günceller. Silme adayları
  kullanıcının tüm canlı geçmişi üzerinden akışla elenir; bozuk/eksik okuma
  silmeyi engeller. Başarısız grupta önceden yüklenmiş dosya korunur.
- Dört önizleme testi önce eksik düğmeler nedeniyle FAIL. Başlangıç/bitiş karesi,
  kaynak ve üç tür için erişilebilir düğmeler ve iç içe modal eklendi. Hatalı
  medya uyarısı, inline ses durdurma ve Esc/Enter sonrası odak test edildi.
  Mevcut sekiz dilin etiketleri kullanıldı; Preview: için namespace ayrımı kapalı.
- `go test ./controller ./model -run 'TestStudio|TestCleanupUnusedStudio|TestUpsertStudio|TestListStudio|TestMergeStudio|TestUploadStudioReference|TestGetStudioItems' -count=1 -timeout=90s` PASS.
- `bun run test src/features/studio --maxWorkers=2 --testTimeout=20000` 20 dosya,
  97 test PASS. `bun run typecheck`, oxfmt check, `bun run build` (64.189 MB),
  `go build ./...`, `git diff --check` PASS. Yedi dosyada oxlint sıfır hata,
  Studio index'te altı mevcut uyarı. Gerçek codec/fullscreen, eşzamanlı çoklu
  instance dosya silme/yazma ve hiç gönderilmeyen taslakların GC'si doğrulanmadı.

### Dilim 16 — R23/R24/R33 katalog, muafiyet ve fallback

- R21/R22 `bcaecaf01d4def27af15cb9451977356a7905441` uzak main ile eşit.
- İlk üç dosyada 10 FAIL: filigran ve eski genel fallback combobox'ı ile 8 dilde
  açıklama eksikti. Diğer üç seçici de önce FAIL. Moderasyon zaten `scope=site`
  kullanıyordu. Aynı sorgu ve görünen ad/ID dönüşümü altı ekran için paylaşıldı.
  `getAllModels` taramasında kalan dört tüketici kanal/etiket düzenleyicisidir;
  oran ve kupon ekranları `getEnabledModels` ile kurulu ID'leri kullanır.
- Arayıp seçtikten sonra liste zaten kapalıysa Esc tüm ID'leri silip boş dize
  kaydediyordu. Regresyon önce FAIL; artık aramayı kapatmak seçimleri silmez.
  Engelli modeller okunamazken boş liste yazabilen form da önce FAIL: kullanıcı
  ve listesi yüklenene kadar kayıt kapalı, geç yanıtlar dikkate alınmaz.
  Filigran test fixture'ı geçerli render manifest'i döndürecek şekilde düzeltildi.
- `go test ./controller ./service -run '^TestChannelListSiteModelsUsesConfiguredCatalogAndDisplayNames$|^TestShouldApplyVideoWatermark' -count=1 -timeout=90s -v` PASS.
- `bun run test auto-model-options.test.tsx blocked-models.test.tsx media-model-rules.test.tsx watermark-save.test.tsx moderation-i18n.test.tsx sensitive-words-section.test.tsx relay-fallback-section.test.tsx settings-user-select.test.tsx sandbox-bandwidth.test.tsx --maxWorkers=2 --testTimeout=20000` 9 dosya/39 PASS.
- `bun run typecheck`, oxfmt check, `bun run build` (64.192 MB), `git diff --check`
  PASS; 14 TS/TSX dosyasında oxlint 0 hata, 4 mevcut uyarı. React testleri ağ
  sınırında taklit yanıt kullanır; backend katalog testi SQLite üzerinde çalıştı.

### Dilim 17 — R27 ve R25 ayarları

- R23/R24/R33 `a8fc288c46a0bf412b75cc358a3e00fd7995957b` uzak main ile eşit.
- Önce Go testlerinde eksik Redis fixture'ı düzeltildi; ardından tekli ve toplu
  kaydın hatalı etkinleşmesi, OAuth kapanınca botun kalması ve ayar yanıtında
  iki sentetik token'ın dönmesi FAIL. Dört UI testi de önce FAIL: OAuth formu üç
  PUT gönderdi, bot anahtarı etkin kaldı, token temizlenmedi, model seçici yoktu.
- Aynı transaction içinde OAuth satırı kilitlenir, client ID/secret ve bot token
  kontrol edilir. Kapanış kalıcıdır; OAuth açılması tek başına botu başlatmaz.
  Startup ve periyodik ayar senkronizasyonunda da önkoşullar yeniden denetlenir.
  Bot ayarları tek PUT; parola alanı kayıtlı değeri göstermez, boşsa korur.
  Ortak seçenek cache'ine Discord secret/token yazılmaz. Üç model site kataloğundan
  seçilir. Mevcut sekiz dilin OAuth uyarısı ve kayıtlı kimlik bilgisi metni kullanıldı.
- `go test ./controller ./model ./service/discordbot -run 'TestDiscord|TestSyncSettings|TestCurrentSettings|TestUpdateOption|Test.*StudioDiscord|Test.*Option' -count=1 -timeout=90s` PASS.
- `bun run test discord-oauth-save.test.tsx discord-bot-settings-section.test.tsx --maxWorkers=2 --testTimeout=20000` 2 dosya/4 PASS. Base UI switch için
  aria-disabled ve tıklama sonrası durum kontrol edildi. Typecheck, oxfmt check,
  `bun run build` (64.192 MB), `go build ./...`, `git diff --check` PASS;
  oxlint 0 hata, registry'de mevcut bir uyarı. SQLite ve sentetik bot nesnesi
  kullanıldı. Canlı Discord gateway, çoklu instance ve uzak DB'ler denenmedi.

### Dilim 18 — R26 Discord kanal yönergeleri

- R27 `843b6df940cd6e755c0d906741e401ffda2e033e` uzak main ile eşit.
- Önce dört regresyon FAIL: eski sabit mesaj hiç taşınmıyordu, geçmiş okuma izni
  olmadan yazılıyordu, boş metinli etkinlik işlenmiyordu ve 640 s Retry-After
  dolmadan yeni istek gönderiliyordu. https://docs.discord.com/developers/resources/message.md
  ve https://docs.discord.com/developers/topics/permissions.md ile doğrulandı:
  discordgo v0.29'un `/pins` yardımcısı ilk 50 ile sınırlı. `/messages/pins`
  `items[].message` döndürür; eksik sayfa veya izinle yazma yapılmaz.
- Kanal başına tek timer, 2 s birleştirme, en az 15 s ara, hata sonrası 5 dk
  bekleme ve kapanış iptali. Bot REST çağrılarında 429/502 otomatik tekrarı kapalı;
  HTTP ve gövde beklemelerinin uzunu uygulanır. Pin onaylanmadan eski mesaj
  silinmez; yalnız kendi yönerge embed'leri temizlenir. Sistem pin bildirimi
  ve yönergenin kendisi taşımayı tetiklemez. Toplam okuma 10 sayfa + 20 yakın
  mesajla, silme tur başına üçle sınırlı. Yetki kaybı sırasında sabitlenememiş
  eski gönderi 20 mesajlık pencere dışına taşarsa elle temizlik gerekebilir.
- `go test ./service/discordbot -count=1 -timeout=60s` PASS (gerçek discordgo,
  sentetik HTTP, synctest sanal saati, ikinci bot oturumuyla yeniden okuma).
  `go test ./service ./controller -run 'TestDiscord|TestStudioReference|TestWebpageRenderRespects|TestRetryAfterCooldown|TestOnlineSearch' -count=1 -timeout=90s`,
  `go build ./...`, `git diff --check` PASS. Canlı Discord ve birden fazla
  eşzamanlı bot instance'ı denenmedi. Bekleme kaydı process içindedir.

### Dilim 19 — R25 Discord medya ve relay

- R26 `ef0be195325c73831fd65fb8d581c774ccb3b83c` önceki uzak main.
- İlk route testinde video GET modu, queued durum eşlemesi ve yerel video içeriği
  başarısızdı. Ardından çift frame yüklemesi, kaybolan image edit girdisi, Aepi
  202 sonrası nil usage panic ve boş çıktının 200 olması FAIL olarak gözlendi.
  Tamamlanan yerel videoda kullanıcı/görev/aktif dosya kaydı ve boyut eşleştirilir.
- `!imagine`, `!video`, `!video-start`, `/imagine`, `/video` aynı iş yolunu
  kullanır. Discord CDN imzaları sağlayıcıya aktarılmaz. 8 MiB toplam giriş,
  4 eşzamanlı medya işi, en çok 120 durum okuması; 24 MiB ikili çıktı sınırı.
  Bağlı hesap için tek açık `discord-bot:<Discord ID>` anahtarı; paylaşımlı
  kullanımda `DISCORD_RELAY_API_KEY` ile sonlu kotalı normal kullanıcının
  `discord-bot` anahtarı gerekir. Her relay isteğinde sahiplik tekrar kontrol edilir.
- Aepi yükleme/submit/poll yanıtları boyut ve süre sınırlı. Sağlayıcı 429 ve
  90001 s Retry-After için ikinci istek yerel reddedildi, yeniden gönderim veya
  kuyruk satırı yok. Discord dolu Aepi kuyruğuna girmez. Cooldown process içi;
  video worker'ın DB/dosya yazma adımı fixture'da simüle edildi. R43 açık.
- `go test ./router ./service/discordbot ./relay/channel/task/aepi ./relay/channel -count=1 -timeout=110s` PASS.
  `go test ./router ./relay/channel/task/aepi ./relay/channel ./relay ./service ./controller ./model -run 'TestDiscordMedia|TestConvertToAepi|TestConvertToOpenAIVideo|TestAnonymous|TestStudioReference|TestWebpageRenderRespects|TestRetryAfterCooldown|TestVideoProxy|TestTaskStatus|TestAepi' -count=1 -timeout=90s` PASS (relay ve model eşleşme yok).
- `bun run test discord-oauth-save.test.tsx discord-bot-settings-section.test.tsx --maxWorkers=2 --testTimeout=20000`: 2 dosya/4 PASS. `bun run typecheck`, değişen
  iki TSX'te oxlint/oxfmt check, `bun run build` (64.194 MB), `go build ./...`,
  `git diff --check` PASS. Windows, SQLite, sentetik Discord ve loopback provider.

### Dilim 20 — R28 Discord hesap bağlama

- R25 `6b96419a3dbbf6d75b3e0cc59ccd36da68b7a021` uzak main ile eşit.
- Tam sayfa OAuth girişinde kaybolan kod için UI testi FAIL, backend devam testi
  eksik metotla derlenemedi. Profil fragment'i router öncesinde kaldırılır. Giriş
  sonrasında eski kod yerine aynı kimlik ve son süreli yeni kod üretilir. URL'de
  normalizasyon sonrası çift eğik çizgili yönlendirme reddedilir.
- Kod tek başına bağlamaz. Aynı Discord ID'si ve aktif site oturumu gerekir.
  Callback tekrarları, başka oturum ve kimlik, kapalı bot, mevcut bağ ve süre
  aşımı test edildi. Discord HTTP işlemleri boyut/süre/kapasite sınırlıdır.
- `go test ./controller ./model ./oauth ./service/discordbot ./middleware -run 'TestDiscord|TestOAuth|TestAuthFlow|TestGenerateOAuthCode|TestTryUserAuth|Test.*LoginSession|TestSyncSettings|TestCurrentSettings' -count=1 -timeout=90s` PASS.
- `bun run test discord-link.test.tsx auth-redirect.test.ts oauth-bind-window oauth-callback-mode discord-oauth-save discord-bot-settings-section auth-session.test.ts --maxWorkers=2 --testTimeout=20000`: 7 dosya/42 PASS. `bun run typecheck`, oxlint ve son oxfmt check
  PASS. İlk PowerShell alıntılama ve pipeline hatasından sonra `bun -` ile 8 dil,
  `bun run build` (64198.7 kB, gerçek çıkış kodu 0), `go build ./...` PASS.
  Windows, SQLite, React/jsdom ve taklit sağlayıcı; uzak DB yarışları, gerçek
  gateway ve canlı tarayıcı OAuth turu doğrulanmadı.

### Dilim 21 — R29 çıkış seçeneklerinin uygulanabilirliği

- R28 `c6f6bba0fda5e769e0a7704c3522e5e2dd95c25d` uzak main ile eşit.
- 13 Aralık: `common/proxy_url.go` ve `service/http_client.go` statik inceleme:
  HTTP(S) proxy ve SOCKS istemci yolu mevcut. `go.mod` taramasında görülen
  `third_party/minivpn` içindeki goptlib Tor istemcisi değildir. `go test ./common
  ./service -run 'Test.*ProxyURL' -count=1 -v` eşleşme yok. Aşağıdaki inceleme
  doküman ve kaynak kodu düzeyindedir; tünel/çıkış deneyi yapılmadı.
- [Tor SOCKS](https://spec.torproject.org/socks-extensions.html) TCP akışını
  bir Tor istemcisine verir; SOCKS tek başına bu ağı kurmaz. Gömülü seçenek
  [Arti](https://docs.rs/crate/arti-client/latest) Rust, MIT veya Apache-2.0;
  derleme/FFI ve transitif lisans denetimi, ağ dizini ve röleler gerektirir.
  Ayrı devreler aynı çıkışa gelebilir; HTTP isteği sayısı IP sayısı değildir.
- [WARP yerel proxy](https://developers.cloudflare.com/cloudflare-one/team-and-resources/devices/warp/configure-warp/warp-modes/)
  kayıtlı Cloudflare One istemcisine ve profile bağlıdır. MASQUE/HTTP3 gerekir;
  bu modda WireGuard ve HTTP/2 fallback desteklenmez. [Tüketici lisansı](https://www.cloudflare.com/application/terms/)
  kişisel, devredilemez, geri alınabilir; sunucu dağıtım hakkı varsayılamaz.
  Kurumsal kullanım ve üçüncü kişilerin trafiği için geçerli sözleşme kontrol edilir.
- [WireGuard](https://www.wireguard.com/) UDP üstünde IP tüneli; Linux kernel
  bileşeni GPLv2, [wireguard-go](https://git.zx2c4.com/wireguard-go/plain/README.md)
  MIT izin metinli. Userspace uygulaması bile yetkili peer, anahtar dağıtımı,
  yönlendirme ve çıkış altyapısı ister. Aynı NAT ardındaki 24 peer tek IP olabilir.
- ProxyLists bir protokol veya ortak lisans değil. [HTTP CONNECT](https://www.rfc-editor.org/rfc/rfc9110#section-9.3.6)
  veya [SOCKS5](https://www.rfc-editor.org/rfc/rfc1928) adresini yayımlamak,
  uç için kullanım izni vermez. Belirli kaynak/sözleşme sunulmadı. Açık proxy
  taraması yok; yönetici tarafından yetkilendirilmiş envanter esas alınır.
  [429](https://www.rfc-editor.org/rfc/rfc6585#section-4) ve [Retry-After](https://www.rfc-editor.org/rfc/rfc9110#section-10.2.3)
  çıkış değiştirerek aşılmaz. Belge erişimleri webfetch/fetch ile doğrulandı.

### Dilim 22 — R31 relay ve sağlayıcı bekleme süresi

- R29 `0ec71b7c653a71a70e5ea02b805d42fb5f353064` uzak main ile eşit.
- Önce 90001 saniyenin 86400'e, sonra 1'e inmesi, CONNECT 429'un bağlantı
  hatası sanılması, ikinci kanaldan tekrar ve Antigravity ortam değişimi FAIL.
  Açık proxy ayarı dışındaki varsayılan transport testi de önce FAIL. Tekrar
  koşumda fixture'ların sabit kanal/host durumunu paylaşması ayrıca düzeltildi.
- Ortak HTTP relay hedef hostu worker yönlendirmesinden önce belirler. 429 gövdesi
  korunur, cooldown süresi yukarı yuvarlanır. Ortam değişimi ve tünel üzerinden
  tekrar kaldırıldı. OpenCode ortak HTTP transportuna geçti. Canlı servis uyumu
  denenmedi. 1024 host sınırı process içi; yeniden başlatma, dağıtık instance ve
  ortak HTTP relay dışındaki tüm özel istemciler için garanti değildir.
- `go test ./service ./relay/channel ./relay/channel/opencode ./relay/channel/antigravity -run 'TestAnonymous|TestOpenCodeCooldown|TestQuotaResponseDoesNot|TestRelay429|TestRelayProxyConnect|TestRetryAfterCooldown|TestDoRequest' -count=2 -timeout=45s` PASS.
- `go test ./relay/channel ./relay/channel/antigravity ./relay/channel/opencode ./relay/channel/task/aepi ./router -count=1 -timeout=110s` PASS.
- `go test ./service ./controller -run 'TestAnonymous|TestRelayProxyConnect|TestRetryAfterCooldown|TestDiscordMedia|TestWebpageRenderRespects|TestAepi|TestStudioReference|TestSearchOnlineStops|TestVPNGate|Test.*HTTPClient' -count=1 -timeout=90s` PASS. `go build ./...`, `git diff --check` PASS.

### Dilim 23 — R31 atama, sağlık ve batch

- Dilim 22 `e2b4a423795485d700c165759a07fc00272236d5` uzak main ile eşit.
- `go test ./controller -run '^TestProxyHealth' -count=2 -timeout=45s -v`:
  URL değişikliği iki turda PASS. 429 testi yalnız ikinci turda FAIL: yeni worker'a
  rağmen sabit hedefin önceki cooldown'ı doğru şekilde 0 çağrıya yol açıyordu.
  Serviste bağımsız hedef tablosu ve iki loopback worker, controller'da önceden
  alınmış 429 ile cevap/header sınandı. Gerçekte 429 alan proxy'nin de beklemesi
  ve native batch'in `local_async`'e geçmemesi önce FAIL oldu; ikisi düzeltildi.
- Manuel/otomatik atamada ve ortak HTTP relay'de güncel başarılı gözlem gerekir.
  Bağlı adres kayıp, kapalı, eski veya doluysa 503; beklemede 429. Kapasite
  gövde kapanışı/EOF'a kadar tutulur. Kontrol reddi önceki ölçümü bozmaz.
  UI toplu kontrolde durur, süreyi gösterir ve hatadan otomatik silme yapmaz.
  Yerel SQLite ve sentetik HTTP; çoklu instance, kalıcı cooldown ve canlı
  sağlayıcı denenmedi. Native batch hâlâ kanal proxy'sini kullanır.
- `go test ./controller ./relay/channel ./service ./model -run 'TestProxyHealth|TestAnonymous|TestRelay429|TestRelayProxyConnect|Test.*Batch' -count=2 -timeout=90s` PASS.
- `go test ./common ./controller ./relay/channel ./relay/channel/opencode ./relay/channel/antigravity ./relay/channel/task/aepi ./service ./model ./router -run 'Test.*Proxy|TestAnonymous|TestRelay429|Test.*Batch|TestVPNGate|TestOpenCodeCooldown|TestQuotaResponseDoesNot|TestRetryAfterCooldown|TestDoRequest|TestDiscordMedia' -count=1 -timeout=110s` PASS (task/aepi eşleşme yok).
- `bun run test src/features/proxy-pool proxy-settings.test.tsx --maxWorkers=2 --testTimeout=20000` 3 dosya/5 PASS; `bun run typecheck`, oxfmt check,
  `bun run build` (64203.3 kB), `go build ./...`, `git diff --check` PASS.
  İlk PowerShell glob hatasından sonra açık dosya listesiyle oxlint 0 hata,
  registry'de bir mevcut any uyarısı.

### Dilim 24 — R30 yönetici envanteri

- R31 `40c2df8b027e8d573edaa8b6ce1c0b2841868ce7` uzak main ile eşit.
- `go test ./service ./controller -run 'TestProxyHealth(Scheduled|Assignment|Batch)' -count=1 -timeout=30s`: ilk turda varsayılan HTTP portunun üç yazımı üç satır oluşturdu ve eşit gecikmede daha hızlı gözlem seçilmedi (FAIL). Host/port normalizasyonu ve başarılı en az 64 KiB yanıtların pasif uygulama hızı eklendi. Hız salt hat kapasitesi değildir; yük ve gecikme eşitse yakın ölçüm kullanılır. Sıralama atamada yapılır, 429 sonrasında yeniden seçim yapılmaz.
- SQLite ve yerel HTTP: varsayılan 60 dakika, 59 dakikalık ölçüm ve elle kapatılan kayıt atlandı, otomatik kapatılan sağlıklı kayıt açıldı, eşzamanlı manuel test reddedildi. Dakikada en çok 64 aday, tek kontrol, tur başına 55 s; yoğunlukta her kayıt için saat garantisi yok. 4096 hız örneği ve 4096 proxy beklemesi; dolunca yeni 429 için en uzun taşma süresince toplu bekleme. Dolu tablo testi önce eksik tipte derlenemedi.
- `go test ./service ./controller ./relay/channel ./model -run 'Test.*Proxy|TestAnonymous|TestRelay429|TestVPNGate|TestBatchProvider' -count=2 -timeout=90s`, `go build ./...`, `git diff --check` PASS.
- Harici liste yetkisi/formatı verilmedi. Yeni açık proxy taraması yok. Geçmiş kayıtları birleştiren migration, çok instance atomik dedup ve `ListProxyPoolProxies` kullanan tüm-yeniden-atama için sabit bellek kanıtı yok.

### Dilim 25 — R32 gözlenen durum

- R30 `95b24570ed2ef1c9d39394f6de2e7bf42001c819` uzak main ile eşit.
- Bağlı olmayan süreçten ve önceki DB kaydından aktif tünel/IP gösterilmez. Tünel sayısı core bildiriminden, IP ise havuzun başarılı ölçümünden gelir. Yeniden bağlanırken sayı sıfırdır. VPNGate hedefi eksikse 24 varsayımı kaldırıldı, 0 korunur. Ölçümde de sağlayıcı ve proxy beklemesi uygulanır.
- `go test ./service -run '^TestProxyCooldownEventOnlyStoresOrigin$' -count=1` ilk çalıştırmada FAIL: kullanıcı bilgisi çıkarılsa da yol/sorgu/fragment olayda kalıyordu. Şimdi yalnız şema ve host:port kaydedilir.
- `go test ./service ./controller -run 'Test.*Proxy|TestPsiphon|TestVPNGate|TestRetryAfterCooldown' -count=2 -timeout=90s`, `go build ./...` PASS. `bun run test src/features/proxy-pool proxy-settings.test.tsx --maxWorkers=2 --testTimeout=20000` 3 dosya/6 PASS, `bun run typecheck`, oxlint ve biçimlendirme sonrası oxfmt check PASS. Windows, SQLite ve React; canlı tünel kurulmadı.

### Dilim 26 — R34 custom navigation icon fallback

- Ayar önizlemesi doğrudan fallback'siz `ReactIconByName` kullandığı için lazy
  paket yüklenirken boş kalabiliyordu. Önizleme artık sidebar ile aynı
  `ReactIconByName` bileşenine Link2 veriyor (sidebar bunu `getCustomNavIcon` üzerinden yapar). İlk render'da Link2
  gösterip paket hazır olduğunda gerçek react-icon'a geçiyor ve bilinmeyen adı
  da boş yerine güvenli fallback ile gösteriyor.
- `bun run test src/components/__tests__/custom-nav-icon.test.tsx src/features/system-settings/maintenance/__tests__/custom-nav-config.test.ts --maxWorkers=2 --testTimeout=20000`: 2 dosya/19 test PASS. `bun run typecheck`, ilgili dosyalarda oxlint ve oxfmt check PASS. Windows/jsdom; gerçek production chunk ağı ve tarayıcı görsel testi yapılmadı.

### Dilim 27 — R35 seçim ve kayıt

- R32 `b4f1219`, R34 `df8a174` uzak main üzerinde doğrulandı. İlk kart testinde
  React tıklamayı üç kez üst bileşene taşıdı. Select tetikleyicisi kendi callback'ini
  koruyup yayılımı durdurur; portalın konumlandırıcısı seçenek tıklamasını karşılar.
  Mevcut admin satırı zaten hücrede yayılımı durduruyordu: dokunma testi değişiklik
  öncesinde de geçti. Filtre ile satırdaki durum güncellemesi ayrı ayrı sınandı.
- `bun run test select-mobile.test.tsx admin-tickets/__tests__/selectors.test.tsx ads-selectors.test.tsx settings-user-select.test.tsx create-ticket-dialog.test.tsx --maxWorkers=2 --testTimeout=20000` doğrudan koşum 5 dosya/9 PASS. `bun run typecheck`, üç dosyada oxlint --no-ignore ve oxfmt --check PASS. jsdom'da portal, z-50 sınıfı, Esc, odak ve tek PUT; gerçek ekran katman sırası ölçülmedi.
- `go test ./controller -run '^TestAdminUpdateTicketPersistsClosedSelection$' -count=2 -timeout=45s` PASS: aynı PUT içeriği Gin handler üzerinden SQLite'a yazıldı ve yeniden okundu.

### Dilim 28 — R36 destek oluşturma

- R35 `3c9830eef5d56105aea27918a2964c5cd30dcfbd` uzak main ile eşit. Router'da
  iki create yolu CAPTCHA'yı koruyor. GlobalAPIRateLimit bu POST'ları ayırıyor;
  controller UTC gününü ve iki tür için ortak IP beklemesini denetliyor.
- `go test ./controller -run 'Test(GuestTicket|TicketCreateCooldown|AuthenticatedTicket)' -count=2 -cpu=1 -timeout=30s` önce panic: kapalı asistanın goroutine'i fixture kapandıktan sonra ayarı okuyup DB'ye gitti. Dört çağrı noktasında karar artık çağrı anında; açık iş ayarın kopyasını kullanıyor.
- `go test ./controller ./service ./middleware -run 'Test(GuestTicket|TicketCreateCooldown|AuthenticatedTicket|GlobalAPIRateLimiterDefersTicket|LiveSupport|AdminUpdateTicket)' -count=2 -cpu=1 -timeout=60s` üç paket PASS; `bun run test ticket-settings-section.test.tsx --maxWorkers=1` 1 PASS. SQLite/miniredis. Önceki karma koşumda geçici loopback port hatası ve R38'de ayrı sabit kullanıcı fixture sorunu görüldü. Çoklu süreç atomikliği kanıtlanmadı.

### Dilim 29 — R37 eşzamanlı moderasyon

- R36 `e7f91f3b48f20dcfbc8223af5a3d337548160c3d` uzak main ile eşit.
- Yeni testin ilk halinde başlangıçta verilen StreamingTimeout eksik olduğu için
  NewTicker panic ve istemci timeout oldu. Fixture 30 saniyeyi ve eksik tabloları
  hazırlayınca mevcut uygulama geçti; üretim kodu değişmedi. İki HTTP sunucusu,
  SQLite, Distribute → Playground → Relay ve alt sınıflandırıcı çağrısı kullanıldı.
  İstemci ilk parçayı okuyana kadar karar verilmedi. Ret sonrasında sağlayıcı
  iptali gözlendi; bekleyen ikinci parça, DONE ve gövdeye ek JSON hata yoktu.
- `go test ./controller -run 'TestStreamingModeration|TestModerationGate|TestParseModeration' -count=2 -timeout=35s` PASS. Gönderilen ilk parça geri alınamaz. Tüm sınıflandırıcıların hata vermesinde mevcut izin politikası geçerli. Ücretli sağlayıcı ve diğer protokoller sınanmadı.

### Dilim 30 — R38/R39 model kotaları

- R37 `2c6501aa657c43e6a06fa3e301e4bd0dce10944b` uzak main ile eşit. Önce yeni model testi tip eksikliğinde derlenemedi; gerçek Playground/API testi üçüncü istekte 429 yerine 200 verdi, Retry-After yoktu. Web testlerinde Add rule ve detay bileşeni eksikti. Eski `TestGetUserRateLimitStatusReportsTheStricterWindow` ikinci koşuda sabit kullanıcıdan dolayı FAIL; fixture artık her koşuda farklı sayaç kullanır.
- Sistem ayarları → güvenlik → hız sınırları: `ModelWindowRules` genel throttle'dan bağımsızdır. Örnek: `[{"group":"free","models":["chat-a"],"regex":"^chat-b","seconds":60,"requests":3},{"group":"free","models":["chat-a"],"seconds":86400,"total":5000}]`. Kuraldaki modeller sayacı paylaşır; hesaplar ayrıdır. Dönemler Unix başlangıcına hizalı, sıfır eşik kapalı. DB hatası 503. Tüm eşleşmeler sabit kilit sırasıyla aynı transaction içinde ayrılır. Eşik değişimi sayacı sıfırlamaz. Başarısız relay iade edilir. Geç sonuç yeni pencereyi etkilemez.
- Gerçek OpenAI uyumlu loopback sağlayıcı, Distribute → Playground ve API Relay, SQLite: 3 token ayırıp 2 kullanıldı, ikinci istek geçti, üçüncü sağlayıcıya ulaşmadan reddedildi. Model detayında oturumun grubuyla eşleşen pencere ve eşikler gösterilir; sorgudaki farklı grup dikkate alınmaz. Tahmin parasal hesaplamadan ayrıdır. Açık çıktı sınırı yoksa kalan hak ayrılır; bu, sağlayıcının tek yanıtı aşmasını önlemez. Kullanım yoksa rezervasyon kalır. Task kabulü istek sayar; asenkron token mutabakatı, fallback hedefinin ayrı kotası ve üretimde çok süreç/MySQL/PostgreSQL kanıtı yok. Crash sonrası açık rezervasyon dönem sonunda düşer.
- `go test ./controller ./model ./service ./setting ./middleware -run 'TestModelWindow|TestGetUserRateLimitStatus|TestModelRedisRateLimit|Test.*Option|TestStreamingModeration|TestStudioGenerationReal|TestDiscordMedia|TestPostTextConsumeQuota|TestEstimateRequestToken' -count=2 -timeout=90s` PASS (setting eşleşme yok). `go build ./...` PASS. `bun run test model-windows.test.tsx model-quotas.test.tsx --maxWorkers=2 --testTimeout=20000` 2/2 PASS, `bun run typecheck`, `bun run build` 64211.4 kB, 10 dosyada oxfmt --check PASS, oxlint 0 hata/5 mevcut uyarı. İlk lint hataları düzeltildi. Sekiz locale JSON okundu.

### Dilim 31 — R40 model erişimi

- R38/R39 `2c72cce67325e58698ff34e4568a7ecc8021f057` uzak main ile eşit. İlk web koşumunda altı hata: 403 sonrası modal yoktu, 503 otomatik yeniden bağlanma/ikinci POST ve 429/503 video üç POST üretiyordu. Sekiz dilde yeni metin kontrolü de önce başarısızdı. Dialog başlığında dekoratif ikonun adı iki defa okunuyordu.
- İşlemler → Playground → Model erişimi: Studio kapalıyken de site modeli seçimi, RE2, sunucu ve davet kaydedilir. Eski Studio listesi tüm girişlerde geçerli. Doğrulama çalışmıyorsa kısıt kalkmaz; 503 ve varsa bekleme süresi döner. Üye olmayanlara 403 ile bağlama ve katılma bilgisi verilir. Aynı istekte tek üyelik kontrolü paylaşılır. API ve Playground sohbeti, görüntü/video, batch'in ikinci satırı, fallback ve etiketler sınandı. Studio ve Playground modalı sunucudan ilgili modeli sorgular. Video aracı belirsiz POST'u otomatik tekrarlamaz.
- `go test ./controller ./service ./service/discordbot ./middleware ./model ./router -run 'TestModelAccess|Test.*StudioDiscord|TestDiscord|Test.*Option|Test.*Batch|Test.*ModelTag|TestModelWindow|Test.*Fallback|TestStudioGenerationReal|TestStreamingModeration' -count=2 -timeout=110s` PASS (middleware doğrudan eşleşme yok; controller fixture'ı Distribute kullanır). `go build ./...`, `git diff --check` PASS.
- `bun run test src/features/playground src/features/studio model-access media-model-rules-i18n discord-bot-settings-section --maxWorkers=2 --testTimeout=20000`: 42 dosya/220 PASS. Lint düzeltmesinden sonra `bun run test model-access video-submission use-stream-request media-model-rules-i18n tool-stream-order --maxWorkers=2 --testTimeout=20000`: 7 dosya/29 PASS. `bun run typecheck`, `bun run build` (64220.5 kB), 19 dosyada oxfmt --check PASS; oxlint 0 hata, 13 mevcut uyarı. Windows, SQLite, yerel sağlayıcı, taklit Discord ve jsdom. Canlı Discord, tüm protokoller ve çoklu instance ayar yayılımı doğrulanmadı.

### Dilim 32 — R41 Playground hizası

- R40 `233840d88fb99b4a3f0dc726f2895c58cf114550` uzak main ile eşit. Var olan sınıf yardımcısı doğruydu. `PlaygroundChat` üzerinden paragraf, kalın liste öğesi ve görünüm değiştirme regresyonu ilk çalıştırmada da geçti. Üretim kodu değiştirilmedi.
- `bun run test message-layout.test.tsx message-alignment.test.ts --maxWorkers=1` 2 dosya / 3 PASS; `bun run typecheck`, yeni dosyada `oxlint --no-ignore -c .oxlintrc.json` ve `oxfmt --check` PASS. React/jsdom sınıf ve render kontrolü; fiziksel ekran ölçümü yapılmadı.

### Dilim 33 — R39 sağlayıcı çıktı bütçesi ve fallback

- R41 `5f5ed6a56ec6ee8629992b3f15ef5751f1fa5949` uzak main ile eşit. `go test ./controller ./model -run 'TestModelWindow(Omitted|Fallback|Unknown)' -count=1 -timeout=60s` önce FAIL: iki cevap için 6×2, 10 sınırını geçti; sağlayıcıda üst sınır yoktu, kullanım yokken tahmin hak iade etti, ikinci fallback de sağlayıcıya gitti. Nihai gövde testi önce derlenemedi. Eksik ByogModel fixture'ı da eklendi.
- Tek transaction en dar bütçeyi tüm eşleşmelerde ayırır. Metin isteğinde dönüştürme ve override sonrası, passthrough dahil, kalan hak aday sayısına bölünür. OpenAI, Responses, Gemini ve Claude alanları için gövde testi; OpenAI uyumlu loopback'te iki aday için 5, sonraki istekte 8 görüldü. Yerel tahmin veya bilinmeyen boyut rezervasyonu küçültmez. Fallback'te istenen ve hizmet veren modelin kuralları birleştirilir, ortak kural bir kez sayılır. Hedef doluysa 429 ve Retry-After döner. İstek üst sınırını uygulamayan sağlayıcılar, tüm özel adaptörler, realtime ve medya için kesin fiziksel sınır ölçülmedi.
- `go test ./controller ./model ./relay ./relay/helper ./relay/channel/openai ./service ./router -run 'TestModelWindow|Test.*Fallback|Test.*MaxTokens|Test.*Usage|TestPostTextConsumeQuota|TestStreamingModeration|TestModelAccess|TestDiscordMedia|Test.*Responses|Test.*PassThrough' -count=2 -timeout=110s` 7 paket PASS. `go build ./...`, `git diff --check` PASS. Windows Go 1.27.0, SQLite. `TEST_MYSQL_DSN` ve `TEST_POSTGRES_DSN` yok, Docker Linux engine named pipe bulunamadı.

### Dilim 34 — R39 asenkron iş ve kuyruk mutabakatı

- Dilim 33 `0db313d872e9c248ee6e420c259291b96fc59220` uzak main ile eşit. `go test ./router -run TestModelWindowTaskSubmission -count=1` önce iki POST ve giriş 0; `go test ./service -run TestModelWindowVideoPoll -count=1` önce derlenemedi. `go test ./router -run TestModelWindowQueuedTask -count=1 -timeout=40s` önce kuyruk süresi dolunca 18 token iade edilmedi. Düzeltmeden sonra kabulde gerçek seçili kanala sıfır çağrı görüldü: dahili replay'de ilk kanal bilgisi boştu. `go test ./model ./service -run 'TestModelWindow(TaskCAS|VideoPoll)' -count=1 -timeout=60s` kısmi sayaçlarda önce 25/20 kaldı, 7/4 bekleniyordu.
- Kabul öncesi sayıları bilinmeyen iş, her etkin boyutun kalanını ayırır. Görevle saklanan sayaçlar durum güncellemesini kazanan transaction içinde tek kez uzlaştırılır. GET sayılmaz. Başarısız kabul iade, kabul edilmiş işin terminal hatası yalnız token iadesi yapar. Doubao/VolcEngine için 7 toplam ve 4 çıktı → 3 giriş; tek başına bildirilen boyut güncellenir. Eksik boyutlar saklanır, Kling para birimi token sayılmaz. Kullanım hiç yoksa hak sıfırlamaya kadar kalabilir. Sağlayıcının tek üretimde sınırı fiziksel olarak aşması engellenmiş değildir.
- Kapasite kuyruğu artık aynı satır ve public ID üzerinde kanal seçimi ve durum koşullu geçiş kullanır. Poller kabul sırasında bu satırı almaz; süresi biten iş bir istek olarak kalır. Eski pencere, bozuk sahiplikte rollback, iki poller, 429, sıra ve loopback Aepi sınandı. Ücretli iş, gerçek sağlayıcı ve kabul sonrası DB yazımı sırasında process kaybı doğrulanmadı. Kanal kaydı bulunamadığı için sonuç bilinmeden yapılan toplu kapanışlarda otomatik mutabakat yoktur.
- `go test ./controller ./relay ./model ./service ./router ./relay/channel/task/aepi -run 'TestModelWindow|Test.*Task|TestDiscordMedia|Test.*Aepi|Test.*Fallback|Test.*VideoPoll|Test.*Timeout|TestBulkPolling' -count=2 -timeout=120s` 6 paket PASS. `go build ./...`, `git diff --check` PASS. Windows/SQLite.

### Dilim 35 — R39 Linux derlemesi ve iki süreçte ortak kota

- Dilim 34 `ebcc832126143de48392dc7efba2c2fed542e78d` uzak main ile eşit. `GOOS=linux CGO_ENABLED=0 go test -c -o r42-baseline.test ./service` önce `undefined: setting.WindowLimits` ile FAIL. Go, `_windows.go` son ekini işletim sistemi filtresi sayıyordu. `setting/model_window_rules.go` adıyla aynı içerik bütün platformlarda derleniyor. Linux service test derlemesi ve `GOOS=linux CGO_ENABLED=0 go build ./...` PASS.
- Windows `go test ./model -run TestModelWindow -count=1 -timeout=60s` PASS (yalnız SQLite). Ardından WSL2 Linux 6.18.58.1, kullanıcı düzeyinde, yalnız geçici özel Unix socket'leriyle PostgreSQL 17.12 ve MySQL Community 8.4.13.1 açıldı. Sistem kurulumu yapılmadı. `GOOS=linux CGO_ENABLED=0 go test -c -o r39-model.test ./model`, iki geçici DSN ile `r39-model.test -test.run=^TestModelWindow -test.v -test.timeout=60s`: SQLite, mysql ve postgres alt testlerinin üçü de PASS, SKIP yok. Sunucular durduruldu.
- Tekrar: yalnız boş test DB'leri için `TEST_MYSQL_DSN` ve `TEST_POSTGRES_DSN` ortamda tanımlıyken `go test ./model -run '^TestModelWindowAcrossProcesses$' -count=1 -v -timeout=110s`. Her iki alt süreç kendi bağlantısını açtıktan sonra aynı hesabın iki seçicisi için yarışır. 61. saniyede tek kabul, tek ret, 359 s bekleme, her satırda 1 istek ve 2/3/5 token. Pencere değişimi, başarısız relay iadesi, kalıcı görev yeniden okuma ve iki terminal güncellemeden sonra 1/2/3 kontrol edildi. SQLite dosyasında `_pragma=busy_timeout(5000)` kullanıldı. En eski DB sürümleri, gerçek küme ve production yükü ölçülmedi.

### Dilim 36 — R42 sandbox ağ bütçesi

- Dilim 35 `937eaa4b7e897d8ef640a2b79b097683b8dc484e` uzak main ile eşit. Önce Go testlerinde yeni birimler reddedildi; UI'da Gbps yoktu, bir eski test de 5 s sınırında durdu. Sağdaki iki seçici bağımsız: kbps/Mbps/Gbps, kB/s/MB/s/GB/s, KiB/s/MiB/s/GiB/s. Tam sayı, 1 KiB/s–1 GiB/s; üst sınır çarpmadan önce denetlenir. Geçersiz eski kayıt yalnız ilgili yönde 1 MiB/s'ye düşer.
- Gin `PUT /api/option/bulk` → SQLite ve canlı ayar okumasında 8 Mbps = 1.000.000 B/s, 17 MB/s = 17.000.000 B/s. `runSandboxWorker` tek bir çift limiter üretir; HTTP fetch ve CONNECT broker türetilmiş bağlamlarla aynı `limitSandboxConn` yolundadır. Sanal saat ve iki bağlantıda 1125 B yükleme ve 2000 B indirme bütçeleri tüketildi; ikinci bağlantı iki yönde de ek veri iletemedi. Ani aktarım en çok 32 KiB veya bir saniyelik hak. Bu bir hat hızı ölçümü değildir.
- `go test ./setting/operation_setting ./controller ./service -run 'TestSandbox(Bandwidth|Download|Upload|Rejects)' -count=1 -timeout=45s` PASS. `GOOS=linux CGO_ENABLED=0 go test -c -o r42-current.test ./service` ve WSL2 `r42-current.test -test.run='^TestSandbox(Bandwidth|Upload|Download|ExecutesBasicCodeInsideIsolation)' -test.v -test.timeout=30s`: dört bütçe testi ve bubblewrap içinde JS, Python ve shell PASS. `gofmt -l` boş, `git diff --check` PASS.
- `bun run test sandbox-bandwidth --maxWorkers=1 --testTimeout=20000` doğrudan çalıştırmada 2 dosya/11 PASS (önceki PowerShell stderr pipeline çıkışı 1). `bun run typecheck`, üç dosyada `oxlint --no-ignore -c .oxlintrc.json`, `bun run build` (64220.6 kB) PASS. Standart birim simgeleri ve mevcut sekiz dilde etiketler kullanıldı.

### Dilim 37 — R43 video sonucunu kalıcı saklama

- R42 `21ea684f4d795bd5d6ee88483b448b9bd9da95fa` uzak main ile eşit. İlk testlerde tam kota ile `/v1/videos` 403 yerine 200 ve bir sağlayıcı çağrısı üretti. Studio optimizer'a kadar ilerledi (fixture grup düzeltmesi sonrası 400). Saklama beklemesi üretim slotunu tutuyordu. Bu üç regresyon düzeltildi. Aepi video ön kontrolü danışma amaçlıdır; kesin sınır, yönetici istisnası ve son dosya boyutu üzerinden kullanıcı kilidiyle kayıt anında uygulanır.
- Sağlayıcı sonucu ile indirme arasına görev satırında şifreli kaynak ve dört dakikalık süreli sahiplik eklendi. En çok üç deneme; 429 Retry-After göreve yazılır. Aynı üretim yeniden gönderilmez. `.part` yayınlanmaz; rename sonrası DB geri alırsa tam dosya tekrar indirilmeksizin kaydedilebilir. Görev başarısı, asset ve model penceresi aynı transaction'da. Saklama hatasında yayın yok; görev kimliği ve anlaşılır hata kalır. Eksik kanal doğrudan indirmeye düşmez. Studio, OpenAI ve Aepi yolları, eski hata yanıtları ve iade sınandı.
- `go test ./controller ./relay ./model ./service ./router ./relay/channel/task/aepi -run 'TestVideoStorage|TestStudio|TestPlaygroundVideo|TestGetStudioItems|TestStoreVideo|Test.*VideoTask|Test.*TaskPoll|Test.*VideoPoll|Test.*Aepi|TestDiscordMedia|TestModelWindow|Test.*TaskRefund|Test.*BatchProvider|TestConvertToOpenAIVideo' -count=2 -timeout=120s`: altı paket PASS; `go build ./...`, `git diff --check` PASS. Windows Go 1.27.0, SQLite ve yerel HTTP. `GOOS=linux CGO_ENABLED=0 go test -c -o dec13-r43-service.test ./service`, WSL2 `dec13-r43-service.test -test.run=^TestVideoStorage -test.timeout=60s` doğrudan PASS (14 test; ilk PowerShell parametre ve filtre sorunlarından sonra). Yeni süreç, eski worker, yarım dosya, DB rollback, son anda kota ve tek iade dahil.
- `bun run test storage-quota.test.tsx generation-recovery.test.tsx video-task-utils.test.ts --maxWorkers=2 --testTimeout=20000`: 3 dosya/18 PASS. `bun run typecheck`, `bun run build`, beş dosyada oxfmt check PASS; oxlint 0 hata, Studio index'te mevcut altı uyarı. Sekiz dildeki kota uyarısı kullanılıyor.
- Restart için aynı `CRYPTO_SECRET` (veya sabit `SESSION_SECRET`), DB ve video dizini gerekir. Üretimden URL veya anahtar olmadan görev satır numarası, zaman, `attempt/stage/upstream_status/bytes/elapsed_ms`, disk/mount ve DB hata sınıfı eşleştirilmeli. Canlı olay, ücretli sağlayıcı, makineler arası dosya paylaşımı, güç kesintisi ve bu dilimin MySQL/PostgreSQL çalışması doğrulanmadı.

### Dilim 38 — R44 Playground execute_code

- R43 `3b9fba3b39376ceedc0cf96fdac8bc6815c75586` uzak main ile eşit. 13–14 Aralık: Windows ve WSL2'de geçerli `router/testdata/playground_execute.json` ile yönetici kapatması, yazılamayan çalışma alanı ve dolu kota aynı 400'ü verdi. Gerçek `SetApiRouter` + kullanıcı oturumu + SQLite + `/api/playground/execute`. Ayrı React testinde SSE ve HTTP taşıması taklit, şema → araç çağrısı → gerçek API fonksiyonunun gövdesi aynı JSON ile karşılaştırıldı. İlk mock auth başlıklarını bozdu; yalnız POST taklidiyle 400/413 Axios metni ve filtrelenmemiş hata yeniden üretildi.
- Artık hatalı JSON 400, kapalı 403, kota 413, altyapı/kapasite 503. `error.code` ile birlikte eski `success/message` var. Worker stderr/dizin ayrıntıları gönderilmez. Araç kartı sekiz dilde sabit anahtar kullanır. Hatalı argüman modele dönebilir; diğer sandbox engellerinde (429 dahil) yeni otomatik tur başlamaz. Windows'ta izolasyon yokken 503; zorunlu Linux modunda 200, `bwrap`, exit 0 ve `42` doğrulandı.
- `go test ./router ./controller ./service -run 'TestPlaygroundExecuteRoute|TestExecutePlaygroundCode|TestSandboxRejects|TestWorkspaceCopy' -count=1 -timeout=60s`, `go build ./...`, `git diff --check` PASS. PowerShell 5.1 `Start-Process -Environment` desteklemedi; Python subprocess ortamıyla `GOOS=linux CGO_ENABLED=0 go test -c -o dec13-r44-fixed.test ./router`, WSL2 router dizininde `REQUIRE_SANDBOX_WORKER=1 dec13-r44-fixed.test -test.run=^TestPlaygroundExecuteRoute$ -test.timeout=40s -test.v` PASS.
- `bun run test tool-stream-order use-stream-request video-submission --maxWorkers=2 --testTimeout=20000` 3 dosya/19 PASS; curly lint düzeltmesi sonrası `bun run test tool-stream-order --maxWorkers=1 --testTimeout=20000` 8 PASS. `bun run typecheck`, dört dosyada oxlint --no-ignore ve oxfmt --check, sekiz JSON'da beşer yeni anahtar, `bun run build` (64227.2 kB) PASS. Canlı model/üretim isteği yok; olay eşlemesi için yalnız sürüm, zaman, HTTP durum ve hata kodu gerekir.

### Dilim 39 — R45 Linux işçi sınırı

- R44 `c5fa905455a0611f707a51598f4ca6e1880bf0bb` uzak main ile eşit. WSL2, UID/GID 1000, bubblewrap 0.12.0. İlk `TestIsolatedWorker/guest` FAIL: misafir UID sıfır değildi. Yeni zorunlu userns, root olmayan servis hesabını misafirde 0'a eşler. İç içe userns nedeniyle anlık üst eşleme `0 0 1`; test ayrıca servis hesabının kopyaladığı dosya sahipliğini ve ayrı namespace'leri kontrol eder. Yeni sınırda shell `2` yerine `$((1 + 1))` yazdı: içeride ikinci bwrap kontrolü başarısız olunca sanal yorumlayıcıya geçiyordu. Worker artık mevcut izole ortamda shell çalıştırır. Dışarıda izolasyon yoksa 503.
- `GOOS=linux CGO_ENABLED=0 go test -c -o r45-final.test ./service` ve aynı şekilde `r45-final-router.test ./router`. WSL2 `PLAYGROUND_SANDBOX_INTEGRATION=1 r45-final.test -test.run='^Test(IsolatedWorker|SandboxExecutesBasicCodeInsideIsolation|SandboxRejectsEveryRuntimeWithoutOSIsolation|SandboxPublicHTTPFetchUsesCheckedBroker|SandboxPythonPublicHTTPSUsesCheckedProxy)$' -test.timeout=80s -test.v` ve router dizininde `REQUIRE_SANDBOX_WORKER=1 r45-final-router.test -test.run=^TestPlaygroundExecuteRoute$ -test.timeout=40s -test.v`: PASS, SKIP yok. JS ve Python `https://example.com` 200. İki ayrı geçici workspace, capability yokluğu, özel ağ reddi, süreç ortamı, çıktı sınırı ve dokuz dil için izolasyonsuz ret doğrulandı.
- Windows Go 1.27.0 `go test ./router ./service ./controller -run 'TestPlaygroundExecuteRoute|TestExecutePlaygroundCode|TestSandboxRejects|TestWorkspaceCopy|TestSandboxBandwidth' -count=1 -timeout=60s`, `go build ./...`, `gofmt -l` (boş), `git diff --check` PASS. Worker'a yalnız açık girdiler ve sınırlar aktarılır. Broker dizini salt okunur. `docs/playground-isolation.md`: paylaşılan çekirdek ve kaynak sınırları, ayrı Firecracker tasarımı. Bu hesapta KVM yazma izni ve firecracker/jailer yok. MicroVM kurulmadı; production Docker, eşzamanlı tenant ayrımı, site public IP engeli ve alt süreçlerin toplam kaynakları doğrulanmadı.

### Dilim 40 — R46 model son eki açıklamaları

- R45 `e2b66ff59faa764dbe03e03afdcec5a8d4d45849` uzak main ile eşit. 14 Aralık: `bun run test model-tag-editor model-tag-locales localized-text --maxWorkers=2 --testTimeout=20000` önce iki FAIL: Türkçe taslak İngilizceye taşınıyordu ve sayısal eski açıklamada `fallback.trim` paneli çökertiyordu. Mevcut sıralı çözümleyici korundu, eski değerler string filtresinden geçirildi. Dil seçiminde odak ve `aria-pressed`, boş çeviriler, geçersiz orijinal, etkin dile dönüş doğrulandı. Ayar ve görünürlük tek istekte kaydolur; `success:false` taslağı silmez, başarılı kayıt status önbelleğini yeniler.
- Aynı komut son halinde 3 dosya/5 PASS. `bun run typecheck`, beş dosyada `bunx --no-install oxlint --no-ignore -c .oxlintrc.json` (ilk prefer-spread hatası düzeltildi), `bunx --no-install oxfmt --check`, `bun run build` (64227.3 kB) PASS. `go test ./controller -run '^TestConsoleContentModelTag' -count=1 -timeout=40s`, `gofmt -l controller/console_content_test.go` (boş) ve `git diff --check` PASS. Windows, jsdom/ağ taklidi ve ayrı Gin bulk handler → SQLite → `/api/status?lang=ja`; production tarayıcısı denenmedi.

### Dilim 41 — R47 konsol içeriği ve bildirimler

- R46 `19d3328947fc5c7ba83cccb83d403c1a48474601` uzak main ile eşit. 14 Aralık: `bun run test src/features/system-settings/content/__tests__/translations.test.tsx --maxWorkers=1 --testTimeout=20000` turunda 7 FAIL: üç anahtarın erişilebilir ismi yoktu, renk İngilizce kaldı, üç panelde kayıt sürerken satır düzenlenebiliyordu. Anahtarlar etiketleriyle ilişkilendirildi, renk ve türler çevrildi, yazma bitene kadar çakışan işlemler kapatıldı. Başarısız kayıtta taslak ve önceki görünürlük korunur; başarılı kayıtta ilgili `status`/`notice` sorgusu yenilenir.
- Editörlerde en/tr/zh/zh-TW/fr/ja/ru/vi, yönetici önizlemesi ve kullanıcı ekranlarında alan başına etkin dil → İngilizce → orijinal → başka dolu dil. API adresi çevrilmez. Sunucu, alınmış ayar kopyasındaki duyuruları istemci ilk 20'yi seçmeden önce tarihe göre sıralar. Eski kimliksiz duyuruda çeviri için geçici satır anahtarı veya varsayılan tür yazılmaz. Dil geçişi okundu durumunu korur; kayıtlı bildirim içeriği veya çevirileri değişirse bildirim imzası yenilenir.
- `bun run test src/features/system-settings/content notice-translations content-locales notification-locales notification-content model-tag-locales localized-text --maxWorkers=2 --testTimeout=20000` 8 dosya/22 PASS. Sekiz dilin zaman çizelgesi ve duyuru kaydı, EN/TR panel geçişi, klavye, ret ve tekrar deneme React/jsdom + ağ taklidiyle sınandı. ES2022 testindeki `Promise.withResolvers` ve ilk `time.ts` dosya kilidi giderildikten sonra `bun run typecheck`, 11 dosyada `bunx --no-install oxfmt --check` ve `bunx --no-install oxlint --no-ignore -c .oxlintrc.json`, `bun run build` (64230.2 kB) PASS. Canlı tarayıcı + sunucu turu yapılmadı.
- `go test ./controller ./setting/console_setting -run 'TestConsoleContent|TestContentTranslations|TestNotice|TestStatusDoesNotBlock|TestGetStatus' -count=1 -timeout=60s` Windows PASS (iki dış DB SKIP). `GOOS=linux CGO_ENABLED=0 go test -c -o r47-controller.test ./controller`, WSL2'de geçici `r47-check.py` ile özel socket'lerde `TEST_MYSQL_DSN` ve `TEST_POSTGRES_DSN` tanımlanarak `r47-controller.test -test.run=^TestConsoleContent -test.v -test.timeout=60s`: SQLite, MySQL ve PostgreSQL PASS, SKIP yok. Gin tekli/toplu PUT, geçersiz çeviride ret, DB okuması ve GET `/api/notice` ile `/api/status?lang=tr` kontrol edildi. Geçici sunucular kapatıldı. `go build ./...`, `gofmt -l` (boş), `git diff --check` PASS.

### Dilim 42 — R48 status, veritabanı havuzu ve ağ beklemesi

- R47 `2dfbc0fc967e37423d7b24ac08b2d68cd6d783c5` önceki uzak main kontrolünde eşitti; bu turdaki ilk `git ls-remote origin refs/heads/main` bağlantı hatası verdi. `ee74f9d` içinde zaten var olan `GetStatus` kilit düzeltmesi ve `docs/hang-investigation.md` tekrar incelendi.
- `go test ./controller -run '^TestStatus(Releases|Bounds)' -count=1 -timeout=30s` önce FAIL: tek SQLite bağlantısı doluyken bağlantısını kapatan istemcinin iki handler'ı da bekledi, `/api/status/test` bağlantı geri verilince 200 döndü. Kur sorgusunda iptal iki sağlayıcıya da ulaşmadı. `go test ./service -run '^TestExchangeRate' -count=1 -timeout=30s` önce 429 sonrasında bir yerine dört çağrı, yavaş yenilemede bir yerine iki çağrı; `^TestExchangeRateFallbackSharesDeadline` sanal saatte 8 ve 9. saniye olarak iki bitiş zamanı verdi.
- Status kur ve SQL gruplarına ayrı ikişer saniye ayırıyor; seçenek kilidi altında sadece yerel kopya alınıyor. Abonelik ve BYOG sorguları aynı iptal edilebilir SQL bütçesini kullanıyor. Yönetici sağlık denetimi aynı havuzda tek `PingContext` yapıyor, diğer bekleyenler bağımsız ayrılabiliyor. Başarı 10 saniye saklanıyor. Kur servisi tek yenileme yapıyor, önbellek kopyasını kullanıyor, kaynaklar arasında ortak 8 s süre ve 256 KiB sınırı var. 429 sonrasında diğer kaynağa geçmiyor; manuel yenileme de bekliyor. Bekleme süreç içi. Bu süreler middleware veya tüm sistem yanıt garantisi değil.
- Windows Go 1.27.0: `go test ./controller ./model ./service -run '^TestStatus(Releases|Bounds|DoesNotBlock|AfterRate)|^TestPingDB|^TestExchangeRate|^TestWave6PublicSubscription|^TestConsoleContent|^TestGetStatus|^TestRetryAfterCooldown' -count=2 -timeout=60s` üç paket PASS (dış DB'ler tanımsız). `gofmt -l` boş, `go build ./...`, `git diff --check` PASS.
- `GOOS=linux CGO_ENABLED=0 go test -c -o r48-controller.test ./controller`; WSL2 `r48-check.py` içinde geçici özel socket'lerde `r48-controller.test -test.run='^Test(ConsoleContent|StatusAfterRate|StatusBounds|StatusReleases|StatusDoesNotBlock)' -test.v -test.timeout=60s`: PASS, SKIP yok. Taklit kur timeout hatasından sonra yapılandırılmış EUR, etkin abonelik ve BYOG SQLite/MySQL/PostgreSQL'de doğrulandı. Havuz iptali SQLite'ta, ağ bekleyişi taklit transport ile sınandı. Geçici DB sunucuları kapandı. Gerçek production olayına ait ölçüm bulunmuyor.

### Dilim 43 — R48 Linux olay kaydı

- Dilim 42 `cec9b1752744454f3487bf0768a469018d7fe566` için `git push origin main` başarılı, `git ls-remote origin refs/heads/main` eşit. Olay anında HTTP yanıtı alınamasa bile işletmen ölçüm isteyebilir. `main.go` kaynakları açtıktan sonra yalnız `STALL_CAPTURE_DIR` tanımlıysa işleyiciyi başlatır. Linux, servis hesabına ait mutlak 0700 dizin ve SIGUSR1 gerekir. Yeni HTTP portu yok. `docs/hang-investigation.md` kurulum, örnek aralığı, saklama ve yorumlama sınırlarını açıklar.
- `GOOS=linux CGO_ENABLED=0 go test -c -o r48-capture.test ./service` önce `undefined: StartStallCapture` ile FAIL. Uygulama sonrası aynı derleme ve WSL2 `r48-capture.test -test.run='^Test(StallCapture|ExchangeRate)' -test.v -test.timeout=30s`: 5 PASS, SKIP yok. 0750 dizin reddedildi. Seçenek yazma kilidi alınmış ve SQLite tek bağlantısı kullanımdayken gerçek SIGUSR1, atomik rename ve 0600 JSON doğrulandı. Örnek tek ortak havuz, bir bekleme, `database/sql.(*DB).conn`, zaman ve heap bilgisi içerdi; deneme ortam değeri, kaynak satırı ve adres görmedi.
- En az beş saniye ara, süreç başına dört dosya; en çok 64 grup × 32 fonksiyon, 4096 goroutine üzerinde stack atlanır. Eski süreç dosyaları operatörün saklama politikasına tabidir. Windows ve `GOOS=linux CGO_ENABLED=0` ile `go build ./...` PASS, `gofmt -l` boş. Bu dilim üretim sunucusuna dağıtım veya olay teşhisi değildir.

### Dilim 44 — R07 ortak video önizlemeleri ve tam ekran

- R48 `ef9851dc524ad6feb0b59eb3b2fa34b5278e62da` için `git rev-parse HEAD origin/main` ve `git ls-remote origin refs/heads/main` eşit. 14 Aralık, Windows. Dilim 2'deki boyutlandırma, `web/src` içindeki tüm görünür video çağıranlarına uygulandı. Blogdaki `<video>` eşleşmeleri Markdown ayrıştırıcısında. Playground `captureStreamFrame` içindeki `document.createElement('video')` DOM'a eklenmeyen, tek kareyi özgün çözünürlükte canvas'a alan yardımcıdır.
- `VideoJsPlayer` görüntü oranı için tarayıcının `loadedmetadata` ve `resize` ölçüsünü kullanır. Geç gelen sunucu ölçüsü görüntüyü döndüremez. Kaynak değişince önceki ölçü sıfırlanır. Oynatıcı önce alana oranı koruyarak sığar; kontrol yüzeyi gerekirse mevcut alanı aşmadan 128×72'ye kadar genişler. Video ortada `object-fit: contain` ile kalır. Bu değer küçük kutuyu büyüten zorunlu bir alt sınır değildir.
- Studio geçmişi, sahne, ayrıntı ve referanslar; blog, destek ekleri, Playground mesajı ve kamerası; BYOG kamera/ekran; dosya görüntüleme, yükleme, URL ve yönetici videosu; HF ve notebook test sonuçları kontrol edildi. `controls={false}` küçük resim ve canlı akışta iç içe düğme üretmez. Doğrudan önizlemeler ve blob/data kaynakları sunucuya ölçüm isteği göndermez. BYOG izin beklerken pencere kapatılırsa sonradan gelen akış da durur. Geçmişten seçim Studio'yu yukarı kaydırır; video sahnesinde yazma alanı ve üst düğmeler görüntüyü örtmez.
- Chromium'da 320×240 ekran, 48 px duyuru ve 360×640 WebM ile `longadmin` ve `tightfiles` iki kez FAIL. Sabit üst bilgi ve taşan model adı yönetici videosunu 11,19 px, dosya penceresindeki iç kaydırma ve sabit alt düğmeler videoyu 0,79 px yüksekliğe düşürdü. Model adı artık satıra sığar ve üst bilgi kendi içinde kayar. Dosya penceresinde kaydırma dış pencereye ait. İki pencere de kontrol yüksekliğini koruyor. `bun run test file-video admin-video-preview --maxWorkers=2 --testTimeout=20000`: önce iki regresyon FAIL, sonra 2 dosya / 4 PASS. Testte başlık için tam boşluk varsayımı yerine kullanıcı adı ve model metni ayrı doğrulandı.
- `web/` altında `bun "$env:TEMP\opencode\r07-build.ts"` ve `python "$env:TEMP\opencode\r07-browser.py" headed player tiny ribbon compact short ticket files upload download admin scan camera studio longadmin tightfiles framed reference`: PASS, çıkış 0, sayfa hatası yok. Birleşik koşumda önce açılış animasyonu sırasında 71,98 px okundu; ayrıca seçimden sonra geçmiş düğmesinin adı değişiyordu. Son ölçüm animasyon bitimini bekledi ve açık sahnede `History` düğmesini kullandı. Geçici Playwright düzeneği gerçek React bileşenlerini ve derlenmiş CSS'i kullanır; API yanıtları yerel, kamera ve ekran akışları `canvas.captureStream` ile temsil edildi.
- FFmpeg test deseniyle 360×640, 640×360, 960×60 ve 60×960 WebM; 460×260, 128×90, 84×45 kutu ve 600 px serbest genişlikte merkez, en büyük sığan ölçek ve taşma ölçüldü. 460×260'ta portre 146,25×260, yatay 460×258,75. Oynat ve tam ekran düğmeleriyle giriş; tam ekranda kaynak ve ekran değişimleri 820×640 → 340×520 → 520×300; çıkışta 310×165 kutuya dönüş geçti. 320×240'ta her iki sorunlu pencere 128×72 ve yatay taşmasız. 320×300'de 48 px başlık altında sahne y=124,8–289,8; iç içe referans önizlemesi 128×206. Geçmiş ve URL formunda gerektiğinde pencere kaydırılarak video bütünüyle görünür. Fiziksel kamera, Safari/iOS, tüm codec'ler ve canlı dağıtım denenmedi.
- `bun run typecheck`, `bunx --no-install oxfmt --check` (28 dosya), `bun run build` (toplam 64231,2 kB, gzip 18562,9 kB), `git diff --cached --check` PASS. Değişen dosya listesiyle `bunx --no-install oxlint --no-ignore -c .oxlintrc.json` çıkış 0, 33 uyarı, hata yok. Biçimlendirme özellikle BYOG ve dosya yönetimindeki eski satırları da düzenledi.
- `bun run test src/features/studio src/features/playground src/features/blog src/features/tickets src/features/byog src/features/models file-video admin-video-preview --maxWorkers=2 --testTimeout=20000`: son düzeltme sonrası 58 dosya / 302 test PASS. jsdom beş kez `Window's scrollTo()` uygulanmadığını bildirdi; kaydırma davranışı ayrıca Chromium'da ölçüldü.

### Dilim 45 — R49 sonuç ve kanıt denetimi

- R07 için `git push origin main` başarılı. `git rev-parse HEAD origin/main` ve `git ls-remote origin refs/heads/main` aynı değeri verdi: `2f38b39885b493c17ee9c40a6fbb31cc98e55289`. `git status -sb -uall` temizdi. Son Chromium tekrarında çıkış 0, sayfa hatası 0.
- `git log --reverse --format='%h %s' ee74f9d..2f38b39` sırasındaki 44 commit, yukarıdaki 1–44 numaralı dilimlere sırayla karşılık geliyor. `git diff --check ee74f9d..2f38b39` geçti. Bu aralığın ardından gelen R49 yalnız raporları günceller; son ref, gönderimden sonra ayrıca karşılaştırılır.
- `python -X utf8 -` ile iki Markdown dosyasını karşılaştıran yerel denetim: önce yalnız R49'un doğrulama başlığı ve son commit'in kaydı eksikti. Güncellemeden sonra 49 benzersiz kimlik, 45 sıralı dilim, eski 30 maddenin tümü, önceki 44 commit, durum sayıları ve altı engelin eşleşmesi doğrulandı. Bağlantı kontrolü önce harici bir `README.md` adresini yerel dosya saydı; yalnız depo içi dosya ve başlıklara uygulandığında geçti. `git diff --check` geçti.
- Son web koşumu **58 dosyada 302 test** (Dilim 44). Önceki koşumların sayıları ortak testler içerdiği için toplanmadı. Proje geneli lint hataları (Dilim 1), filtresiz controller paketindeki zaman aşımı (Dilim 5) ve atlanan Linux renderer testi (Dilim 13) tüm testlerin geçtiği şeklinde yorumlanamaz. WSL2'de üç veritabanı yalnız Dilim 35, 41 ve 42'de belirtilen senaryolarda birlikte denendi.

#### Eski raporla karşılaştırma

[8 Aralık kaydı](IMPLEMENTATION-PLAN-2026-12-08.md) tarihsel sürümdür. Özellikle 1'deki CAPTCHA paneli ve 13'teki çerçeveli indirme düğmesi yeni isteğe aykırıydı. 6'daki oran hesabı tüm önizlemeleri, 11'deki çevrimdışı örnek dış API testini, 14'teki formu doldurma ise onayla üretimi kapsamıyordu. 18'deki araştırma yeni IP altyapısı sağlamadı. 26'daki yerel saklama düzeltmesi canlı hatanın nedenini göstermedi.

| Eski madde | Güncel kimlikler | Doğrulama dilimleri |
| --- | --- | --- |
| 1 | R03 | 1 |
| 2 | R36 | 28 |
| 3 | R37 | 29 |
| 4 | R04 | 1 |
| 5 | R05, R06 | 4 |
| 6 | R07 | 2, 44 |
| 7 | R08, R09, R10, R11 | 6–8 |
| 8 | R14 | 11 |
| 9 | R12 | 9 |
| 10 | R13 | 10 |
| 11 | R15 | 12 |
| 12 | R16 | 13 |
| 13 | R18 | 1 |
| 14 | R19, R20, R21, R22 | 3, 15, 44 |
| 15 | R23 | 16 |
| 16 | R24 | 16 |
| 17 | R25, R26, R27, R28 | 17–20 |
| 18 | R29, R30 | 21, 24 |
| 19 | R31 | 22–23 |
| 20 | R32 | 25 |
| 21 | R33 | 16 |
| 22 | R34 | 26 |
| 23 | R35 | 27 |
| 24 | R41 | 32 |
| 25 | R42 | 36 |
| 26 | R43 | 37 |
| 27 | R44, R45 | 38–39 |
| 28 | R46 | 40 |
| 29 | R47 | 41 |
| 30 | R48 | 42–43 |
| Ek: kayıt ve e-posta | R01, R02 | 5 |
| Ek: ortak arama | R17 | 14 |
| Ek: model limitleri | R38, R39 | 30, 33–35 |
| Ek: Discord üyeliği | R40 | 31 |
| Ek: sonuç raporu | R49 | 45 |

## Devam kaydı

**39 VERIFIED_LOCAL, 4 IN_PROGRESS, 5 BLOCKED, 1 NOT_SUPPORTED.** R29–R32 genişletilmiş istek için yeniden açık; güncel kısmi teslim ve kalan işler Dilim 51 WIP'te. Yeni kanıt geldiğinde ilgili satırı ve doğrulama kaydını birlikte güncelle. Aşağıdaki beş production engeli sürüyor:

| ID | Devam için gereken bilgi veya çalışma |
| --- | --- |
| R05 | Canlı filigran dizininde çalışan hesabın UID/GID'si, bağlanan birimin yazma durumu ve ACL bilgisi; hedefli onarımdan sonra aynı hesapla yükleme ve kayıt. [Depolama notu](docs/watermark-storage.md) |
| R16 | Ayrılmış Linux Docker sunucusunda gerçek JS sayfası, CPU/RAM/PID sınırları, bellek tükenmesi, zaman aşımı, ağ çıkışı ve konteyner temizliği. [Renderer testi](tools/webpage-renderer/README.md) |
| R43 | Aynı olayın görev kimliği, zamanı, denemesi, aşaması, sağlayıcı durumu, bayt/süre ve disk/DB hata sınıfı. İmzalı URL veya anahtar gerekmez. |
| R45 | Hedef ortamda host, ana site ve eşzamanlı kullanıcı ayrımı, toplam kaynak ve ağ çıkışı sınırlarının ölçümü. MicroVM yalnız tasarım aşamasında. [İzolasyon notu](docs/playground-isolation.md) |
| R48 | Donma sırasında yeniden başlatmadan önce iki zamanlı çağrı yığını, DB havuzu ve beklemeleri, cgroup/OOM ve kaynak ölçümleri ile istek zamanlarının karşılaştırılması. [Olay kılavuzu](docs/hang-investigation.md) |

R02 için keyfi Gmail kutusunu sessizce ve kesin doğrulayan destekli API bulunmuyor. R29/R30'un önceki liste-alımı kapsamı doğrulanmış olsa da yeni kanal-hedefi doğrulama/tünel/24-IP kabulü tamamlanmadı; R29–R32 bu nedenle açık. R44'te yerel hata sınıflandırması doğrulandı; bildirilen canlı 400'ü eşlemek için sürüm, zaman ve hata kodu eksik.

## 2026-12-18 devam kaydı — R01, R05, binding deletion

- R01: `public_auth_setting` DB-backed yapılandırması eklendi. Global e-posta
  istekleri, e-posta IP bütçesi, kayıt global/IP bütçeleri, alıcı cooldown/günlük
  bütçesi ve e-posta doğrulama burst/günlük limitlerinin her birinde ayrı enable
  anahtarı ve sayı alanı var. Mevcut üç env değişkeni ilk kurulum varsayılanına
  taşındı; DB ayarı kaydedildiğinde UI değeri çalışma zamanı kaynağıdır. Boş
  sayaç kümesi hiçbir Redis anahtarı tüketmez. Sınırlı eşzamanlı işlem koruması
  bilerek kapatılamaz; kullanıcı tarafından istenen sayaç kapatma, tüm abuse
  korumasını ve kaynak sınırını ortadan kaldırmıyor. Option girişinde boolean,
  limit ve zaman penceresi doğrulaması var.
- R01 UI: Auth → Bot Protection altında limitler ve verification window alanı;
  tek bulk save, durum ve eşik değerleri birlikte yazılır. Test, bir limiti
  kapatıp sayıyı değiştirmenin aynı kayıtta gönderildiğini doğruluyor.
- R01/R05 doğrulama (Windows, 2026-12-18): `go test ./... -count=1` PASS;
  `go build ./...` PASS; `cd relaykit && go build ./...` PASS; `bun run typecheck`
  PASS; `bun run build` PASS; ilgili UI testi 1/1 PASS; `oxlint` değişen TS/TSX
  dosyalarında sıfır hata; `git diff --check` PASS. İlk paralel tam Go test
  denemesi frontend build'in `web/dist` temizleme/yazma penceresiyle çakıştı ve
  ayrıca env tabanlı iki test yeni DB config'ini kullanmadığı için FAIL oldu.
  Testler konfigürasyon alanlarına geçirildi; build tamamlandıktan sonra tam
  `go test ./... -count=1` PASS olarak tekrarlandı.
- Frontend tam test denemesi: `bun run test --maxWorkers=1` 300 saniyede
  zaman aşımına uğradı; bu sırada `operations/__tests__/media-model-rules.test.tsx`
  dosyasında 5 testten 2'si FAIL görünüyordu. Dosya tek başına
  `bun run test src/features/system-settings/operations/__tests__/media-model-rules.test.tsx
  --maxWorkers=1 --testTimeout=20000` ile tekrar çalıştırıldı: 5/5 PASS. Bu,
  suite sırasındaki geçici hata olabilir; tam suite yine de 300 saniyede
  tamamlanmadığından genel frontend testleri PASS sayılamaz. Yeni R01 UI testi
  tek başına 1/1 PASS.
- i18n: tüm kaynak anahtarları `static-keys.ts` ve sekiz locale dosyasına eklendi
  ve çevrildi; `bun run i18n:sync` missingCount=0 raporladı. Her non-English
  locale'de sync taramasının raporladığı tek untranslated cümle, bu dilimden
  bağımsız mevcut canlı-destek cümlesidir. Bu sadece yeni R01 UI metinlerinin
  i18n dilimidir; kullanıcının istediği geniş Playground/Studio i18n sweep'i
  henüz yapılmadı.
- Binding deletion: built-in UI key'i (`discord_id`, `github_id` vb.) API'nin
  kabul ettiği binding türüne (`discord`, `github` vb.) eşlendi; custom OAuth
  ayrı admin endpoint'ini kullanmaya devam ediyor. Derleme/typecheck/lint var,
  fakat bu kullanıcı akışı için ayrı React etkileşim testi henüz eklenmedi.
- R05/storage: `docs/watermark-storage.md` describes container UID/GID and
  generic bind-mount diagnosis. Application code contains no deployment- or
  host-path-specific branch. Actual mount flags, ACL/SELinux/disk state and a
  live upload must still be checked on the target host; production cause is
  not established by local tests.
- Bu devam dilimi commit/push edilmedi. Geniş Aralık 18 isteğinin diğer
  bağımsız UI/backend maddeleri, untranslated dil değerleri ve gerçek-host
  kanıtları açık kalıyor; bu dilim tüm isteğin tamamlandığı anlamına gelmiyor.


## 2026-12-18 continuation - JSON guide, sandbox wording and separate exemption scopes

- Playground and Studio settings now show an expandable JSON Mode guide covering model fields, media capabilities, prompt and reference limits, conditional rules, optimizer, Discord gate, bubblewrap OS isolation, resource limits and safe editing. A copyable JSON example is included and clipboard failure reports an error.
- Model cards use catalog display_name when available and fall back to the model ID. Sandbox text now describes the actual bubblewrap/Linux OS-isolated worker, non-root execution, dropped capabilities, checked egress and resource limits rather than Wazero.
- Keyword-filter exemptions are separate from model-moderation exemptions. SensitiveExemptModels/Groups/Users bypass only the keyword filter; ModerationExempt* bypass only classifier moderation. The relay calls both scopes independently.
- Verification: targeted Go tests PASS; sensitive-words UI test 11/11 PASS; frontend typecheck PASS; changed-file oxfmt and oxlint report no errors; i18n sync reports missingCount=0 for all eight locales.
- These changes are not committed or pushed yet. Relay/channel capability work, blog renderer, live support, hard delete, proxy limitations, production evidence and full-suite verification remain open.

- User detail now exposes a confirmed hard-delete action for archived/deleted accounts. It calls the existing admin DELETE endpoint and navigates to the user list only after success; complete mail/activity field coverage and a deleted-user row action remain open.
- Hard-delete regression initially failed: the deleted account was reported successful but remained in the database; a deleted root account was also accepted by direct controller invocation. `DeleteUser` now uses `GetUserProfileForAdmin` (unscoped, no password/token fields), preserving the existing role hierarchy check before calling `HardDeleteUserById`. New backend regression verifies archived user removal and archived-root preservation. The user list's deleted row no longer disappears: Details remains available, while permanent deletion appears only with `user:delete` and a strictly higher operator role. User detail has the same UI permission/role gate and confirms before deletion.
- Latest verification (Windows/SQLite): `go test ./controller -run 'TestAdminCan(ReadDeletedUserProfile|HardDeleteArchivedUserButCannotHardDeleteRoot)$' -count=1`, `go build ./...`, `git diff --check` PASS; UI deleted-row test 2/2 PASS; `bun run typecheck`, focused oxlint and oxfmt check PASS. Complete archived-account mail/activity coverage and a dedicated user-detail React test remain open.

- Hard-delete detail verification completed: added web/src/features/user-detail/__tests__/hard-delete.test.tsx covering archived-user action visibility, confirmation dialog, successful DELETE to /api/user/42, redirect to /users, and hidden action for missing permission or equal role. Focused UI tests are 4/4; bun run typecheck, focused oxlint/oxfmt, targeted Go regression, go build ./..., and git diff --check pass.
- Archived detail completeness remains partial by evidence, not code omission: GetUserDetail exposes the unscoped profile without password/access token, last-known IP, recent usage logs, active sessions, 2FA state, OAuth bindings, subscriptions, tickets, fine-tuning jobs, warnings, and rate-limit status. A repository search found no email-delivery log model or API, so mail history was not fabricated; a real mail-log source is still required to close that acceptance item.

- Relay rate-limit evidence: the provider-429 branch preserves 429 response semantics and the skip-retry option while returning a channel-aware message with normalized channel name and numeric ID, or ID only when unnamed. The serving attempt is stored in relayInfo.LastError and FallbackAttempt, so admin usage-log metadata retains model, channel and status even though cooldown still terminates fallback. Focused controller tests, go build ./..., and git diff --check PASS.

- Model pricing provider table: added web/src/features/pricing/lib/pricing-channels.ts and wired model details to remove only exact duplicate rows after normalized provider name + channel type and equal group/pricing/measurements. Same provider with different prices, groups, metrics or channel types remains visible. Focused Vitest covers duplicate removal and the three preservation boundaries; typecheck, formatting and focused lint pass with only pre-existing model-details warnings.

- Dilim 46 (18 Aralık devamı) — kanal yetenekleri: `setting.capabilities` altında `endpoint_mode` (`both`/`chat_only`/`responses_only`), `stream_only`, `agent_only`, `max_context_tokens` eklendi. `ChannelSettings.ValidateCapabilities` kaydetme öncesi enum ve 0..2^31-1 sınırını doğrular. Seçim yolu (`GetRandomSatisfiedChannelWithOptions`, `GetChannelWithOptions`, `GetSatisfiedChannelsWithOptions`), middleware affinity ve controller geri dönüşü yetenekleri uygular; `RetryParam.SelectionOptions` agent UA'sını ve `ContextKeyIsStream` değerini okur. Stream-only OpenAI uyumlu sohbet kanalı non-stream istemcide upstream `stream=true` ister; `OaiStreamToNonStreamHandler` SSE parçalarını (metin, reasoning, araç çağrıları, usage) tek `chat.completion` yanıtında birleştirir ve normal `OpenaiHandler` yolundan işler. Responses/Claude/Gemini non-stream istemciler stream-only kanaldan seçilmez. `max_context_tokens` aşımında başka uygun kanal yoksa 400 `invalid_request_error`, varsa diğer kanala geçiş yapılır. Kanal düzenleme UI'sı alanları kaydeder; kanal test popup'ı uyumsuz endpoint'leri filtreler ve stream-only kanalda akışı zorunlu/kilitli gösterir; backend test yolu da yeteneksiz endpointi reddeder. 14 yeni UI metni 8 locale'e eklendi, `i18n:sync` `missingCount=0`. Doğrulama: `go test ./model ./controller ./relay/channel/openai -run 'TestChannelCapabilit|TestIsAgentClient|TestChannelTestCapabilities|TestChannelRequiredContextTokens|TestOaiStreamToNonStream'` PASS; `go build ./...` ve `cd relaykit && GOWORK=off go build ./...` PASS; `bun run test src/features/channels` 9 dosya/24 test PASS; `bun run typecheck`, değişen dosyalarda `oxlint` 0 error, `oxfmt --check` PASS. Sınırlama: stream-only toplama yalnız OpenAI uyumlu sohbet adaptöründe; canlı sağlayıcı/agent UA matrisi üretimde doğrulanmadı.

## 2026-12-19 kapanış kaydı — Aralık 18 istek listesi

Ortam: Windows host, Go + SQLite, Bun/Node/Vitest; başlangıç HEAD `b0a7cfd`. Deployment compose dosyası değiştirilmedi; privileged, host-network, root çalıştırma, yeni mount/port veya compose değişikliği yapılmadı. 429 yanıtını aşmak için IP/kimlik döndürme yok; Retry-After/cooldown korunuyor. Gmail kutusu için SMTP/RCPT/enumerasyon yok. Sağlanan bind-mount YAML'indaki sırlar rapora/loga yazılmadı; rotasyon önerilir.

### İstek listesi — yapılanlar

- **R01 — bot koruması limitleri:** `public_auth_setting` DB tabanlı ayar; global mail istekleri, mail/IP, kayıt global/IP, alıcı cooldown/günlük, e-posta doğrulama burst/günlük limitlerinin her biri için ayrı enable anahtarı ve sayısal değer. Auth > Bot Protection altında tek kayıtla kaydedilen UI; env değerleri ilk kurulum varsayılanı. Kapatılamayan sabit in-flight eşzamanlılık güvenlik tavanı korunuyor. Backend ve UI regresyon testleri PASS.
- **R02 — Gmail kutusu varlığı:** `NOT_SUPPORTED`. Mail göndermeden keyfi Gmail adresini kesin doğrulayan destekli public API yok; resmi Google ID-token doğrulaması alternatifi korunuyor, SMTP/RCPT enumerasyonu eklenmedi.
- **R05 — filigran yükleme hatası:** `docs/watermark-storage.md` container UID/GID `10001:10001` ve genel bind-mount teşhisini açıklıyor; yalnız hedef alt dizin için okuma teşhisi/onarım komutları var. Compose değiştirilmedi; 0777/host-root workaround yok. Gerçek host mount/ACL/SELinux/disk kanıtı olmadan production kök nedeni `BLOCKED`.
- **Playground/Studio Sistem Ayarları i18n:** Bu dilimde eklenen tüm yeni metinler sekiz locale'e eklendi; ayrıca önceki eklemelerde `translation` dışında kalan 3 anahtar taşındı ve taramada çıkan 26 eksik anahtar (proxy-pool çıkışları, referans formatları, Studio, canlı destek, blog etkileşimli içerik, reklamlar, bot koruması) sekiz dile çevrildi. `static-keys.ts` 663 anahtarın tamamı `en.translation` içinde. `bun run i18n:sync`: sekiz locale için `missingCount=0`, `extrasCount=0`, `untranslatedCount=0`; `web/src` genelinde `t('...')` taramasında eksik anahtar 0.
- **JSON Mode kullanım kılavuzu:** Playground/Studio ayarlarında yalnız JSON mode açıkken görünen, bölümlere ayrılmış, kopyalanabilir JSON örneği olan detaylı rehber (`playground-json-guide.tsx`); model alanları, medya yetenekleri, referans/prompt limitleri, koşul kuralları, optimizer, Discord gate, bubblewrap OS izolasyonu, kaynak limitleri ve güvenli düzenleme akışı dahil; kopyalama hatası bildiriliyor; sekiz dilde.
- **Modele göre referans formatı:** `reference_file_limits.allowed_formats` backend doğrulaması; upload, frame, URL getirme, reuse, optimizer ve form kabul/doğrulama yollarında uygulanıyor; boş liste önceki desteklenen-format davranışını koruyor. Playground ayarlarında model başına format seçimi; frontend ve backend testleri PASS.
- **Blog API / Dosya Yöneticisi API popupları:** `HighlightedCode` ile renkli kod blokları, başıboş ``` fence davranışı düzeltildi, `interactive-html` / `api-tester` tag'leri ve bekleyen önizleme uyarısı olmadan doğrudan sandbox'lı credentialless iframe/CSP ile render; API test aracı; React testleri PASS.
- **R16 — ağır JS güvenli renderer:** 429 bekleme kontrolü ve Linux worker entegrasyon testi eklendi; Linux Docker servisi/gerçek host CPU-RAM-PID, süre aşımı, egress ve cleanup kanıtı olmadığı için `BLOCKED`.
- **Arama motorları + test butonu:** the configured SearXNG endpoint SearXNG entegrasyonu düzeltildi: varsayılan `engines=bing,yahoo`, `/search` URL normalizasyonu, yanıtsız motor hata mesajları, DuckDuckGo tarayıcı UA düzeltmesi; üç motor canlı doğrulandı. Ayarlardaki test butonu kaydedilmemiş draft ayarlarla ortak korumalı arama mantığını çalıştırıyor; kaydetme/fallback/istek limiti atlaması yok; UI + backend testleri PASS.
- **Studio referans/frame ve hata sınıflandırma:** Referans upload hatası sınıflandırıldı (`415` içerik, `413` boyut, `500` güvenli mesaj + `common.SysError` gerçek neden); upload/frame/URL aynı format ve MiB sınırlarını uyguluyor; düzenleme popup'ında referans ve ilk/son frame yükleme, kural motoru, karakter limiti ve gri arka plan/ikon renk düzeltmeleri mevcut; testler PASS.
- **Aepi video saklama:** Sonuç hattı yeniden denetlendi; `uploads/videos` için startup preflight eklendi, video storage loglarına güvenli `cause_class` eklendi ve `docs/video-storage-diagnostics.md` aşama/hata sınıfı teşhis kılavuzu yazıldı. Gerçek production volume/disk/DB kanıtı olmadan kök neden `BLOCKED` (R43).
- **Moderasyon:** Kelime filtresi muafiyetleri (`SensitiveExemptModels/Groups/Users`) ile model-tabanlı moderasyon muafiyetleri (`ModerationExemptModels/Groups/Users`) ayrı kapsamlar ve bağımsız UI seçicileri. `ModerationPassThroughEnabled` (varsayılan `true`) yalnız upstream/transport hatalarında isteği geçirir; kötü içerik verdict'i her zaman engellenir. Backend ve UI testleri PASS.
- **Seçici yükseklikleri:** Moderasyon/ayarlar sayfalarındaki seçiciler `min-h-8` ile standartlaştırıldı; testler güncellendi.
- **Discord Bot OAuth uyarısı:** OAuth kapalıyken Discord Bot ayarlarının en üstünde sarı uyarı kutusu; UI testi PASS.
- **Bağlı hesap kaldırma:** Profilde kullanıcı yalnız kendi bağlantısını `/api/user/bindings/:binding_type` ile kaldırıyor; admin `/api/user/:id/bindings/:binding_type` kullanıyor; `discord_id` → `discord` gibi tür eşlemesi, Discord kullanıcı adı temizleme ve custom OAuth unbind eklendi; "invalid binding type" düzeltildi. Backend + React testleri PASS.
- **R29 / R30 — dış proxy kaynakları:** R29 `NOT_SUPPORTED` (yetkili dış altyapı olmadan 24 bağımsız IP sağlanamaz; yeni tünel/liste eklenmedi). R30 `BLOCKED`: yönetici envanteri üzerinde saatlik kontrol, dedup, sınırlı eşzamanlılık ve gecikme/hız/kapasite sıralaması korunuyor; yetkili harici kaynak/sözleşme, dış yenileme, belleğe almadan yeniden atama ve çoklu süreç atomik dedup kanıtı bekleniyor.
- **Proxy havuzu — Psiphon / VPNGate:** `PsiphonRuntimeStatus.Exits` ile tünel başına farklı gözlenen çıkış IP'leri arka plan probe'uyla keşfediliyor; UI tablosu her exit IP'yi sırasıyla listeliyor. VPNGate watchdog bir slotu değiştirmek için art arda 2 başarısız probe bekliyor. Devre dışı kanal `PauseUnifiedTunnelForChannel` ile canlı tünelleri durduruyor, DB atamasını koruyor ve `channel_disabled` durumuyla rotalamadan çıkarılıyor. Unified tünel çağrıları transport hatalarında (timeout, reset, EOF, context canceled) 3 denemeye kadar tekrar deniyor; başarısız exit'ler raporlanıp sonraki denemeden çıkarılıyor. UI testleri dahil PASS.
- **Custom navigation ikonları:** Çözülmüş ikonların senkron önbelleği ile sayfa yenilemede geç yükleme/parlama düzeltildi; React testi PASS.
- **Canlı destek admin görünürlüğü:** Admin, kullanıcının yazma durumunu, yazdığı taslağı, bulunduğu sayfayı ve widget'ın açık/kapalı olduğunu WebSocket presence üzerinden görüyor; kullanıcı ve misafir presence API'leri eklendi; `live-support-widget` testleri 12/12 PASS.
- **Destek talebi yönetimi seçici konumu:** Durum seçici popup'ı `side='bottom'`, `align='start'`, `alignItemWithTrigger={false}` ile tetikleyicinin altında açılıyor; test PASS.
- **Model görünen adları / Agent Only etiketi:** `useSiteModelOptions` ve model kartları katalog `display_name` varsa onu, yoksa model ID'sini gösteriyor; Agent Only kanallarda model kartında `Agent Only` etiketi; test PASS.
- **İlk token timeout + Relay Fallback:** İlk token zaman aşımı Relay Fallback ayarlarına taşındı (`relay_fallback_setting.first_token_timeout_seconds`, varsayılan 10 sn, 0 = kapalı, 0-3600 doğrulaması); `FirstTokenTimeout()` yardımcısı ve stream scanner kullanıyor. Terminal istek hataları fallback zincirini durduruyor; upstream 400/429/cancelled hatalarında aynı model için kanal fallback'i devam ediyor. Controller fallback testleri PASS.
- **Rate limit / model kotaları UI:** Model kotası düzenleyicisi sadeleştirildi/düzenlendi; testler güncellendi.
- **Playground mesaj girintileri:** Markdown olmayan kullanıcı metni `whitespace-pre-wrap` ile boşlukları koruyor; Markdown list/vurgu render'ı korunuyor; test PASS.
- **Playground sandbox tool devamı:** `execute_code` hataları tool sonucu olarak `{error}` dönüp modele iletiliyor ve döngü devam ediyor; gate/pencere hataları ise duruyor; test PASS.
- **Silinen kullanıcılar:** Arşivlenmiş kullanıcı adları DB ID/zaman damgası içermeyen opak `_del_<12 rastgele alnum>` ile saklanıyor. Hard delete `GetUserProfileForAdmin` (unscoped, admin-safe), rol hiyerarşisi ve root koruması ile çalışıyor; kullanıcı listesinde ve detayda `user:delete` + kesin üst rol şartıyla onaylı "Kalıcı sil" aksiyonu var. Backend ve React testleri PASS. E-posta teslim logu modeli/API'si repoda bulunmadığı için mail geçmişi bölümü uydurulmadı; gerçek mail-log kaynağı hâlâ açık.
- **Rate-limit hata kanal bilgisi:** `providerRateLimitedError` kanal adını normalize edip ad + ID'yi mesaja ekliyor, 429 ve skip-retry semantiğini koruyor, denemeyi `FallbackAttempt` içine yazıyor; controller testleri PASS.
- **Model pricing provider tablosu:** `deduplicatePricingChannels` yalnız normalize sağlayıcı adı + kanal tipi + eşit grup/fiyat/ölçüm satırlarını tekilleştiriyor; farklı fiyat/grup/ölçüm/tip korunuyor; 3 Vitest vakası PASS.
- **Kanal yetenekleri / stream-only / agent-only:** `setting.capabilities` altında `endpoint_mode` (`both`/`chat_only`/`responses_only`), `stream_only`, `agent_only`, `max_context_tokens`; kaydetme zamanı doğrulaması; cache/DB seçimi, middleware affinity, controller retry döngüsü ve kanal test popup'ında uygulama. OpenAI uyumlu chat adaptöründe stream-only/Codex (tip 57) kanallar upstream'e stream isteği gönderip `OaiStreamToNonStreamHandler` ile tek `chat.completion` yanıtına topluyor; Responses/Claude/Gemini non-stream istekleri stream-only kanaldan seçilmiyor. Agent-only kanallar yalnız bilinen agent/CLI UA'larına açık; max context aşımında uygun kanal yoksa 400 `invalid_request_error`, varsa diğer kanala geçiş. UI alanları, test popup filtreleme/kilitli stream görünümü ve backend test reddi eklendi; backend/frontend testleri PASS.
- **Upstream istemci kimliği:** `relay/clientprofile/catalog.go` ~266 hazır profil (coding agent/CLI, SDK, masaüstü uygulama, tarayıcı) + custom JSON header desteği; yasak header doğrulaması; adaptör header'larından sonra, kanal header override'ından önce uygulanıyor; testler PASS. Canlı sağlayıcı/agent UA matrisi production'da doğrulanmadı.
- **BYOG stress verification:** `go test ./controller -run '^TestRealClients150ScenariosStress$' -count=10 -timeout 240s` PASS; `go test ./service/byog -count=1` PASS; concurrent request ID regression PASS.
- **Temizlik / güvenlik:** `scratch/format_benchmark.py` ve `scratch/run_full_aepi_benchmark.py` repodan kaldırıldı. İkinci dosyada sabit bir API anahtarı bulunuyordu; değer rapora yazılmadı. Anahtar git geçmişinde kaldığı için iptal/rotasyon gerekir.

### Doğrulama (bu makinede, 2026-12-19)

- **Go tam test:** `go test ./... -count=1 -timeout 12m`: ilk paralel koşuda yalnız `common/TestSMTPStalledGreetingAndTLSHandshakeReturnTimeoutAndCloseConnection/implicit_tls_false` "SMTP fixture did not terminate" zaman aşımı verdı; aynı test izole edilerek PASS (0.02s), ardından tam Go suite tekrarı `GO_TEST_EXIT=0` PASS. `controller` paketi 223.7s içinde `TestRealClients150ScenariosStress` dahil PASS; stress testi izole koşuda 7.17s PASS. Önceki 10 dakikalık zaman aşımı yeniden üretilemedi.
- **Frontend tam test:** `vitest run --maxWorkers=4` ilk koşu: 155 test dosyası, 711 test PASS (426.41s, exit 0). `live-support-widget.test.tsx` mock eksikliği (`setTicketPresence`/`setGuestTicketPresence`) düzeltildikten sonra ikinci koşu: 154 dosya/710 test PASS, 1 test (`models/.../hf-endpoints-panel.test.tsx` "keeps the test video and its link reachable on small screens") paralel yük altında zaman aşımına uğradı; aynı dosya izole koşuda 5/5 PASS (flaky, bu dilimle ilgisiz). Değişen/eklenen 24 test dosyası ayrıca `--maxWorkers=1` ile 104/104 PASS; `live-support-widget` izole testi tip düzeltmesinden sonra 12/12 PASS.
- **Frontend lint:** değişen 79 TS/TSX dosyasında `oxlint -c .oxlintrc.json` 0 error; yalnız mevcut uyarılar (`studio/index.tsx` prefer-template, `model-details.tsx` no-explicit-any).
- **Frontend format:** değişen 87 TS/TSX/JSON/CSS dosyasında yerel `oxfmt 0.57.0 -c .oxfmtrc.json --check` PASS. (Repo genelindeki `format:check`, bu dilimden bağımsız yüzlerce eski dosyada import sırası farkı veriyor; değişen dosyalarda sorun yok.)
- **Frontend build:** `bun run build` PASS (exit 0).
- **i18n:** `bun run i18n:sync` sekiz locale için missing=0, extras=0, untranslated=0; `web/src` genelinde eksik `t()` anahtarı 0; `static-keys.ts` 663/663 anahtar `en.translation` içinde.
- **Diff:** `git diff --check` PASS.

### Açık / engelli maddeler (özet)

R02 `NOT_SUPPORTED`; R05 production mount/ACL kanıtı; R16 ve R45 gerçek Linux host/Docker izolasyon, kaynak, egress ve cleanup kanıtı; R29 `NOT_SUPPORTED`; R30 yetkili dış kaynak/ölçek/atomics; R43 (Aepi dahil) production volume/DB/disk kök neden kanıtı; R48 production olay kanıtı; silinen kullanıcıda e-posta teslim geçmişi için gerçek mail-log kaynağı. Stream-only toplama yalnız OpenAI uyumlu chat adaptöründe; canlı sağlayıcı ve agent UA matrisi production'da doğrulanmadı. Sağlanan YAML'daki sırlar kullanılmadı/loglanmadı; rotasyon önerilir.
- **Go build:** `go build ./...` PASS; `cd relaykit && GOWORK=off go build ./...` PASS. (İlk paralel build `web/dist/index.html` henüz üretilmediği için embed hatası verdi; frontend build tamamlandıktan sonra tekrar `go build ./...` PASS.)

## 2026-12-20 devam kaydı — depolama onarımı, mail günlükleri ve Gmail alıcı kontrolü

Ortam: Windows host, Go 1.27.0, SQLite, Bun/Vitest. Deployment compose dosyası değiştirilmedi; privileged/root/host-network yok. Sağlanan YAML'daki sırlar okunmadı, kullanılmadı, loglanmadı; rotasyon önerilir. İstenen beş ekran görüntüsü bu oturumda okunamıyor; metin ve fixture kanıtıyla çalışıldı.

- **R05 / R43 / Studio referansı ortak depolama kökü (kod düzeltmesi):**
  `service.EnsureWritableStorageDir` eklendi. Dizin yoksa oluşturur ve gerçek
  create/write/close/remove probu çalıştırır. Var olan dizin yazılamıyorsa
  (ör. eski bir container'ın başka kullanıcıyla oluşturduğu alt klasör) ve üst
  dizin yazılabiliyorsa: eski dizin silinmeden yanına `.stale-<zaman>` olarak
  taşınır, aynı yolda taze dizin açılır, okunabilen dosyalar arka planda yeni
  ağaca kopyalanır (yeni dosyaların üzerine yazılmaz; eski dizin hiç silinmez).
  Yeniden oluşturma veya prob başarısızsa eski dizin yerine geri taşınır.
  Yalnız `uploads/` altındaki yollar onarılır; permission dışı hata (ör. disk
  dolu) asla rename tetiklemez. Filigran, Studio referansı ve Aepi video
  saklama aynı korumayı kullanır. Probe artık rename istemez (yazıcılar O_EXCL
  kullanır). Filigran logosu rastgele adla O_EXCL + fsync ile yazılır.
  Kodda ve dokümanlarda dağıtıma/URL'ye özel ad yok.
- **Mail kullanım günlükleri:** `MailMessage`/`MailDeliveryEvent` metadata
  taşır (tür, alıcı, kullanıcı, IP, başarı, kaba hata sınıfı). `MailSender.Send`
  her denemede bir olay yayınlar; `common` model'i import etmez, model
  `RecordMailDelivery` gözlemcisini kaydeder. `LogTypeMail = 8`; web
  listesinde "Mail" tipi, filtresi ve içerik sütunu gösterilir. Gövde,
  doğrulama kodu, token ve SMTP sırrı hiçbir zaman loglanmaz. Silinen
  kullanıcının detayındaki son kullanım logları mail geçmişini de gösterir.
- **R02 isteğe bağlı Gmail alıcı kontrolü:** `github.com/AfterShip/email-verifier`
  v1.5.0 (MIT) eklendi. Sistem Ayarları → Kimlik Doğrulama → E-posta Alan Adı
  Beyaz Listesi kutusunun altında "Verify Gmail Recipients" anahtarı var
  (`EmailGmailVerifierEnabled`, varsayılan kapalı). Açıksa yalnız
  `gmail.com` alıcıları için kontrol çalışır. SMTP kontrolü RCPT TO'da durur,
  mail göndermez. Gmail bütün alıcıları kabul ettiği için bu kontrol kutu
  varlığını kanıtlamaz; yalnız geçersiz sözdizimi, MX yokluğu veya açık
  "unreachable" sonucu gönderimi engeller. Doğrulayıcı çalışamazsa (port 25
  kapalı, DNS hatası) mail engellenmez ve neden sunucu loguna yazılır; bu
  başarısızlık bildirimi kullanıcıya gösterilmez. Sonuç, çakışmayan metadata
  ile mail günlüğünde görünür.
- **Playground / SearXNG:** Yapılandırılmış SearXNG gerçek API'sine karşı
  canlı test edildi: `engines=bing,yahoo` ile HTTP 200 ve sonuçlar döndü.
  Playground web arama aracının varsayılanı kapalıdır; araç yalnız ayarlarda
  açıldığında görünür. Kod yolu çalışıyor.

Doğrulama (bu makinede): `go test ./... -count=1 -timeout 12m` PASS (exit 0,
yeni bağımlılık dahil). Odaklı Go testleri: storage guard, watermark, Studio
referansı, mail gözlemcisi, model mail günlüğü, silinen kullanıcı detayı PASS.
`bun run typecheck` PASS; değişen dosyalarda `oxfmt --check` ve `oxlint` PASS;
yeni Gmail anahtarı UI testi 1/1 PASS; `bun run i18n:sync` sekiz locale için
missing=0, extras=0, untranslated=0.

Açık kalanlar: R29/R30 public proxy feed yenileme; stream-only toplamanın
Responses/Claude/Gemini istemcilerine genişletilmesi; R16/R45 gerçek Linux host
kanıtı; R05/R43 production mount/disk kanıtı hâlâ hedef ortamda doğrulanmalı.

## 2026-12-20 devam kaydı — R29/R30 public proxy kaynakları, stream-only toplama (Dilim 47)

Ortam: Windows host, Go 1.27.0, SQLite, Bun/Vitest. Başlangıç HEAD `80eb32b`
(uzak main ile eşit). Deployment compose dosyası değiştirilmedi; privileged,
host-network, root çalıştırma, ek konteyner/port/mount yok. 429 bypass için
IP/kimlik döndürme yok. Sağlanan YAML'daki sırlar okunmadı, kullanılmadı,
loglanmadı; rotasyon önerilir. Bu oturumda okunamayan beş ekran görüntüsü
yerine metin/fixture kanıtı kullanıldı.

- **R29 — otomatik public proxy listesi alımı:** `service/proxy_source.go`
  19 GitHub deposu + 6 public proxy API'si tanımlar. GitHub kaynakları
  `commits/{branch}/{path}.atom` üzerinden 72 saat tazelik kapısından geçer;
  taze olmayan kaynak (ör. Clarketm 2023) alınmaz. Liste ve geonode biçimli
  API yanıtları normalize edilir (`normalizeProxyURL`), HTML engel sayfaları
  reddedilir, üç ardışık hatada kaynak 6 saat devre kesiciye girer. Saatlik
  döngü `StartProxySourceRefresh` (main.go) ile `ProxySourceRefreshEnabled`
  (varsayılan `true`) anahtarına bağlıdır; `POST /api/proxy-pool/sources/refresh`
  elle tetikler, `GET /api/proxy-pool/sources` kaynağı listeler. Alınan
  proxy'ler `Name` = kaynak adı, `Enabled: true`, otomatik atama yapılmadan
  havuza yazılır; çapraz kaynak + DB dedup, ≤4 eşzamanlı sağlık kontrolü ve
  500 satırlık batch kullanımı vardır. Bu makinede erişilemeyen dört API
  (`api.proxyscrape.com`, `proxylist.geonode.com`, `www.proxy-list.download`,
  `api.openproxylist.xyz`) için canlı yenileme doğrulanamadı; erişilebilen Atom
  kaynakları 2026-12-20 taze (TheSpeedX/monosans/proxifly). Tor/WARP/WireGuard
  ile 24 bağımsız çıkış IP'si dış altyapısız sağlanamaz; bu ve tünel çıkış
  davranışı `docs/proxy-pool-tunnel-limits.md` içinde belgelendi.
- **R30 — envanter yenileme/sıralama testleri:** `service/proxy_source_test.go`
  saatlik tick, URL bazlı dedup, ≤4 eşzamanlılık, kaynak başarı/hata durumu ve
  batch yazımı; `service/proxy_health_test.go` gecikme/hız/kapasite sıralaması
  ve `controller` batch atama testleri mevcut ve geçiyor. Manuel refresh
  endpoint'i ve sistem ayarları → proxy bölümü anahtarı (`ProxySourceRefreshEnabled`)
  8 dile çevrildi. Çoklu süreç atomik dedup'u iddia edilmiyor.
- **Stream-only toplama — Claude:** `ConvertClaudeRequest` non-stream istekte
  upstream'i `stream=true`'ya zorlar (`UpstreamStreamForced`); `DoResponse`
  yalnız `event-stream` yanıtlarında `ClaudeStreamToNonStreamHandler` kullanır.
  Eksik/kesilmiş akış fatura olmadan hard hatadır.
- **Stream-only toplama — Gemini:** `GetRequestURL` (üç giriş yolunun ortak
  noktası) non-stream istekte `streamGenerateContent?alt=sse`'ye zorlar;
  `mustForceStreamForStreamOnlyChannel` yalnız Gemini/ChatCompletions/Responses/
  Unknown relay modlarını yükseltir — embedContent, batchEmbedContents, imagen
  `:predict` ve audio asla yükseltilmez. `DoResponse` en üstte SSE gövdesini
  `GeminiStreamToNonStreamResponse` ile tek JSON yanıtı olarak birleştirir;
  tüm non-stream handler'lar değişmeden çalışır. Bütünlük ölçütü: aday
  `finishReason` VEYA `usageMetadata` VEYA `promptFeedback.blockReason`;
  hiçbiri yoksa "upstream stream ended before a complete response" hard
  hatası ve faturalama yok. Akışta parçalar halinde gelen düz metin
  `appendPart` ile tek parta katlanır (OpenAI dönüştürücüsü partları `\n`
  ile birleştirir), araç çağrıları asla katlanmaz; `safetyRatings`/`parts`
  `null` yerine `[]` üretilir (relaykit altın testleri). `relay/gemini_handler.go`
  SSE otomatik algılama `UpstreamStreamForced` ile korumaya alındı.
- **Kapsam kapısı:** `IsGeminiGenerateContentRequestPath` (`:generateContent` /
  `:streamGenerateContent`) export edildi; `channelCanAggregateStream`
  `APITypeGemini` dalını kazandı; `ChannelSupportsSelection` StreamOnly bloğu
  yalnız Gemini kanallarının native generate yollarına izin verir —
  `:embedContent`/`:countTokens` ve Gemini olmayan kanallar reddedilir.
- **Kök neden düzeltmesi (HEAD'de de olan regresyon):** `TestPlaygroundExecuteRoute`
  `80eb32b` üzerinde de FAIL idi (`open uploads: is a directory`). Nedeni:
  `ExecutePlaygroundCode` 403 `sandbox_disabled` kontrolünden önce
  `EnsureWritableStorageDir` ile workspace dizinini oluşturuyordu. Şimdi
  devre dışı kontrolü dizin oluşturmadan önce yapar; engelli istek depolama
  yan etkisi bırakmaz. Depo, engellenmiş/üretilmemiş isteğin dizin
  yaratmasını testin kendisiyle korur.

Doğrulama (2026-12-20, bu dilimin sonuçları):

- **Go tam test:** `go test ./... -count=1 -timeout 12m` temiz, paralel iş
  çalıştırmadan koşuda **PASS (exit 0, hiç FAIL yok)**. Daha önceki koşularda
  görülen hatalar şunlardı: (a) `common` içinde iki Redis bağımlı test
  (`TestVerificationCodeCanBeConsumedOnlyOnceUnderConcurrency/redis`,
  `TestRedisFailurePolicies`) — izole koşuda PASS, miniredis zamanlama/kaynak
  bağımlı önceden var flakeler; (b) `controller`/`router`/`service` hataları —
  çalıştırma sırası/yük kaynaklı ve izole koşularda geçti; (c) aşağıdaki iki
  kök nedeniyle HEAD'de de FAIL olan regresyon. En son temiz koşu bu üçünü
  de üretmedi.
- **HEAD'de de FAIL olan iki regresyon kök nedeniyle düzeltildi:**
  1. `TestPlaygroundExecuteRoute` `80eb32b` üzerinde de FAIL idi
     (`open uploads: is a directory`): devre dışı sandbox isteği 403'ten önce
     workspace dizini oluşturuyordu. `controller/playground_workspace.go`
     içinde `CodeExecutionEnabled` kontrolü dizin oluşturmadan önce yapılıyor;
     engelli istek depolama yan etkisi bırakmıyor. Düzeltme sonrası test PASS.
  2. `TestMultiFactorRiskScoringSortingEmailsAndBannedIPAutoSuspend`
     `80eb32b` üzerinde de FAIL idi (rastgele `no such table` / `2 >= 3`):
     `:memory:` SQLite her bağlantıya ayrı boş veritabanı açar; havuzdan ikinci
     bağlantı açıldığında tablolar kayboluyordu. `controller/wave5_round12_test.go`
     havuzu `SetMaxOpenConns(1)` ile tek bağlantıya sabitlendi ve eksik
     `model.SuspiciousClusterAction` migrasyona eklendi. Düzeltme sonrası test
     PASS; `controller` paketi tam koşuda PASS.
- **BYOG port çakışmaları:** `TestByogEndToEndLifecycle` yalnız tam suite
  eşzamanlı koşusunda Windows loopback geçici port çakışmasıyla
  (`connectex: Only one usage of each socket address`) FAIL oluyor; izole
  koşuda PASS. Önceden var, değişikliklerle ilgisiz.
- **Derleme/biçim:** `go build ./...` PASS; `go vet ./relay/channel/gemini
  ./relay/channel/claude ./model ./service` PASS; `gofmt -l .` 36 önceden
  var biçimlenmemiş dosya listeliyor, bu turda eklenen/düzenlenen dosyaların
  hiçbiri listede değil. `cd relaykit; GOWORK=off go build ./...` PASS.
- **Odaklı Go testleri:** `service` proxy_source 11 test PASS;
  `relay/channel/gemini` stream_aggregate 10 test PASS; `relay/channel/claude`
  stream_aggregate 8 test PASS; `model/channel_capability` PASS.
- **Frontend:** `bun run typecheck` exit 0; `bun run i18n:sync` sekiz dilde
  `missingCount=0`, `extrasCount=0`, `untranslatedCount=0`; `oxfmt --check`
  beş değişik dosyada PASS; `oxlint` yalnız önceden var
  `section-registry.tsx:338 no-explicit-any` uyarısı (exit 0);
  `git diff --check` exit 0; etkilenen testler (`proxy-pool`,
  `proxy-settings.test.tsx`, `maxWorkers=1`) 3 dosya / 9 test PASS.
- Tam frontend suite `bun run test --maxWorkers=1` → **157 dosya / 715 test
  PASS (exit 0)**; `bun run build` → **exit 0** (dist üretildi).

## 2026-12-20/21 devam kaydı — proxy kaynağı genişlemesi, Tor/WARP/WireGuard araştırması, stream-only ve 24 çıkış soruları (Dilim 48)

Ortam: Windows host, Go 1.27.0, SQLite. Başlangıç HEAD `ada00e1` (uzak main ile
eşit), çalışma ağacı temiz. Deployment compose değiştirilmedi; privileged,
host-network, root çalıştırma, ek konteyner/port/mount yok. 429 bypass için
IP/kimlik döndürme yok. Sağlanan YAML'daki sırlar okunmadı, kullanılmadı,
loglanmadı; rotasyon önerilir. Bu oturumda okunamayan beş ekran görüntüsü yerine
metin/fixture kanıtı kullanıldı. Frontend bu turda değiştirilmedi.

- **R29 — kaynak genişlemesi (yüzlerce link):** `service/proxy_source.go`
  `DefaultProxySources()` **206 GitHub liste URL'si (32 depo) + 16 public proxy
  API'si = 222 kaynak** tanımlar (önceki tur: 19 + 6 = 25). Yeni 187 GitHub
  URL'si üç aşamalı bir araştırma ile bulundu ve doğrulandı:
  1. **Aday toplama:** GitHub repo arama API'si 10 sorgu ile 952 aday
     (`proxy-candidates2.json`); açıklama/ad filtresiyle 323 uygun depo.
  2. **Yapı + tazelik taraması:** depo kök sayfası ve 1–2 dizin katmanı
     (`proxies|protocols|txt|list|data|raw|http|socks`) taranıp `.txt` blob
     yolları çıkarıldı; her raw URL `HEAD` ile 200, `commits/{branch}/{path}.atom`
     feed'i ≤72 saat tazelik ile doğrulandı. Sonuç: 270 doğrulanmış URL.
  3. **İçerik doğrulaması:** her aday `GET` ile indirildi; ilk 60 tokenın
     ≥%60'ı `ip:port` / `scheme://ip:port` / `ip:port:user:pass` biçiminde
     olmayanlar (boş dosya, HTML, hedefli Google/Instagram/Telegram listeleri,
     `no-ports`/`summary` dosyaları) elendi. `stormsia/proxy-list socks4.txt`
     boş olduğu için çıkarıldı; kalan **187 URL canlı olarak doğrulandı**
     (HTTP 200 + geçerli proxy tokenı). Ülke/kapsül dosyaları (hproxy
     `by-country/*`, FusionProxies `proxies/countries/*`, litportnet
     `proxies/countries/*`) taze ve geçerli oldukları için alındı.
  Kaynak adları `depo + dosya yolu` ile benzersiz üretiliyor
  (`TestDefaultProxySourcesAreAllMaintainedEntries` mükerrer adı reddeder).
  GitHub kaynakları eskisi gibi dosya başına Atom tazelik kapısından geçer;
  500/kaynak ve 4000 toplam sınırlar, ≤4 eşzamanlılık, 429'da turu bitirme ve
  3 hatada 6 saat devre kesici değişmedi. GitHub dışı API'lere protokol
  çeşitliliği için varyant eklendi: ProxyScrape (http/https/socks4/socks5),
  Proxy List Download (http/https/socks4/socks5 → mevcut http/socks5 + https/socks4),
  Geonode (http/https/socks4/socks5), OpenProxyList (http/https/socks4/socks5).
  Bu 16 URL'nin ait olduğu dört API ailesi bu makinede hâlâ erişilemiyor
  (`api.proxyscrape.com`, `www.proxy-list.download`, `proxylist.geonode.com`,
  `api.openproxylist.xyz`); erişim hatası + devre kesici davranışları daha önce
  belgelendiği gibi sürer, yeni iddia edilmez.
  Sonuç: havuz SOCKS4, SOCKS5, HTTP ve HTTPS karışık listelerden besleniyor;
  önceki 19 URL'ye karşılık 206 GitHub URL'si = **yüzlerce link**.
- **Tor / WARP / WireGuard araştırması:** bulgular
  [docs/network-client-libraries.md](docs/network-client-libraries.md) dosyasına
  yazıldı. Özet: Tor için gerçekçi iki yol `cretz/bine` + `tor` binary'si veya
  `gen2brain/go-arti` (Arti → WASM/wazero, CGo yok); WARP her yerde
  `wireguard-go`'ya iniyor (`canalpeer.com/core/warp`, `iprodev/LightWarp`
  çoklu-tünel SOCKS5 havuzu, `ViRb3/wgcf` yapı üreteci); WireGuard için
  userspace tek yol resmi `golang.zx2c4.com/wireguard` + gVisor netstack,
  `wgctrl` ise kök yetki/kernel arayüzü gerektirdiği için eleniyor. Hiçbiri bu
  turda entegre edilmedi: her aday ya yeni bir dış binary (Tor), ya CGo/WASM
  zinciri (Arti) ya da süreç içinde kullanıcı-uzayı ağ yığını (WARP/WireGuard)
  getiriyor; lisans/tedarik zinciri/güvenlik incelemesi ve havuzun `ip:port`
  sözleşmesine yeni yaşam döngüsü kodu gerektiriyor. Sıralama önerisi dokümanda.
- **Soru 3 — StreamOnly kanalında istemcinin non-stream isteği:** iki durum
  var. (a) Yol toplanamazsa (ör. StreamOnly kanalında `/v1/embeddings`,
  `:embedContent`, `:countTokens`) `ChannelSupportsSelection`
  (`model/channel_capability.go:173-187`) seçimi reddeder; seçici
  `middleware/distributor.go:227-243` istemciye **503 + `model_not_found`**
  döner ve bu noktada faturalama başlamamıştır. (b) Yol toplanabiliyorsa
  (`channelCanAggregateStream`: OpenAI/Anthropic chat, Codex chat+responses,
  Gemini chat+responses+native generate) non-stream istek **upstream'e stream
  olarak gönderilir ve tek JSON yanıta katlanır**: `openai/adaptor.go:413-420`,
  `claude/adaptor.go:28-39`, `codex/adaptor.go:143` ve
  `gemini/adaptor.go:228-255` `UpstreamStreamForced` işaretler; yanıt
  `GeminiStreamToNonStreamResponse` / `ClaudeStreamToNonStreamHandler` /
  `OaiStreamToNonStreamHandler` ile birleştirilir. Akış eksik/kesik bitiyorsa
  (`scanner.Err()` veya bütünlük ölçütü sağlanamıyorsa) **hard hata (500) ve
  faturalama yok**; istemci yarım gövde almaz. `relay/{gemini,claude,compatible}_handler.go`
  SSE algılamasını `UpstreamStreamForced` ile korumaya alır.
- **Soru 4 — Psiphon/VPNGate 24 farklı IP ve 24 satır:** **hayır, garanti
  edilmez.** Psiphon'da `psiphonTunnelPoolSize = 24` yalnızca core'a verilen
  yapılandırma tavanıdır; `PsiphonRuntimeStatus.Exits` yalnızca probe ile
  **gözlenen** çıkışları içerir, tekrar eden IP tek satıra düşer
  (`service/psiphon.go:612-620` dedup + `maxExits`), `runtimeStatusLocked`
  (`:926-958`) listeyi `min(tunnelCount, 24)` ile sınırlar ve yeniden
  bağlanınca sıfırlanır (`:425`). Yani satırlar ilerleyeli, gözlemsel ve
  tavanı `min(tunnelCount,24)` olan satırlardır; 24 satır ancak core 24 canlı
  tünel bildirir ve probe 24 **farklı** IP gözlerse görünür. VPNGate'de
  `vpngateDefaultWarmPoolSize = 24` sıcak slot hedefidir; UI'da slot başına tek
  satır (`VPNGateSlotSummary`, `service/vpngate.go:1241-1253`) gösterilir ve bu
  satırların IP'leri provider/NAT tarafından belirlenir — 24 slot = 24 farklı
  IP anlamına gelmez. Kanıt ve test kapsamı
  [docs/proxy-pool-tunnel-limits.md](docs/proxy-pool-tunnel-limits.md);
  UI sözleşmesi `web/src/features/proxy-pool/__tests__/observed-tunnels.test.tsx`
  ("observed ... per-exit detail rows instead of a configured target").
  Canlı 24 farklı IP kanıtı bu ortamda `psiphon-tunnel-core` binary'si ve dış
  erişim olmadığı için üretilmedi (engelli madde tablosunda).

Doğrulama (2026-12-20/21, bu dilimin sonuçları):

- **Kaynak sayısı:** `DefaultProxySources()` 206 `githubProxySource` girdisi
  (32 depo) + 16 API girdisi = **222 kaynak**; mükerrer ad yok
  (`TestDefaultProxySourcesAreAllMaintainedEntries` PASS). `gofmt -l
  service/proxy_source.go` temiz; `git diff --check` exit 0.
- **Canlı kaynak doğrulaması (yerel):** 187 yeni GitHub URL'sinin tamamı `GET`
  200 + geçerli `ip:port` token oranı ≥%60 ile doğrulandı; 270 adayın Atom
  feed'i ≤72 saat taze bulundu (2026-12-20/21 taraması). `TuanMinPay` depo
  dalı `master` (raw URL'ler `master` üzerindedir), `stormsia socks4.txt` boş
  olduğu için elendi. API varyantları (10 yeni URL) bu makinede erişilemeyen
  dört ailededir: iddia edilmedi, devre kesici ile izleniyor.
- **Go tam test:** `go test ./... -count=1 -timeout 12m` ikinci koşuda **tüm
  paketler `ok`, exit 0, hiç FAIL yok**. İlk koşuda yalnız bilinen yürek
  kaynaklı iki flake çıktı: `TestByogEndToEndLifecycle` (Windows loopback
  geçici port çakışması) ve `TestManual300DetailedScenarios`; ikisi de izole
  koşuda ve `go test ./controller/ -count=1` paket koşusunda PASS (34s).
  `go test ./service/ -count=1` PASS; `go vet ./service/` PASS.
- **Değişmeyenler:** frontend bu turda dokunulmadı (typecheck/i18n/oxfmt/oxlint
  ve vitest/build bu turda çalıştırılmadı, dosya değişikliği yok);
  `relaykit/` değiştirilmedi. Deployment compose, privileged/host-network/root,
  ek konteyner/port/mount, 429 bypass değişmedi. Sağlanan YAML sırları
  okunmadı/kullanılmadı/loglanmadı; **rotasyon önerilir**. Bu turda okunamayan
  beş ekran görüntüsü yerine metin/fixture kanıtı kullanıldı.

## 2026-12-20 devam kaydı — 12 saatlik public listeler, ölçüm tablosu ve Anon sınırı (Dilim 49)

Başlangıç `617eef0d7557744265ca1b8679d310d3e728c942`. Bu dilim genişletilmiş isteğin
**kısmi teslimidir**; R29–R32 yeniden açık tutuldu. Compose, host/root/privileged,
host-network, ek konteyner/published port değiştirilmedi. Sağlanan YAML sırları
kullanılmadı veya rapora aktarılmadı. 429 sonrası proxy/kimlik değiştirerek aşma yok.

### Yapılanlar ve kanıtlanan davranış

- `service/proxy_source.go`: saatlik kaynak indirme **12 saate** geçirildi;
  başlangıç kontrolü bir dakika sonra. `ProxySourceRefreshEnabled` kapalıysa
  otomatik tur yok. Tick süreç ömrüne bağlıdır, kalıcı UTC cron değildir;
  restart, stale dosya, cooldown, hata veya 429 nedeniyle her kaynağın tam
  12 saatte başarıyla indirileceği garantisi yoktur.
- Bare SOCKS4/SOCKS5 listeleri URL'deki protokol tokenından türünü korur;
  açık endpoint şeması ezilmez. HTTPS adlı bare listeler HTTP CONNECT
  adresleri olabileceğinden TLS-to-proxy varsayılmaz.
- `ProxyPoolProxy.SourceName/SourceSeenAt` kökeni kalıcıdır. Mevcut endpoint
  yeniden görüldüğünde yalnız köken güncellenir; elle disable, ad, sağlık,
  ölçüm ve atamalar korunur. Eski kayıtlar ancak yeniden keşfedilince bu
  metadata'yı alır; geçmiş köken uyduran migration yoktur.
- Atom feed'inin 429'u da bekleyen turu durdurur. Kaynak HTTP istekleri ortak
  `DoProviderRequest` yoluyla host Retry-After kaydına uyar; manuel refresh
  bunu aşamaz. Redirect/otomatik tekrar eklenmedi. Devam eden en çok dört
  istek o anda zaten gönderilmiş olabilir; durdurma geçmiş çağrıyı geri almaz.
- `service/proxy_public_lists.go` + `model.PublicProxyHealthBatch`: kaynak
  kökenli güncel başarılı çıkış gözlemleri 256 satırlık keyset batch ile
  sayılır/sayfalanır. Disabled/auto-disabled, stale/future, geçersiz egress IP,
  bozuk proxy şema/port ve cooldown'daki kayıtlar gösterilmez. Detail API
  `public_page/public_page_size` alır; endpoint credentials'ı değil yalnız
  protokol/host/port, çıkış IP, gecikme ve kontrol zamanını döndürür.
- Anon detay popup'ında ayrı **Proxy Listeleri** bölümü ve bağımsız sayfalama
  vardır. API `check_scope: egress_only`, UI kanal doğrulamasının beklediğini
  açıkça söyler. Bu tablo kanalda başarıyla yanıt alınmış aktif çıkış listesi
  diye sunulmaz. Kanal değişiminde önceki kanalın placeholder'ı kullanılmaz.
- Hız yalnız tamamlanmış başarılı en az 64 KiB uygulama yanıtının gerçek
  byte/süre gözleminden gelir; kbps/Mbps/Gbps gösterilir, yoksa `null` / **—**.
  Tüketici gecikmesini içerir; hat kapasitesi veya sentetik speed-test değildir.
  Örnek process içi bellektedir, bir kontrol aralığında yaşlanır ve son sağlık
  kontrolünden eskiyse gösterilmez; restart sonrası kaybolur.
- Manuel/otomatik pool ataması ve rebalance listesi yalnız üç Anon kanal
  tipine (OpenCode/KiloCodeAnon/OHVCloudAnon) açıktır. Legacy non-Anon key
  binding'i relay'de fail-closed reddedilir; normal açıkça ayarlanmış kanal
  proxy'si yasaklanmaz. Yeni UI metinleri sekiz dile çevrildi.

### Dört sınırın anlamı

1. **4000 toplam:** tüm DB'nin veya çalışan proxy'lerin sınırı değil,
   **tek yenileme turunun benzersiz aday üst sınırı**; kaynak başına en çok
   500 geçerli adres işlenir. Daha fazla kaynak indirilse de tüm adreslerin
   aynı turda envantere alınacağı söylenemez.
2. **≤4 eşzamanlılık:** kaynak indirme görevlerinin tavanı; dört aktif VPN
   veya dört sağlık testi anlamına gelmez. Sağlık kontrolleri tek slot,
   en çok 64 due kayıt/dakika ve tur başına 55 saniye bütçeyle ayrıdır.
3. **429'da turu bitirme:** rate-limit görüldüğünde bekleyen yeni kaynak işi
   başlatılmaz; aynı host Retry-After dolmadan manuel/scheduled çağrı da
   gönderilmez. Çıkış değiştirip tekrar deneme yapılmaz. Cooldown process içi;
   dağıtık/restart-persistent kayıt iddia edilmez.
4. **72 saat Atom kapısı:** her GitHub **dosyasının** son commit zamanı
   kontrol edilir; depo genelinin aktif görünmesi yeterli değildir. Dosya
   eskiyse raw listesi çekilmez. Bu, proxy'nin 72 saat çalıştığı veya 72
   saatte bir yenilendiği anlamına gelmez. API kaynaklarında Atom yoktur.

### Açık kalan kabul ölçütleri

- **Psiphon otomatik kurulum / image ayrımı:** gateway executable'ına gömülü
  değildir ve runtime kendiliğinden `uploads` altına indirmez.
  `findPsiphonBinary`, `PSIPHON_BINARY_PATH`, PATH, `data/bin` ve standart
  binary konumlarında dış executable arar. Ancak **mevcut Dockerfile zaten**
  image build sırasında Psiphon kaynağını klonlayıp birkaç build-tag birleşimiyle
  derlemeyi ve aynı image'a `/usr/local/bin/psiphon-tunnel-core` olarak koymayı
  dener; başarılıysa kullanıcı ayrıca elle dosya indirmez veya ikinci container
  kurmaz. Bu işlem opsiyoneldir: hata boş dosyayla tolere edilir, final aşaması
  boş dosyayı siler; image Psiphon olmadan da oluşabilir. Kaynak commit'i
  pinlenmemiştir. Bu dilimde Dockerfile değiştirilmedi, image build/canlı Psiphon
  başarısı doğrulanmadı; her platformda kurulum gerektirmeyen güvenilir paketleme
  tamamlandı sayılamaz. Önceki koşulsuz "paketleme yok" ifadesi bu ayrımla düzeltildi.
- **Tor/WARP/WireGuard:** araştırma var; gerçek dialer/lifecycle/otomatik
  bağımlılık yönetimi ve ayrı canlı tablolar bu dilimde uygulanmadı.
  WireGuard için yetkili peer/config/anahtar ve farklı çıkış altyapısı gerekir;
  WARP kayıt/yetkili kullanım ve dağıtım koşulları çözülmelidir. Sırlar rapora
  yazılmamalıdır; bilinen TLS/imza doğrulaması kapatılmamalıdır.
- **Kanal-hedefi kabul kapısı:** ipify kontrolü gerçek kanal/model başarısı
  değildir. Generic sağlık sonucu mevcut atama/relay yolunda hâlâ yeterlidir;
  tüm public/tünel transportlarında kanal isteği öncesi doğrulama uygulanmış
  değildir. UI uyarısı bu kabul ölçütünün yerine geçmez.
- **Her sağlayıcıda 24 farklı IP:** canlı kanıt yok. Slot/devre/bağlantı sayısı
  farklı public IP sayısı değildir. Az gözlem varsa satır/hız uydurulmaz;
  başarılı bir kontrol gelecek isteklerin hatasız olacağını garanti etmez.
- Dört public API ailesinin canlı erişimi, Linux/production tünel, çoklu
  instance, bu değişikliğin MySQL/PostgreSQL runtime ve gerçek kanal
  çağrıları bu yerel dilimle doğrulanmış sayılmaz.

### Regresyon ve doğrulama kaydı

- Önce 12h tick ve bare SOCKS testleri FAIL; düzeltme sonrası PASS.
- Public detail API testi önce eksik `public_lists` nedeniyle FAIL; sonra
  pagination/egress-only/null speed sözleşmesi PASS.
- Anon-only manuel/auto ve legacy relay testleri önce FAIL; sonra PASS.
  Relay sağlık fixture'ı OpenAI multi-key yerine yeni kontrata uygun Anon
  kanalına geçirildi; eksik Psiphon tablosu ve tek SQLite bağlantısı eklendi.
- Atom429 abort ve manuel ikinci fetch Retry-After testleri önce FAIL;
  ortak cooldown ve abort düzeltmesinden sonra PASS.
- Public observation sınır testi önce legacy FTP/99999 portunu gösterdiği
  için FAIL; strict proxy parser sonrası PASS. Gerçek leased-body byte/süre,
  hız expiry ve son sağlık kontrolünden eski hızın gizlenmesi sanal saatle
  doğrulandı. Köken yenilenirken manuel ayar/sağlık/atama korunması PASS.
- `go test ./controller ./service ./model ./relay/channel -run 'Test.*Proxy|TestAnonymous|TestRelay429|TestVPNGate|TestRefreshProxySources' -count=2 -timeout 120s`: dört paket PASS.
- `bun run typecheck`: PASS; altı değişen TS/TSX'te oxlint sıfır hata;
  14 değişen TS/TSX/JSON'da oxfmt check PASS. `bun run i18n:sync`: sekiz
  locale missing/extras/untranslated=0. `git diff --check`: PASS.
- Tam test/derleme ve gönderim kanıtı aşağıya, yalnız gerçek sonuç görüldükten
  sonra eklenir; yukarıdaki odaklı testler canlı 24-IP kanıtı değildir.
- İlk tam `go test ./... -count=1 -timeout 12m` koşusu **FAIL**: SMTP'nin
  5 ms timeout fixture'ı `implicit_tls_false` kolunda sona ermedi; ayrıca
  `TestReleaseSoftDeletedUsernameAlsoUsesOpaqueSuffix`, geçerli rastgele suffix
  `1` ile başladığı için `_del_1` substring yasağına takıldı. Üretim arşivleme
  kodu değiştirilmedi: test, 12 alnum tam desenini koruyarak yalnız eski tam
  deterministik ID adını reddeder hâle getirildi (iki arşivleme testi PASS).
  SMTP testi izole tekrarında iki kol da PASS (0.02 s); 5 ms dial bütçesi
  bağlantı kurulmadan dolarsa Accept fixture'ı bekleyebilir, fakat bu koşuda
  stack/iz kanıtı olmadığı için kesin kök neden veya kalıcı onarım iddia edilmez.
- Güncel etkilenen frontend koşusu: `bun run test src/features/proxy-pool
  src/features/system-settings/operations/__tests__/proxy-settings.test.tsx
  --maxWorkers=1 --testTimeout=20000`: **4 dosya / 11 test PASS**.
- Arşivleme testindeki yanlış substring koşulu düzeltildikten sonra tam
  `go test ./... -count=1 -timeout 12m` tekrarı **tüm paketlerde PASS**;
  common 6.186 s, model 26.481 s, controller 66.942 s. İlk başarısız koşu
  yukarıda korunur; başarılı tekrar SMTP fixture'ının kalıcı onarıldığını kanıtlamaz.
- `go vet ./controller ./service ./model ./relay/channel`: PASS;
  `relaykit/` içinde `GOWORK=off go build ./...`: PASS. Değişen 12 Go
  dosyasında `gofmt -l` boş. Python yerel denetimi 49 benzersiz maddeyi,
  39/4/5/1 durum dağılımını ve 12 yeni anahtarın sekiz locale'de çevirisini
  doğruladı; sync raporunda missing/extras/untranslated sıfır.
- Son tekrar `bun run typecheck`, altı değişen TS/TSX dosyasında oxlint ve
  14 TS/TSX/JSON dosyasında oxfmt check: PASS. `bun run i18n:sync` sonrası
  sekiz locale'de missing/extras/untranslated=0 yeniden okundu.
- `bun run build`: PASS (34.9 s; bütün lazy chunk'lar dahil 64493.8 kB,
  gzip 18638.0 kB). Dist yazımı bittikten sonra `go build ./...`: PASS.
  Bunlar Docker image derlemesi veya canlı tünel başarısı kanıtı değildir.
- Ek sayfalama regresyonu, 256 satırlık SQL batch sınırını ve servisçe elenen
  bir satırı geçerek 257. uygun gözlemin doğru sayfada kalmasını doğrular.
  `go test ./service -run '^TestPublicProxyObservations' -count=2 -timeout 60s`:
  PASS. Bu ek testten sonra üretim kodu değişmedi.
- **Kod teslimi:** `2fec743997769ebfb810377f061adcbfd4d456c7` commit edildi,
  `git push origin main` başarılı. `git ls-remote`, `origin/main` ve HEAD
  eşitliği, temiz çalışma ağacı ve `git diff --check 617eef0..HEAD` doğrulandı.
  Commit sonrası dört pakette odaklı proxy/public/Anon/429/VPNGate koşusu PASS.
- Son sayfalama testi dahil, commit üzerindeki tam
  `go test ./... -count=1 -timeout 12m` **tüm paketlerde tekrar PASS**:
  common 9.020 s, model 24.711 s, controller 90.482 s.
- **Tam frontend koşusu tamamlandı: FAIL (exit 1).**
  `bun run test --maxWorkers=1 --testTimeout=20000`: **158 dosyada 157 PASS /
  1 FAIL; 717 testte 716 PASS / 1 FAIL**, 888.20 s. Tek hata
  `site-statistics/__tests__/statistics.test.tsx:226`,
  `sends numeric search input to the statistics user lookup`:
  `searchSiteStatsOptions('user', '17')` beklenirken sıfır çağrı gözlendi.
  Beş jsdom `Window.scrollTo` uyarısı da çıktı; uyarılar hata nedeni olarak
  kanıtlanmış değildir.
- Aynı statistics dosyası izole koşuda **5/5 PASS** (14.37 s). Ardından
  `bun run test src/features/proxy-pool
  src/features/system-settings/operations/__tests__/proxy-settings.test.tsx
  src/features/site-statistics/__tests__/statistics.test.tsx --maxWorkers=1
  --testTimeout=20000`: **5 dosya / 16 test PASS** (29.41 s).
  Statistics, popover, test setup ve Vitest config için `617eef0..HEAD`
  aralığında değişiklik yok. İncelenen NamePicker yolu 300 ms gerçek-zaman
  debounce kullanıyor; test `waitFor` ile çağrı bekliyor. Geniş koşudaki
  sıfır çağrının timer gecikmesi, kapanan popover veya başka bir nedenden
  kaynaklandığı kanıtlanmadı. İlgisiz üretim/test kodu ve timeout değiştirilmedi;
  kalıcı düzeltme iddia edilmez. Dar tekrarların başarısı tam suite
  başarısızlığını silmez; genel frontend test kapısı açık kalır.
- Bu takip değişikliği yalnız rapordur. R29–R32, gerçek tünel entegrasyonu,
  kanal/model-hedefi kabul kapısı ve 24 farklı canlı IP kanıtı için açık kalır.

## 2026-12-20/21 devam kaydı — sınırsız listeler, otomatik Psiphon ve doğrulama (Dilim 50, sürüyor)

Başlangıçta uzak `main` `3223fd2ee66d2014acbee073eb1a7a3ca7b8644f` idi. Compose/privileged/root/host network/published port
değişikliği yok; YAML sırları kullanılmadı veya rapora alınmadı. Gerçek proxy
çıkışlarını veya üretim kanal yanıtlarını uydurmak yok.

### Proxy listeleri (R29/R30)

- `service/proxy_source.go`: eski 500/kaynak ve 4000/tur proxy-aday kesmeleri
  kaldırıldı. Saatlik tick ve ilk tur için bir dakika gecikme var; bunlar process
  timer'ıdır, kaynakların başarıyla her saat yenileneceği garantisi değildir.
- Düz metin response satır satır parse edilip 0600 `os.CreateTemp` spool'una
  akar; tüm feed bellekte tutulmaz. Tek satır 1 MiB ile sınırlıdır ve taşınca
  kaynak başarısız sayılır. Geonode her API sayfasında 4 MiB metadata guard'ı
  tutar, ama `total` ve `limit` zorunlu; sayfa sayısı advertised total'dan
  hesaplanır. Eksik metadata, beklenmeyen sayfa veya advertised total'dan önce
  boş sayfa tam/eksik inventory'yi karıştırmamak için hata verir.
- Kaynak sırası korunarak 500 satırlık DB transaction'larıyla import yapılır.
  Kalıcı gizli `SourceSweep` aynı tarama içinde cross-batch/source tekrarını
  saymadan atlar; ilk kaynağın provenance'ı ve manuel isim/disable/health/
  assignment değerleri korunur. Bu batch boyutu endpoint adedi tavanı değildir.
  Birden çok süreçte eşzamanlı insert için unique URL index veya atomik dedup
  garantisi ayrıca kanıtlanmamıştır.
- Sağlık kontrolü, due kayıtları `(last_tested_at,id)` keyset'iyle 64'lü
  sayfalar üzerinden yürür; ilk sayfadaki cooldown proxy'leri sonraki due
  kayıtları aç bırakmaz. Tek global sağlık slotu/55 saniye çevrim bütçesi durur;
  yoğun havuzda her satırın aynı saat içinde test edileceği söylenemez.
- Regression kanıtı: eski 500 sınırı 5001 expected/500 actual olarak tekrar
  üretildi; yeni 5001 aday, iki kaynak dedup ve tekrar refresh `Added=0`
  senaryoları geçiyor. >4 MiB EOF, read error, context cancellation, yazma
  hatası, Geonode sayfaları, malformed pagination ve 64 cooldown başından sonra
  sağlıklı kuyruğun devamı testleri var.
- Son odaklı sonuç: `go test ./service ./model -run
  'Test.*ProxySource|TestRefreshProxySources|TestProxyHealth' -count=2
  -timeout 120s` PASS (latest service 5.006s, model no matching tests); the
  opt-in official-artifact Psiphon integration suite PASS (31.856s). The fresh
  full `go test ./... -count=1 -timeout 12m` after the health-fixture isolation
  change PASSed all packages (service 24.787s; no failures). Root build and
  `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...` pass; independent
  `relaykit` build with `GOWORK=off` passes. `go vet ./service ./model ./common`
  passes; whole-repository `go vet ./...` still reports seven existing unsafe
  pointer diagnostics in Windows desktop files. Affected UI 4 files/11 tests
  pass; `bun run typecheck`, affected oxlint/oxfmt pass. `i18n:sync` eight
  locales: missing/extras/untranslated all 0. Frontend build passed in 28.7s.
  Full frontend suite remains failed as documented below. No production image
  build or remote delivery has occurred.

### Psiphon runtime (R29; not a library embedding)

- Existing optional unpinned Dockerfile clone/build/copy path removed. On demand,
  `service/psiphon_runtime.go` downloads upstream official binary plus LICENSE
  beneath `uploads/psiphon/runtime/<revision>/<platform>`. Pins support Linux
  amd64 and Windows 386/amd64; unsupported platform fails explicitly. It uses
  HTTPS, does not follow redirects, limits transfer to 3 minutes, enforces exact
  size/SHA-256, publishes via private staging file and atomic rename, rechecks
  cached content and refuses symlink/private-directory violations. Concurrent
  installers share a flight; retry failures back off at least 5 minutes and
  respect long provider Retry-After. Explicit operator `PSIPHON_BINARY_PATH`
  remains supported; unpinned PATH candidates are no longer trusted.
- Startup/status and unified tunnel warm-up provision asynchronously, without
  holding `psiphonMu`. Assignment checks and lifecycle epochs prevent a slow
  install from starting after stop/disable. This remains an external subprocess,
  not an embedded Go library. Revision `5ef8dc79...` is unsigned; SHA-256 pins
  provide integrity, not publisher authentication. Downloaded upstream LICENSE
  accompanies the runtime. Windows official executable installed and `-h`
  interoperability passed; Linux artifact bytes/hash were checked but Linux
  CLI/runtime/image was not executed here. No real Psiphon tunnel or exit was
  established, so this is not 24-IP proof.
- `PSIPHON_RUNTIME_INTEGRATION=1 go test ./service -run
  'TestPsiphon|TestVPNGate|TestProxyHealth|Test.*ProxySource|TestRefreshProxySources'
  -count=1 -timeout 120s`: latest PASS, 31.856s, including real official Windows
  artifact install/CLI interoperability after Geonode changes. No live Psiphon
  tunnel was established.

### SMTP full-suite regression investigation

- The full Go run failed only `common/TestSMTPStalledGreetingAndTLSHandshakeReturnTimeoutAndCloseConnection/implicit_tls_false` at the 2-second fixture wait. A diagnostic-only change recorded whether `Accept` completed, the client error and all goroutine stacks. Reproduction showed `accepted=false` and `dial tcp 127.0.0.1:<listener-port>: i/o timeout`; server goroutine was still in `Accept`. The test set `smtpOperationTimeout=5ms`, and production used that same 5ms as the TCP dial timeout, so a slow Windows loopback connect expired before a socket existed. This explains why the test was sporadic; the SMTP handler never reached its greeting/TLS timeout path.
- `smtpDialTimeout` is now separate (default 30s like the existing operation timeout), and the regression fixture gives loopback dial 1s while keeping the SMTP operation timeout at 5ms. It also uses the listener's actual ephemeral port rather than port 0. The greeting/TLS timeout close test passed 30 isolated repetitions. Full `go test ./... -count=1 -timeout 12m` was rerun after the first diagnostic change, before the separate dial-timeout correction: the same failure recurred with accepted=false. A fresh full-suite result after the correction is pending; no full-suite PASS is claimed.

- After the dial-timeout correction, fresh `go test ./... -count=1 -timeout 12m` completed with **all packages PASS**: common 15.630 s, controller 95.202 s, model 30.599 s, service 21.608 s, no FAIL. `go build ./...` also PASS. This is local Windows evidence only.

### Proxy-health repeated-test fixture isolation

- Repeated focused proxy-health tests exposed failures that were not production
  queue starvation: `probeProxy` checks egress through an HTTP worker, but the
  request-limit key is the logical destination `api.ipify.org`, not the local
  worker URL. In `go test -count=N`, an earlier case can leave this process-global
  provider cooldown active; a later worker fixture is then correctly rejected
  locally before its handler runs. The test fixtures were not isolated from
  shared provider cooldown state.
- `TestProxyHealthDueQueueContinuesPastCooledDownFirstBatch` now installs and
  restores a fresh provider-limit table, as the existing cross-worker 429 test
  already does. That test's error assertion reports handler call count and URL
  on failure. Both repeated failing cases pass together for 10 repetitions.
  This is test-fixture isolation; production provider cooldown semantics were
  not loosened. The broader focused run passed twice and the fresh full Go suite
  passed after this fixture change.

### Frontend full-suite result (supersedes prior single-failure location)

- The newest full run `bun run test --maxWorkers=1 --testTimeout=20000` took
  1404.68 seconds and failed: **157/158 files passed; 716/717 tests passed**.
  `models/components/__tests__/hf-endpoints-panel.test.tsx` failed only its
  small-screen video/link case before the deployment row appeared; the rendered
  DOM showed the table still empty. The same file immediately passed in isolation
  (5/5, 8.90 seconds). This run failed in HF Endpoints, not the older
  site-statistics test location. No unrelated test timeout was increased and no
  cause is yet proven. Full frontend gate therefore remains open.

### Still open

- No Tor/WARP/WireGuard dialer/lifecycle/popup transport; WireGuard peers/keys
  and distinct egress infrastructure and authorized WARP registration/usage
  remain unavailable. No per-channel/model-target admission gate or proof that
  every entry works against a configured target. No 24 distinct live IPs per
  provider.
- Production Linux image/runtime, Linux CLI execution, public API families,
  MySQL/PostgreSQL migration execution for this change, multi-instance source
  dedup, remote live channel calls and all production storage/network evidence
  remain unverified. These are not made complete by Windows/SQLite fixture tests.

## 2026-12-21 devam kaydı — Psiphon clientlib gömme araştırması ve bilinmeyen proxy türü boş gösterimi (Dilim 51)

Başlangıçta uzak `main` `7c282b93aca573242c6984ac7ac4dcae74fb091b` idi. Compose/privileged/root/host network değişikliği yok; IP veya kimlik rotasyonuyla 429/limit aşımı yok; canlı çıkış veya kanal hedefi başarısı uydurulmadı.

### Psiphon'u Go içine gömme araştırması (R29; sonuç: üretimde uygulanmadı)

- Aday: `github.com/Psiphon-Labs/psiphon-tunnel-core/ClientLibrary/clientlib`
  v1.0.11-0.20240424194431-3612a5a6fb4c (commit
  `3612a5a6fb4c48e4ab6693f8c18a6b57eea8793e`), GPL-3.0, go 1.21, DTLS için
  `replace github.com/mingyech/dtls/v2`. Güncel upstream master Go
  1.26.0/toolchain go1.26.11 istiyor; bu ortamdaki kurulu araç zinciri Go 1.27.0.
- **Global durum çakışması (uygulama engeli):** `clientlib.StartTunnel` her
  çağrıda paket-global `psiphon.SetNoticeWriter` yazıyor; `psiphon.OpenDataStore`/
  `CloseDataStore` process-global ve refcount'lu (`psiphon/dataStore.go` satır
  59–72 ve 163); `PsiphonTunnel.Stop()` "Not safe to call concurrently with
  Start" diyor ve global datastore'yu kapatıyor. `service/psiphon.go`'daki
  kanal başına bağımsız Start/Stop yaşam döngüsüyle (tunnel başına datastore,
  eşzamanlı kanallar) doğrudan çakışıyor; tek bir notice writer/yazar adayı
  vardır. Gömme, mevcut yaşam döngüsü değiştirilmeden güvenli değil.
- **Runtime engeli:** `go test -mod=mod ./ClientLibrary/clientlib -run '^$'`
  derleniyor ancak test binary'si çalışma anında panik veriyor:
  `panic: tls.ConnectionState doesn't match` (`psiphon-tls/unsafe.go:42`,
  kurulu Go 1.27.0). `-mod=vendor` çalıştırması eksik vendor bağımlılıklarıyla
  başarısız. Compile-only `go test -c` çapraz derlemeleri `linux/arm64` ve
  `windows/arm64` için başarılı (artefaktlar `%TEMP%\opencode\`) — bu yalnız
  derleme kanıtıdır, çalışma zamanı kanıtı değildir.
- **Lisans:** upstream clientlib kaynağı GPL-3.0; gömme lisans kararı çözülmedi.
- **Sonuç:** `psiphon-tunnel-core` için üretim bağımlılığı eklenmedi;
  `service/psiphon.go` alt süreç olarak, `service/psiphon_runtime.go`
  indirici olarak yerinde bırakıldı. Güvenli ilerleme yolları: (a) global
  notice writer/datastore'yu kanal başına duruma taşıyan yetkili fork, (b) Go
  1.27 uyum düzeltmesi + runtime kanıtı, (c) lisans onayı — üçü de yetkili
  karar gerektiriyor.

### Bilinmeyen proxy türü boş gösterimi (R29)

- `model/proxy_pool.go`: yeni `ProxyProtocol string` alanı (varchar(16), not
  null, default '') AutoMigrate ile sütun ekleyerek geliyor;
  `ImportProxySourceBatch` yalnız `proxy_protocol` non-empty olduğunda güncelliyor, böylece provenansı olmayan eski satırlar boş kalıyor.
- `service/proxy_source.go`: `ProxySource.Protocol`; `proxySourceProtocol`
  yalnız kaynak *adındaki* exact `http`/`https`/`socks4`/`socks5` token'ını
  sözleşme olarak alıyor, aksi halde "". `Scheme` "http" transport fallback
  olarak kalmaya devam ediyor; bare liste girişleri fallback şemayla
  normalize ediliyor, import `ProxyProtocol: outcome.source.Protocol` yazıyor.
- `controller/proxy_pool.go`: `proxyPoolKnownProtocol` — batch create/create/
  update protokolü yalnız raw URL'de açık `://` şeması varsa saklıyor.
- `service/proxy_public_lists.go`: `PublicProxyObservation.Protocol` artık
  `p.ProxyProtocol`'den geliyor, URL scheme'den türetilmiyor.
- UI: `web/src/features/proxy-pool/api.ts` `proxy_protocol?: string`;
  `index.tsx` `getProxyProtocol` yalnız `proxy_protocol`'ten okuyup yoksa `''`
  döndürüyor (URL scheme'den infüzyon yok); bilinmeyen türde badge hiç render
  edilmiyor — envanter satırı ve detay paneli boş kalıyor (boş pill yok);
  `components/public-proxy-lists.tsx` type hücresi boşta iken boş.
- Regression testleri: `controller/proxy_health_test.go`
  `TestProxyPoolCreateKeepsBareTransportFallbackOutOfDisplayedProtocol` (bare →
  blank, `socks5://` → socks5); `service/proxy_source_test.go`
  `TestProxySourceKeepsUnknownProtocolSeparateFromTransportFallback` + refresh
  satırları boş `ProxyProtocol` assert ediyor; `service/proxy_public_lists_test.go`
  `ProxyProtocol` set/assert; `web/.../__tests__/public-lists.test.tsx` ve
  `health.test.tsx` blank-type vakaları (envanter hücresi görünür metinde boş).

### Dilim 51 doğrulama

- `go test ./service ./model ./controller -run
  'TestProxySource|TestRefreshProxySources|TestPublicProxyObservations|TestProxyHealth|TestProxyPoolCreate'
  -count=1` PASS; `go build ./...` PASS;
  `cd relaykit && GOWORK=off go build ./...` PASS; `git diff --check` clean.
- `bun run typecheck` PASS; değişen dosyalarda `oxlint`/`oxfmt --check` PASS;
  `bun run test` ile proxy-pool üç dosyası (public-lists, health,
  observed-tunnels) **3 dosya / 10 test PASS, exit 0**.
- Full frontend suite bu turda koşulmadı; son bilinen sonuç Dilim 50'de
  belgelendiği gibi 157/158 dosya, 716/717 test (HF Endpoints small-screen).
  Full Go suite bu turda yeniden koşulmadı; son bilinen PASS Dilim 50'de.
- Commit: kod + bu rapor `main` üzerinde commit/push sonrası uzak SHA ile
  güncellenecek.

### Dilim 51 — hâlâ açık

- Gömülü Psiphon yok (yukarıdaki üç engel); 24 farklı canlı çıkış yok;
  per-IP kanal hedefi kabulü yok; Tor/WARP/WireGuard yok.
- MySQL/PostgreSQL AutoMigrate sütun ekleme bu turda çalıştırılmadı (SQLite
  fixture testleriyle doğrulandı); production image/runtime kanıtı yok.

## 2026-12-21 devam kaydı — tünel aday araştırması ve ölçülen VPNGate egress (Dilim 52)

Bu dilim önceki kirli çalışma ağacını korur; commit/push yapılmadı. Amaç,
VPNGate slotunda sunucu IP'si ile gerçekten tünelden çıkan IP'yi ayırmak ve
uygun olmayan tekrar çıkışları gözlemlenebilir biçimde reddetmektir. Bu çalışma
5 türün her birinde 24 farklı canlı çıkışı kanıtlamaz.

### VPNGate egress gözlemi ve tekilleştirme

- `service/vpngate.go`: VPNGate sağlık probe'u artık
  `https://api.ipify.org?format=json` cevabını 1 KiB sınırıyla okur; IP'yi
  `net/netip` ile parse edip global-unicast/özel/loopback/multicast/unspecified
  kontrollerinden geçirir. Probe sonucu gecikme + gözlenen egress IP'dir;
  cevap yoksa/bozuksa slot kullanıma açılmaz.
- `VPNGateSlotSummary.IP` feed'deki VPNGate sunucusunu (`server IP`) göstermeye
  devam eder; yeni `egress_ip` yalnız probe ile ölçülen dış IP'dir. `Status`
  çıktısı da iki alanı ayrı sunar. `AcquireTunnel` ve unified selection
  `EgressIP` alanı artık ölçülen değeri döndürür.
- Slot başlangıcında mevcut slotlarla aynı ölçülen IP dönmüşse kurulan proxy
  kapatılır (embedded listener ayrıca kapatılır; dış process varsa öldürülür)
  ve feed'deki farklı sunucu adayı denenir. Deneme adedi aday sayısı ile 24
  warm-pool hedefinin küçüğüyle sınırlıdır; feed yetersizse sonsuz döngü yoktur.
  Watchdog yeni ölçümde başka slotla çakışma görürse yalnız o slotu
  değiştirmeyi dener. Bu, sağlayıcının yeni bir IP vereceğini garanti etmez.
- UI VPNGate tablosunda `Server IP` ile `Egress IP` sütunları farklıdır.
  Eksik ölçüm `—` gösterir; server adresi çıkış IP'si diye sunulmaz.
- Regression: `TestParseVPNGateProbeEgressIPRequiresValidPublicAddress`;
  `TestStartSlotRejectsDuplicateObservedEgressIPAndTriesAnotherRelay`, aynı
  zamanda `AcquireTunnel`, status API ve satır alanlarını doğrular. Mevcut
  VPNGate watchdog/feed/weighted-selection regression'ları da güncellendi.

### Psiphon, WARP ve Tor araştırması

- Psiphon mevcut uygulamada bölge ayarı (ör. TR/US) alabiliyor; ancak kanal
  başına bir dış Psiphon prosesi ve tek yerel SOCKS endpoint'i var.
  `TunnelPoolSize=24` Psiphon çekirdeğinin pool ayarıdır; kanal başına 24 ayrı,
  uygulamanın tek tek pinleyebildiği public çıkış IP'si değildir. Bölge seçimi
  sunucu/aday tercihi sağlar, egress IP garantisi vermez. Mevcut bağımlılık
  gömme engelleri Dilim 51'de kayıtlıdır.
- Cloudflare resmi tüketici Linux rehberi `cloudflare-warp` paket kurulumu,
  `warp-cli registration new` ve `warp-cli connect` adımlarını belgeliyor.
  Zero Trust ekip girişi tüketici kaydında gösterilmese de cihaz kaydı ve
  istemci/runtime gereksinimi ortadan kalkmıyor. Resmi consumer Local Proxy
  masaüstü istemci modudur; Cloudflare One Local Proxy ise ayrı Zero Trust
  özelliğidir ve MASQUE/HTTP/3/UDP kullanır. Ayrıntılar
  `docs/network-client-libraries.md` içinde.
- `python273/cf-warp-dialcontext` MIT v0.1.0 (commit
  `3484e0ac87debf38d585d771359d47c5f9e83326`) Windows testinde 0600 dosya modu
  beklentisi yüzünden başarısız oldu; yeni ve tek unsigned commitli resmi
  olmayan istemci olarak üretime alınmadı. `SlasshyOverhere/warp-sdk` MIT,
  commit `9007c319bfc6a1824669993575c5ae1a650313ae` offline short testlerini
  geçti ancak yeni/resmi olmayan; canlı kayıt yapılmadı, `go.mod`'a eklenmedi.
  Rotation API veya ayrı WARP device kayıtları 24 benzersiz çıkış kanıtı
  değildir; sağlayıcı kayıt limitlerini aşmak amacıyla toplu kayıt yapılmadı.
- `n0madic/go-tor-client` MIT commit
  `7a54ef6d2b7a62424167180f035c6afbfc72efa3` offline `go test -short ./...`
  geçti; proje kendi tanımında modern protokol altkümesine sahip minimal,
  resmi olmayan Go istemcisidir. Güvenlik/anonymity değerlendirmesi veya 24
  canlı Tor exit IP garantisi olmadığı için eklenmedi.
- WireGuard için yetkilendirilmiş peer/config veya 24 ayrı exit sağlayan
  altyapı verilmedi; WARP ve WireGuard ayrı kavramlardır (WARP istemcisi
  WireGuard tüneli kullanabilir, bu da bağımsız public exits sağlamaz).

### Dilim 52 doğrulama ve açık kabul ölçütleri

- Root `go build ./...` PASS. Derlenmiş service test binary'siyle
  `TestProxySource|TestRefreshProxySources|TestPublicProxyObservations|TestStartSlot|TestVPNGate|TestWave7VPNGate|TestPauseUnified|TestParseVPNGateProbeEgressIP` PASS;
  derlenmiş controller test binary'siyle `TestProxyHealth|TestProxyPoolCreate`
  PASS. Windows `go test` bazen test binary'si process tarafından kullanımda iken
  unlink hatası verdiğinden doğrulamada derleyip binary'yi doğrudan çalıştırma kullanıldı.
- UI'de `health.test.tsx`, `observed-tunnels.test.tsx` ve `public-lists.test.tsx`
  **3 dosya / 10 test PASS**; `bun run typecheck`, değişen altı dosyada `oxlint`
  ve `oxfmt --check` PASS.
- `git diff --check` PASS. Tam Go/frontend suite ve 24×5 canlı çıkış kabulü bu dilimde
  çalıştırılmadı/doğrulanmadı. `go build` çevrimdışı/derleme kanıtıdır, canlı
  VPN bağlantı kanıtı değildir.
- Hâlâ açık: Tor/WARP/WireGuard runtime entegrasyonu yok; VPNGate feed'in
  farklı IP sağlayacağı garanti edilemez; Psiphon egress'i kanal başına
  bağımsız 24 route olarak pinlenmiyor; 24 ayrı, gözlemlenmiş egress ve her
  kanal hedefinde per-IP başarı ölçütü sağlanmadı. SQLite fixture dışındaki
  MySQL/PostgreSQL migration çalıştırması da bu dilimde yapılmadı.

### Dilim 52 teslim kaydı

- Kod, araştırma notları ve bu audit güncellemesi `9b326fe3c34bc56fcadfca9a4b72e7e4e70fe0ae`
  (`feat(proxy): report measured VPNGate egress distinctly`) olarak `main`'e
  commit edilip `origin/main`'e push edildi; push sonrası `git ls-remote` SHA'sı
  ve yerel `HEAD` aynıydı. Bu teslim kaydı ayrı bir audit-only commit ile push
  ediliyor. Bu SHA ve push, açık kalan 24×5 canlı-IP veya eksik tünel türlerini
  tamamlanmış yapmaz.


## 2026-12-24 devam kaydı — 24 Aralık istek listesi, proxy/storage/SEO/i18n turu

Ayrıntılı madde-madde rapor: [docs/REQUEST-STATUS-2026-12-24.md](docs/REQUEST-STATUS-2026-12-24.md).

- Ortam: Windows host, Go 1.27.0, SQLite fixture'ları, Bun/Vitest; Docker daemon yok. Kullanıcının compose dosyası değiştirilmedi; privileged/host-network/ek container/mount/port yok; 429 için IP/kimlik döndürme yok; R02 için SMTP/RCPT enumerasyonu yok.
- **Proxy havuzu:** `GET /api/proxy-pool/public-lists` bağımsız sayfalı endpoint eklendi (`controller/proxy_pool.go`, `router/proxy_pool_router.go`); kanal detayı `include_public=0` ile hafif poll ediliyor, public listeler ayrı query'de. `service/proxy_public_lists.go` gözlemleri tek yapılandırılmış test aralığından eski satırları göstermiyor; `model.PublicProxyHealthBatch` batch boyutu 1024. UI'da kanal satırı canlı detay telemetrisiyle güncelleniyor; proxy test hatası `data.error` / yerelleştirilmiş sunucu hatası gösteriyor; iki tünel paneli aynı düzende. VPNGate watchdog `vpngateMaxConcurrentProbes=4` sıralı batch, `vpngateMaxReplacementsPerWatchdog=4` üst sınır, 2 ardışık hata ve 60 sn grace ile slot churn'ünü sınırlıyor. Psiphon runtime, `uploads/psiphon` yazılamıyorsa 0700 özel temp dizinine düşüyor; SHA-256/byte pinleme korunuyor.
- **Depolama:** `EnsureWritableStorageDir` `uploads` kökündeki yazılamayan dizini güvenli biçimde yanına taşıyıp yeniden oluşturuyor; ancak `uploads` kökündeki mevcut dosyayı asla yeniden adlandırmıyor, hatayı raporluyor (`TestPreflightUploadsStorageReportsBlockedUploadPath`). Önceki tam-suite başarısızlıkları bu ayrım yapılarak giderildi; watermark/video/Studio referans testleri PASS.
- **Relay/faturalama:** 429 artık kanal adı/ID'si sızdırmadan `provider rate limited` dönüyor ve diğer kanal/fallback modeline geçiyor (`controller/relay.go`); task 429 aynı şekilde. İlk token zaman aşımı reasoning/thinking ve tool-call parçalarını token sayıyor (`relay/helper/stream_scanner.go`). Kullanıcı yönetiminde `balance_type` ile wallet/tokens/requests ekleme-çıkarma-override; ePay success yanıtı ve provider eşleşmesi düzeltildi; redemption toast'ı tipe göre birim gösteriyor.
- **SEO:** `controller/seo.go` tek kaynak `supportedSEOLocales` (BCP-47 hreflang `en,tr,zh-CN,zh-TW,ja,fr,ru,vi`; sorgu kodları `en,tr,zh_CN,zh_TW,ja,fr,ru,vi`), canonical/x-default/hreflang ve sitemap alternates; `web/src/hooks/use-seo-meta.ts` dil değişiminde `document.title`, html lang, canonical ve alternate'ları güncelliyor/temizliyor; `languages.ts` eşlemeleri ve testleri PASS.
- **Web fetch / blog:** `controller/playground_fetch.go` yalnız 502/503/504'te ve Retry-After yoksa/<=2 sn ise bir kez retry; JS kabuğu için meta fallback + `requires_javascript: true`; renderer yolu `rendered:true`. Blog etkileşimli içerik/heredoc/API tester ve transparan örnek arka planları düzeltildi; sunucu-taraflı API tester `client`/`server` blok override'ı ve OPTIONS 204 destekliyor.
- **i18n:** Sekiz locale güncel; yeni 5 anahtar (`Captcha fallback order`, `First tried (default)`, `Move {{provider}} up/down`, `Proxy lists could not be loaded`) eklendi. `bun run i18n:sync`: tüm locale'lerde `missingCount=0, extrasCount=0, untranslatedCount=0`. Bot Protection sıralaması düz `role=list/listitem` satırlarına geçti.
- **Docker/kullanıcı:** Dockerfile root bootstrap yalnız `/data` sahipliği için, ardından `main.go` `service.PrepareRuntimeDataOwnership()` 10001:10001'e düşüyor; host/container dışı no-op. Silinen kullanıcı adları `_del_<12 rastgele alnum>` opak sonekiyle arşivleniyor (ID/zaman yok).
- **Doğrulama (bu tur):** `go test ./... -count=1 -timeout 600s` => **61 ok, 56 test yok, 0 FAIL, exit 0**. `go build ./...`, `relaykit` `GOWORK=off go build ./...`, `GOOS=linux CGO_ENABLED=0 go build ./...` ve `go test -c ./service` PASS. `bunx tsgo -b --pretty false` PASS. Değişen 58 TS/TSX'te oxlint 0 error, oxfmt --check PASS. Hedefli Vitest **16 dosya / 92 test PASS**. Tam Vitest: **163 dosya / 745 test PASS, exit 0** (748,92 sn, `--maxWorkers=2 --testTimeout=30000`); `bun run build` PASS (exit 0).
- **Engeller:** R02 `NOT_SUPPORTED`; R05/R43 production mount/disk kanıtı; R16 Linux renderer; R45 gerçek Linux izolasyon; R48 production hang; R29-R32 canlı 24 farklı çıkış IP'si, Tor/WARP/WireGuard entegrasyonu; MySQL/PostgreSQL migration ve gerçek sağlayıcı agent-UA matrisi. Ölçülmemiş 24 IP veya güvenlik garantisi iddia edilmedi.
- **Commit/push:** Kod, testler ve bu rapor tek `main` commit'inde toplandı ve `origin/main`'e push edildi; uzak `refs/heads/main` SHA'sı push sonrasında `git ls-remote origin refs/heads/main` ile doğrulandı ve final raporda kaydedildi.

## 2026-12-29 — Round 5 devamı: prompt modelleri ve Deepgram kabulü

- Round 5 tabanı `490c2f9`; bu turdaki değişiklikler henüz commit/push edilmedi.
  Compose, privileged, host-network ve izolasyonsuz yürütme değişmedi; subagent kullanılmadı.
- Prompt modelleri backend + yönetici promptunu önce, özgün görünür modeli promptsuz
  sonra, genel relay fallback'i en son dener. Protokole uygun tek raw gövdeden yeni
  typed request türetilir; istemcinin talimatları, cache kontrolleri ve tool tanımları
  korunur. Prompt hazırlığı token/karakter tahmini ve rezervasyondan önce; backend
  etkinleştirmesi ilk muhasebeden sonradır. Görünür modelin fiyatı, billing mode'u,
  fonlama/kupon alias'ları sabit kalır. Sunan model provider/tool/log kimliği olarak kalır.
- Gerçek Distribute→Relay→loopback regresyonları backend erişimini, geri dönüşte
  prompt kaldırılmasını, BYOG/deployment/affinity ve hosted fine-tune çakışmalarını,
  ücretli giriş/çıkış/istek/karakter fiyatlarını doğrular. API anahtarı harcama
  sınırı cüzdanla ödemede de zorunludur; boş token/istek havuzu dolu cüzdanı engellemez.
- Deepgram synchronous `/v1/listen` ve `/v1/speak`, Token auth, raw audio/JSON
  dönüşümü, seçenekler, zenginleştirme, subtitle ve response bütünlüğü uygulanır.
  Bozuk/yarım upstream yanıtı istemciye yazılmaz ve billable kullanım döndürmez.
  Beş özgün 250 ms sessizlik fixture'ı WAV/MP3/FLAC/Opus/AAC testlerinde kullanılır;
  çalışma anında FFmpeg gerekmez. WAV/FLAC/Opus/AAC yapısal sınamaları tam decoder
  değildir. Ses süresi video görevlerinin 3600 saniye tavanına kırpılmaz; taşmalar
  checked quota dönüşümüyle audit edilir. Ayrıntılar: [Deepgram](docs/deepgram-channel.md).
- Expanded kabul komutu: `go test ./common ./service ./relay/helper ./relay/common
  ./relay/channel/deepgram ./controller -run 'TestAudio|TestDeepgram|TestSpeech|TestPrompt|TestPaidPrompt|TestModelWindow|Test.*Fallback|TestLateTieredBilling|TestBilling.*Wallet|TestVideo.*Wallet' -count=1 -timeout 180s`
  PASS (`round5-audio-prompt-acceptance-fixed.log`, controller 1.196 s).
- Filtreli service koşumunun iki fixture kusuru ayrıca giderildi: referral testinin
  soft-delete'i UNIQUE boş `aff_code` bırakıyordu; normal `model.InitDB()` yerine
  doğrudan DB açılması quoted kolonları hazırlamıyordu. Minimal iki-test koşumu
  önce FAIL oldu. Üretim billing mantığı bu fixture onarımı için değiştirilmedi.
  Son filtresiz `go test ./service -count=1 -timeout 180s` PASS (14.087 s), root
  `go build ./...` ve bağımsız `relaykit` `GOWORK=off go build ./...` PASS.
- Bu kanıtlar Windows/SQLite ve loopback/mock sınırındadır. Canlı Deepgram,
  Discord, NVIDIA entitlement, AA credential ve tünel/production kabulü değildir.
  Birleşik varyantlar, tam son test/build/browser, temizlik ve teslim henüz
  açıktır; bütün Round 5 tamamlandı denmiyor.

### Round 5 — tek kullanıcı arşivi ve kalan test kapıları

- Arşiv ZIP/TAR/TAR.GZ, iki izin + kesin üst rol, release öncesi fail-closed
  audit, 46 sahipli veri kümesi ve İngilizce ayrı usage/payload TXT dosyalarıyla
  yerelde doğrulandı. Saklanan request/tools/response korunur; tarihsel 256 KiB
  response cap, redaction, sır/ikili dosya/başka hesap verisi hariç tutma ve
  snapshot olmama manifestte açık. RAR/7Z desteklenmez. Tamlık ve limitlerin
  ayrıntısı [güncel rapor §18.2](docs/REQUEST-STATUS-2026-12-24.md#182-tek-kullanıcı-arşivi--verified_local-saklama-sınırlarıyla).
- Tek hazırlama+indirme slotu, 20 dakika, 2 GiB input ve geçici+output disk,
  16 MiB/payload, 100.000 entry; limitte partial export yok. Sahiplik, bounded
  SQL, ayrı LOG_DB ve symlink confinement testleri; Linux sekiz top-level arşiv
  testi + alt senaryolar SKIP olmadan PASS. Router son arşiv koşusu 5.884 s PASS.
- UI 3 dosya/25 test PASS; sandbox Chromium production-component/CSS ve
  sentetik local HTTP ile 15 check/14 screenshot/zero page error PASS.
  8 dil, dar/kısa/dark layout, üç format, klavye/odak, hata/retry ve lifecycle
  iptalleri sınandı. Canlı hesap veya production entegrasyon kanıtı değildir.
- Aepi task poll ve media upload'da kalan relay cooldown çağrıları düzeltildi;
  Aepi 429→ikinci explicit poll testi .172 s PASS. System-fetch cooldown sürer.
  Service in-memory DB lifetime şema kaybı minimal FAIL→PASS ile test-only
  onarıldı, filtresiz service 30.366 s PASS. Son karma controller koşusu async
  risk goroutine/fixture cleanup panic'iyle FAIL; tam backend henüz yeşil değil.

### 29 Aralık — son kullanıcı kapsam değişikliği ve teslim kaydı

- Kullanıcı uzun test/screenshot turunu kaldırdı; kalan işlerin ardından derleme,
  kısa Go kontrolü, push ve ayrıntılı rapor istedi. Yeni full/browser/Linux/sandbox
  kabulü yapılmadı; önceki başarısız full sonuçları PASS'a dönüştürülmedi.
- Birleşik model backend+UI tamamlandı; sıralı varyant/anahtar/context, publication,
  fiyat/erişim kimliği, JSON/multipart immutable/replayable protokol ve gerekli
  image validasyonu düzeltildi. Ordinary pinned upstream retry politikası korunur.
- Nil ChannelMeta hata metriği panic'i FAIL→PASS ile düzeltildi. Son kısa karma
  Go 10 pakette PASS; ayrı Discord bot .610 s PASS; ek model/perf .100/.073 s PASS.
  Root ve bağımsız relaykit build PASS, frontend typecheck+production build PASS;
  sekiz dil sync 0 missing/extras/untranslated. Yeni UI kısa koşumları 12+28 test.
- Lint baseline HEAD59/mevcut54 eski hata; genel lint yeşil değil. Yeni bulgular
  düzeltildi; ilgisiz hook/FastRefresh refactor'ı yapılmadı. Geçici üç harness/test
  dosyası temizlendi ve arşiv fixture server kapatıldı. Compose/privileged/hostnetwork
  ve izolasyon kısıtları korundu; subagent yok.
- Sandbox kapsamı, tüm Deepgram ürün ailesi ve canlı dış entegrasyonlar tamam
  sayılmaz. Ayrıntılı 29 maddelik Türkçe rapor:
  [ROUND5-DELIVERY-2026-12-29.md](docs/ROUND5-DELIVERY-2026-12-29.md).

## 30 Aralık — Round 6 yeniden açılan hatalar ve genişletilmiş istek

- Güncel kullanıcı listesi önceki kısa test tercihini kaldırır: ekran görüntülü
  son kullanıcı kabulü, i18n, commit/push ve uzun rapor isteniyor.
- Yeni kapsam/36 kabul satırı:
  [ROUND6-ACCEPTANCE-2026-12-30.md](docs/ROUND6-ACCEPTANCE-2026-12-30.md).
- Başlangıç `8db7645`, temiz `main`; önceki Round 5 raporu yeni hata bildirimlerini
  geçersiz kılmaz. Bu turda kullanıcı en çok yedi alt ajana açıkça izin verdi.
- Sandbox için kullanıcının tam izole OS/ağ/paket kurulumu/chat kalıcılığı/toplam
  kaynak/host bilgisi izolasyonu isteği kaydedildi. Compose/privileged/host-network
  veya izolasyonsuz yürütmeyle bu isteğin karşılandığı iddia edilmeyecek.

### Round 6 — ana oturum ara doğrulaması

- Legacy fallback selector kaldırma, miras listenin Chat'e atomik taşınması ve
  başarısız kayıtta draft korunması: önce 6 FAIL / 2 PASS, sonra 9/9 PASS;
  etkilenen frontend lint başarılı. Sekiz dilde yeni açıklama var; bu turdaki
  tüm ajan çevirileri henüz entegre edilmedi.
- WARP güvenli iptal/drain/Stop sırası ve arka plan tünel bakımı için son
  karma odaklı service komutu `2984899`: **PASS (.446 s)**. Tam komut ve
  sınırlar [Round 6 kabul kaydında](docs/ROUND6-ACCEPTANCE-2026-12-30.md#güncel-doğrulama).
  Canlı WARP timeout nedeninin bulunduğu veya saatlerce production tünellerinin
  izlendiği iddia edilmiyor.
- Cache incelemesinde ilk bootstrap kanalının fiyat çarpanını atlaması,
  pending retry yollarının aynı eksikliği ve nötr retry kanalında eski indirimin
  kalması bulundu. Runtime/yayın lookup artık ortak geçerli exact/lowercase/*/
  default seçimini kullanır. Ücretli handler ve tiered regresyonları önce
  `2992273` FAIL, onarım sonrası `2993491` dört pakette PASS (.712/.443/.200/.357 s).
  Her denemede nötr 1 dahil çarpan yenilenir; promptta görünür model kullanılır.
  Tiered tahmin/settlement çarpanı rounding/saturation öncesinde uygular; cache
  yalnız bir kez çarpılır, bağımsız tool surcharge indirilmez. Özgün expression
  ve grup audit'i korunur. Per-call/asenkron task yeniden fiyatlandırma ve
  submit-sonrası ayarlama için ek trace/regresyon sürüyor; genel kabul kapanmadı.
- Yedi ajanın alanları ve ortak migration/router/çeviri entegrasyonu sürüyor;
  hiçbir Round 6 commit/push veya tam-suite/SS kabulü henüz tamamlanmadı.
  Tarayıcı bağlantısı yokluğu OpenRouter SS araştırmasını engelledi. Tarihsel
  eksik payload/IP'ler veya resmi belgesi bulunmayan ödeme protokolleri uydurulmaz.

## 31 Aralık 2026 — Round 6 ortak entegrasyon ve teslim

Bu bölüm yukarıdaki 30 Aralık ara durumunu günceller. Başlangıç HEAD
`8db764555a5f377daac31cdd859f923ec9ffaff2`; yedi alan ajanının teslimi alındı.
OpenCode'den Codex'e geçişte persistent araç yoktur; eski task kimlikleri
yeniden açılmadı. Codex'teki iki sınırlı kapanış görevi yalnız belgeler ve
salt okunur doğrulama içindir. Son kullanıcı düzeltmesi gereği yeni ayrıntılı
test ve SS/browser kabul turu başlatılmadı; mevcut sonuçlarla rapor ve push
isteniyor. Önceden tamamlanan 62 yerel JPG, dört OpenRouter PNG
ve blog PNG'si korunur; [görüntü indeksi](docs/screenshots/round6-local/README.md).

### Ortak uygulama sonucu

- **Model ve ranking:** AA resmi/site fiyat, TPS ve TTFT karşılaştırması;
  P50/P75/P90/P95/P99; yalnız seçili comparison satırına site ölçümü; model
  bazlı AA kapatma; status provider/component ve input/output modalities
  kaydı; bilinmeyen availability saatlerini `null` bırakma ve doğru Try
  yönlendirmesi tamamlandı. OpenRouter canlı araştırması dört referans PNG
  ile belgelendi; yerel ranking doğru toplam/dönem, arama, share ve pagination
  kullanır. AA fixture 14/14 test ve SS 53–61 kaydı başarılıdır.
- **Relay ve ücret:** exact/lowercase/*/default kanal çarpanı her attempt'te
  yenilenir; cache tek kez, tiered ücret rounding/saturation öncesi çarpılır.
  Ham per-call tabanı, MJ quota, patched/remix ve pahalı retry öncesi reserve
  korunur. Distinct uygun anahtarlar, ayarlı retry turu, uzun prompt, combined
  mapping ve heartbeat sonrası yanlış 499/fallback regresyonları onarıldı.
- **Deepgram:** sekiz native HTTP/WS route, Voice Agent, gateway kontrollü
  async callback ve sahip+token kontrollü job route'u merkezi router/migration
  ile bağlıdır. Callback random path token + Basic secret, hash saklama,
  request-ID korelasyonu ve terminal CAS kullanır; sağlayıcı dijital imzası
  değildir. 72 saat expiry/saatlik purge ve private no-store uygulanır.
  Native flat ücret kabul edilmiş upstream ID sonrasında settle edilir;
  callback failure otomatik iade oluşturmaz, belirsiz submit reconciliation
  gerektirir. 15 native ve ek callback/router/migration/retention testleri geçti.
- **Blog ve sandbox:** blog grant'i yayımlanmış hedef/yöntem/reader/revision'a
  bağlıdır; SSRF, credentialless/opaque origin, CORS ve erken body sınırları
  korunur. Gerçek Chromium reader 7/7 ve gerçek Gin blog kabulü başarılıdır.
  Ayrı Debian runtime ve WSL cgroup delegation ile gerçek OS, ağ, pip/npm,
  guest root, chat kalıcılığı/ayrımı ve kaynak limitleri doğrulandı. Ortak
  kernel host kapasitesini yine açığa çıkarabildiğinden tam gizlilik kapanmadı.
- **Discord, hesap ve medya:** isimli/guild bağımlı selector, owner-only
  sayfalı wizard, reply-only geçmiş, anonim username/72 saat journal/fence
  temizliği; targeted mail, self-delete, suspicious cluster, distinct-account
  redemption ve referral entegrasyonu tamamlandı. Gerçek relay payload capture
  abuse observer'dan ayrıldı; 270 KiB agentic geçmişte beş mesaj korundu.
  Whisper playback, SSE audio, görsel, task video, sahipli download, arşiv IP
  ve uzun/cancellable kanal testleri yerel regresyonlarla doğrulandı.
- **Ödeme ve bağış:** PayGate.to/NOWPayments/ePayVista ile EPay, Stripe, manuel
  kripto ve dokuz hosted bağış yolu bağlıdır. Ortak minimum backend'de yukarı
  cent'e yuvarlanır; EPay merchant tutarı USD diye gösterilmez. Donation-only
  muhasebe, sıfır wallet quota, owner/UUID idempotency, encrypted binding,
  exact amount/environment/receipt ve crypto TxClaim transaction kontrolleri
  uygulanır. Direct Link/Shopier manuel inceleme gerektirir. CryptoNow eksik
  resmi merchant sözleşmesi nedeniyle kapalıdır; gerçek tahsilat denenmedi.

### Son doğrulama ve kanıtın sınırı

| Kontrol | Gözlenen sonuç |
| --- | --- |
| Tam Go suite | `r6-wsl-latest.log`: Linux/WSL'de 62 testli paket PASS, 56 testsiz paket; FAIL/panic 0. controller 78.575s, model 14.747s, router 15.670s, service 191.489s |
| Statik/build | Linux `go vet -p 2 ./...`, Windows `go build -p 2 ./...` ve bağımsız `relaykit` için `GOWORK=off go build ./...` PASS |
| Sandbox gerçek Linux | `r6-worker-accept.log`: sekiz üst seviye PASS ve systemd success; ayrı izolasyon koşumunda 42 PASS |
| Frontend build/typecheck | Son AA değişiminden sonra `r6-frontend-final.log` 39.6s; 65199.4 kB / gzip 18847.8 kB, typecheck dahil PASS |
| Frontend biçim/lint | 128 TS/TSX format PASS; Codex tekrar lint: 0 error / 18 warning, exit 0 |
| Tam frontend ilk Codex suite | 207 dosyada 206 PASS/1 FAIL; 998 testte 997 PASS/1 FAIL, 2096.19s. Tek hata mail kampanyasının varsayılan 1 saniyelik UI beklemesiydi; değişmeden odaklı koşum 2/2 PASS |
| Mail regresyonu | Testte koşullu bekleme 5 saniye ve polling fixture'ı tamamlandı; kampanya/alıcı filtresi 2 dosya/4 test, typecheck ve dosya lint/format PASS |
| Son frontend tekrarının sınırı | Dört thread ile tam tekrar, uzun prompt testinin bağış ayarları GET'i tamamlanmadan disabled kayıt düğmesine tıklaması görülünce durduruldu. Test, kontrollü Promise ve enabled beklemesiyle düzeltildi; uygulama kodu değişmedi. Son iki dosyanın değişiklik sonrası 18:14:58 Vitest cache kaydı `failed:false`; runner bitiş özeti/exit kodu alınamadı. İki dosyada doğrudan lint/format ve son `bun run typecheck` PASS |
| Sekiz dil | 10.713 root key × 8; HEAD'e göre 189 yeni / bir kaldırılmış key, missing/extras/yeni çeviri ve placeholder farkı 0 |
| Dosya/Git | 250 değişen Go dosyasında gofmt temiz; 485 dosyalık staged diff temiz. 418 metinde strict UTF-8/BEL/U+FFFD/NUL sorunu 0, 67 binary yalnız kabul görüntüsü; geçici binary/DB/log/gerçek credential adayı 0. Compose ve worker/desktop değişmedi; ref kontrolü Git tesliminde kaydedilir |

Go tam koşumu yalnız cross-compile değildir; `r6-wsl-test.py` gerçek Linux
binary'lerini WSL'de çalıştırdı. Codex'te Python PATH'te olmadığı için bitmiş
günlükler incelendi. Kesilmiş `r6-vitest-latest.log` bitiş özeti içermediğinden
tam test kanıtı sayılmadı; yeni Codex koşumu esas alınır. Windows vet'in yedi
`unsafe.Pointer` bulgusu değişmemiş worker/desktop dosyalarındadır. Genel
frontend lint/format borçları bu teslimde sıfırlanmış gibi raporlanmaz. Genel
protected-header format script'i dosya argümanını filtrelemediğinden tüm repo
borçlarını gösterdi; check modunda içerikler geri yüklendi. Doğrudan değişen
test dosyasına `oxfmt --check` PASS; uygulama kodunda yeni değişiklik yoktur.

Kullanıcının son talebiyle yeni kapsamlı test koşumu yapılmadan teslim edilir.
R6-35, yeni tam frontend suite sonucu eksiksiz başarılı olmadığı için PARTIAL
tutulur; tamamlanmış ilk Codex koşumunun 997/998 sonucu ve sonraki odaklı
kanıtlar birlikte korunur. İptal edilmiş tekrar tam-suite PASS sayılmaz.

### Tam kabul için kalanlar

- R6-19 production Studio 401 nedeni için gerçek proxy/header/deployed binary
  incelemesi; yerel login/session zinciri bildirilen olayı açıklamıyor.
- R6-21 canlı WebSocket capture ve tüm provider formatları. Hiç saklanmamış
  veya redacted/truncated tarihsel payload/IP/ölçüm yeniden oluşturulamaz.
- R6-22 gerçek production Docker/pinned image kabulü ve microVM düzeyinde host
  gizliliği. WSL cgroup testleri bu iki koşulun yerine geçmez; compose aynı.
- R6-24 CryptoNow resmi merchant sözleşmesi ve tüm sağlayıcılarda canlı yetkili
  interoperability. Discord/Deepgram/NVIDIA/AA, merchant olumlu callback ve
  saatler süren production tünel kabulü yapılmadı.
- MySQL/PostgreSQL runtime migration/concurrency, çok instance ve hedef
  production depolama/ağ politikası ayrıca doğrulanmalı.

Madde bazında durum ve örnekler [Round 6 kabul](docs/ROUND6-ACCEPTANCE-2026-12-30.md)
ve [teslim raporunda](docs/ROUND6-DELIVERY-2026-12-31.md); işletim önkoşulları
[deployment notlarında](docs/ROUND6-DEPLOYMENT-NOTES.md) tutulur.

### Git kapanış kaydı

- Round 6 kodu, testleri, araştırma ve kabul belgeleri
  `85054ddfba2076aa9953f44d865c4fdf50e23064`
  (`feat: deliver round six gateway, billing, models and dashboard updates`)
  ile main'e commit ve origin/main'e push edildi: 485 dosya, 43.812 ekleme,
  4.109 silme.
- Push sonrasında HEAD, origin/main ve `git ls-remote --heads origin main`
  aynı SHA'yı verdi; çalışma ağacı temizdi. Compose ve worker/desktop
  değişikliği yoktur. Bu gözlenen teslim kaydı ayrı belge commit'ine alınır;
  son ref kullanıcıya sohbet raporunda verilir.
- R6-36 VERIFIED_DELIVERY; R6-35 yeni tam frontend PASS kanıtı bulunmadığından
  PARTIAL. Kullanıcı yeni ayrıntılı test/SS turunu kaldırdı. Yukarıdaki
  production/altyapı/sözleşme eksikleri Git teslimiyle kapatılmaz.


## Round 7 kapanış — 33 onarım, üretim düzeltmesi ve teslim (1 Ocak 2027)

Bu bölüm önceki Round 6 kayıtlarını geçersizleştirmez; sonraki 33 maddelik kullanıcı geri bildirimine aittir. Kullanıcı normal subagent işini ve kapsamlı SS/tam-suite turunu kaldırdı. Çalışma ana ajan tarafından yapıldı. Ayrıntılı madde tablosu, mapping örneği, ödeme kaynakları ve gerçek sınırlar [Round 7 raporunda](docs/ROUND7-REPAIRS.md).

- Blog public-origin ve admin draft-preview grant onarıldı; SSRF/reader/revision/method sınırları korundu. Framing yasakları kaldırılmadı.
- Studio dashboard auth, agent/stream/tools ilk kanal seçimi ve Responses-only uyumluluğu onarıldı. Gerçek Aepi anahtarı doğrudan 401; Sub2API resmi istemci şartıyla 403 verdi. Bu dış retler çözüldü sayılmaz.
- Proxy pool 831k+ envanter için SQL summary, bounded seçim/listeleme ve indeksler kullanıyor. Gerçek WARP testlerinde yalnız giden UDP görüldü; bağlantı kurulamadı.
- İstek header allowlist, son attempt, downstream499 metrik ayrımı, prompt alias katalog/group/provider/fiyat mirası, video çözünürlük USD/s tarifesi ve remix mirası eklendi.
- Model/AA/modality/status selector/bağış switch düzeni, görünen model adları, AI destek etiketi ve 11 yeni metin × 8 dil tamamlandı. Sıfır gözlemli model özeti kullanıcı tercihiyle %100 yeşil; ölçülmüş tarihçe boşlukları null.
- Discord yalnız-mention selamlama, AI kanalında kullanıcı+kanal geçmişi, display name, embed boş satırı ve terminal medya temizliği düzeltildi; canlı Discord üretim kabulü yapılmadı.
- Dört sağlayıcı üst sekmelere taşındı; doğru cryptnow.io v2 imzalı invoice/response/webhook sözleşmesi uygulandı. Direct Link doğrulanmış HTTPS hedefini doğrudan açıyor. Gerçek merchant ödemesi yapılmadı.
- .env.example ve renderer host/service/AppArmor örnekleri genişletildi. docker-compose.yml değişmedi.

### Üretimde gözlenen sonuç

Public https://pixrouter.com/api/status HTTP200/success=true/version r7-31c5425f6021. Son container c1760aca51a5, pixrouter-api:r7-31c5425f6021, restart0. Binary SHA256: 31c5425f60212facb42d2640898c13100b9af5ee6bac679091cf0e4e7aec9e8d. Orijinal container/image ve 796330163-byte SQL gzip root-only /opt/pixrouter-r7/backups/20261231T212317Z altında korunuyor.

| Gerçek API / kontrol | Gözlenen sonuç |
| --- | --- |
| Statistics 30d refresh | 7.166s; HTTP200/success=true, 213977 consume, 31 bucket |
| Statistics aynı görünüm cache | 0.004s; HTTP200/success=true |
| Sandbox Python | 0.523s; bwrap exit0, guestUID0; host /data ve Docker socket görünmüyor |
| Web reader render | 6.541s; rendered=true, 2540byte |
| Proxy listesi önceki R7 image | 0.021s; HTTP200/success=true |
| Süreç / servis / log | API UID/GID10001, CapEff0; renderer active; son150 satırda panic/statistics deadline yok |

Statistics gerçek kök nedeninde büyük logs.other payload alanının CASE içinde okunması 45s+ sürdü. Ana tarama hafif sütunlara, BYOG dar sorguya ayrıldı; MySQL zaman indeksi zorlandı. 20s DB context, 250k key bütçesi, iki compute slotu ve cache/singleflight korumaları tutuldu. Son SQLite controller testi boş grup sütunu quoting hatasını da yakalayıp güvenli helper ile düzeltti.

Sandbox private-container cgroup bootstrap ve dar host AppArmor profiliyle gerçek üretim Docker kurulumunda çalıştı. Container host-network/privileged ayarları önceden vardı ve korundu; container seviyesinde unprivileged kurulum denmez. Ortak kernel sysinfo üzerinden host toplam kapasitesini açığa çıkarabilir; tam host gizliliği/microVM gereksinimi (#33) TAMAMLANMADI. Renderer APIye Docker socket vermeyen özel Unix socket ve izole pinned browser worker kullanır.

Geçici doğrulama PAT yalnız NULL alana CAS ile atandı ve finally içinde kaldırıldı. Son gözlem: NULL=true ve private marker yok. Mevcut parola/session, WARP identity ve kanal anahtarları değiştirilmedi. CasaOS yeniden oluşturma işleminde yeni socket/env/mount ayarlarının korunması gereği Round7 raporunda kaydedildi.

### Odaklı doğrulama ve Git teslimi

- Go son odaklı altı paket PASS: middleware0.212s/controller7.964s/relay-helper1.149s/model0.673s/service0.850s/Discord0.741s.
- İstatistik son model1.858s/controller3.402s PASS; BYOG ve tarih/kanal/model/grup/user/excluded-user filtreleri SQL summary/series ile eşleşti. Prompt alias mirası ve video remix/ücret regresyonları ayrıca PASS.
- Frontend beş dosyada toplam38 test PASS: ilk birleşik koşumdaki AA beklentisi düzeltildikten sonra AA14 ayrıca PASS, diğer dört dosyada24 PASS. İlk hatalı log tek başına 38PASS kanıtı sayılmaz.
- Son typecheck ve build:check PASS; 34 değişen TS/TSX format PASS, oxlint0error/32warning. Tüm repo lint veya yeni tam-suite PASS iddiası yok.
- Son Linux/amd64 CGO0 Go1.26.1 binary build PASS ve remote SHA256 eşit. Değişen63Go dosyası gofmt temiz. 113 değişen/yeni metinde strictUTF8/BEL/NUL/replacement/private-key-block taraması temiz.
- Yeni kapsamlı SS veya tam-suite başlatılmadı. Gerçek merchant/Discord/ücretli medya kabulü ve tüm-provider garantisi yok.
- Bu kapanış kaynak, test ve host dağıtım notlarıyla birlikte main üzerinde commit/push teslimine dahildir; gerçek son ref ve temiz çalışma ağacı sonucu kullanıcı yanıtında verilir.
