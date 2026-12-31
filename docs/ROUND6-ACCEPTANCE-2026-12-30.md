# Round 6 — 30 Aralık 2026 kabul ve devam kaydı

Başlangıç: `8db764555a5f377daac31cdd859f923ec9ffaff2`, temiz `main`.
Kapsam: oturum kaydı `2972713–2972718` ve ardından verilen en çok yedi
eşzamanlı alt ajan izni. Yedi alanın teslimi alındı ve ortak ağaca birleştirildi.
31 Aralık'ta çalışma OpenCode'den Codex'e taşındı; persistent araç kayıtları
yerine bu belge, alan belgeleri ve yerel doğrulama günlükleri kullanılıyor.
**Son kullanıcı düzeltmesi: yeni ayrıntılı test ve ekran görüntüsü turu istenmiyor;
mevcut sonuçlarla ayrıntılı rapor, commit ve push isteniyor.** Daha
önce alınmış 62 yerel JPG, dört OpenRouter PNG ve bir blog kabul PNG'si korunur.
Eski Round 5 etiketleri bu turdaki bildirilen hataları kapatmaz.

## Değişmeyen sınırlar

- `docker-compose.yml` değişmez. Host ağ, privileged, izolasyonsuz kod çalıştırma
  veya host üzerinde ayrıcalıklı fallback eklenmez.
- Gerçek veriler, kullanıcı çalışması, yüklemeler ve veritabanları korunur.
- Sekiz dil: en, tr, zh, zh-TW, fr, ru, ja, vi.
- Eksik tarihsel payload/IP/ölçüm uydurulmaz. Gerçek istemci iptali ile deneme
  iptali, sağlayıcı hatası ile gateway yetkisi ayrı doğrulanır.
- Gerçek ödeme veya toplu/kişisel mail gönderimi kabul testi bahanesiyle yapılmaz.
- Resmi belgede bulunmayan sağlayıcı protokolü, sandbox veya ürün desteği
  tahmin edilerek etkin gösterilmez. Canlı erişim gerektiren kontroller belirtilir.

## Kabul listesi

`VERIFIED_LOCAL` yalnız belirtilen yerel davranışı doğrular. `PARTIAL` satırının
uygulanmış bölümleri testlidir; yazılan eksik kapsam tamamlanmış sayılmaz.
`BLOCKED` satırında tam kullanıcı koşulu için ek altyapı veya dış erişim gerekir.
Canlı merchant/provider/deployment kabulü yapılmış gibi etiket kullanılmaz.
Madde bazında ayrıntılar: [31 Aralık teslim raporu](ROUND6-DELIVERY-2026-12-31.md).

| ID | İstenen sonuç | Son durum ve kanıt |
| --- | --- | --- |
| R6-01 | Blog server iframe/fetch ve SSRF korumalı proxy | VERIFIED_LOCAL — hedef/yöntem/reader/revision grant'i; gerçek Gin + Chromium; alan belgesi ve blog PNG |
| R6-02 | Playground JS render okuması | VERIFIED_LOCAL — bounded renderer, iptal/timeout/hata ayrımı; Chromium renderer 7/7. Her dış sitenin her zaman okunması garantisi yok |
| R6-03 | AA resmi/site fiyat-hız ayrımı, bilgiler, model bazlı kapatma | VERIFIED_LOCAL — üst kartlar ve yalnız seçili karşılaştırma satırı; P95 TPS/TTFT; SS 53–61, 14 AA testi |
| R6-04 | Status sağlayıcısı/bileşeni ve availability | VERIFIED_LOCAL — yedi public katalog, unknown=null, site request-success ve resmi incident-free ayrımı; SS 03–10 ve 59–60 |
| R6-05 | Kanal çarpanının cache fiyatlarına uygulanması | VERIFIED_LOCAL — bootstrap/retry/nötr kanal, tiered/task/MJ ve pahalı retry rezervasyonu; ücret regresyonları |
| R6-06 | P50/P75/P90/P95/P99 ve performans tutarlılığı | VERIFIED_LOCAL — latency/throughput yüzdelikleri; availability yüzdelik olarak uydurulmaz; SS 03, 53, 56–57 |
| R6-07 | Grafikler, modalities, Try, tam/küçük ekran | VERIFIED_LOCAL — save/reload, gizli/kapalı hedefler, doğru Studio/Playground; SS 01–10, 31–34, 59–61 |
| R6-08 | OpenRouter araştırması ve ranking | VERIFIED_LOCAL — canlı araştırma + dört referans PNG; yerel quota_data, doğru toplam/dönem, arama/pay/sıralama; SS 39–44 |
| R6-09 | WARP bring-up timeout | VERIFIED_LOCAL — cancel/drain sonrası tek Stop, bağlama bağlı probe; canlı production olay nedeni ve uzun süre testi açık |
| R6-10 | Discord guild koşulu, isimli seçiciler, dil/embed | VERIFIED_LOCAL — 11 guild bağımlı alan disabled, kanal/rol isimleri, dil/reset; SS 23, 26–27 |
| R6-11 | Busy ve owner-only sayfalı wizard | VERIFIED_LOCAL — owner/guild/channel/revision, busy cleanup ve medya seçenekleri bot regresyonlarında; canlı guild kabulü açık |
| R6-12 | Mention temiz geçmiş, yalnız reply ile devam | VERIFIED_LOCAL — reply zinciri ve yeni mention testleri; canlı Discord oturumu açık |
| R6-13 | Anonim medya username/72 saat silme | VERIFIED_LOCAL — journal, tombstone/write-fence, ortak dosya koruması ve restart/expiry testleri; gerçek 72 saat beklenmedi |
| R6-14 | Farklı key'ler, ayarlı retry turu, cooldown yok | VERIFIED_LOCAL — boş/disabled key dışlama, request-local distinct denemeler; relay/model regresyonları |
| R6-15 | Prompt selector araması ve uzun prompt | VERIFIED_LOCAL — aramalı combobox ve geniş metin migration'ı; SQLite restart PASS, MySQL runtime açık |
| R6-16 | Deepgram eksik ürünleri | VERIFIED_LOCAL — sekiz native HTTP/WS route + Voice Agent + async callback/job; 15 native test ve ek async/router/retention testleri. Canlı entitlement açık |
| R6-17 | Quick Action sonrası tek serbest hesap | VERIFIED_LOCAL — normal izinli hesabın yeniden suspended-account ihlali olmaması; hesap regresyonları |
| R6-18 | Combined + mapping/context/public alias | VERIFIED_LOCAL — explicit varyant önceliği, context/ordered key ve görünür fiyat/erişim kimliği; gerçek relay regresyonları |
| R6-19 | Studio gateway authentication | PARTIAL — gerçek yerel login/session→gateway→RelayTask→Aepi başarılı; bildirilen production 401 yeniden üretilemedi, proxy/header/binary incelemesi açık |
| R6-20 | Arşiv selector ve IP | VERIFIED_LOCAL — ortak ZIP/TAR/TAR.GZ seçici ve saklanmış IP; SS 12, TXT/export testleri. Eski boş IP geri üretilemez |
| R6-21 | Sağlanan agentic geçmiş ve çoklu medya | PARTIAL — 270 KiB/5 mesaj, Whisper playback, görsel, SSE audio ve task video doğrulandı; canlı WS ve tüm provider formatları kanıtlanmadı |
| R6-22 | OS/ağ/paket/kalıcılık/kaynak/host gizliliği | BLOCKED — WSL gerçek namespace/cgroup 8/8 + izolasyon 42 test PASS; production Docker ve microVM düzeyi host gizliliği tamamlanmadı |
| R6-23 | Uzun kanal testi ve satır iptali | VERIFIED_LOCAL — 3/5/8/15 dakika bütçeler, UI 16 dakika, AbortSignal→provider iptali; SS 28–30 |
| R6-24 | PayGate.to/NOWPayments/CryptoNow/ePayVista | PARTIAL — üç doğrulanmış adaptör + resmi desteklenen sandbox ayrımı; CryptoNow merchant sözleşmesi olmadığı için kapalı, canlı merchant kabulü açık |
| R6-25 | Pricing ilk yükleme sıçraması | VERIFIED_LOCAL — kararlı popülerlik sırası ve kalıcı metadata ID; SS 01 ve pricing testleri |
| R6-26 | Aktif sağlayıcılarla bağış/minimum/kripto | VERIFIED_LOCAL — form/banner/recovery, üç yeni + EPay/Stripe/manual crypto + dokuz hosted yol; tüm minimumlar backend'de; SS 18–22, 45–52. Canlı tahsilat yapılmadı |
| R6-27 | Self-delete adında _del soneki olmaması | VERIFIED_LOCAL — public ad yerine arşiv kimliği, tekrar kayıt ve restart testleri |
| R6-28 | Legacy genel fallback seçicisini kaldırma | VERIFIED_LOCAL — Chat mirası, başarılı atomik clearing ve başarısız draft koruması; 9/9 regresyon, SS 24 |
| R6-29 | Sayfadan bağımsız Psiphon/VPNGate | VERIFIED_LOCAL — bounded background maintenance/recovery; canlı saatler süren deployment kabulü açık |
| R6-30 | Sabit alıcılı hedefli mail | VERIFIED_LOCAL — izin/üst rol, restricted/deleted istisnası yalnız hedeflide; SS 11. Gerçek SMTP gönderilmedi |
| R6-31 | Redemption 1/5/0 ve hesap başına tek kullanım | VERIFIED_LOCAL — distinct-account ledger, limit dolumu/silme/yarış ve migration; SS 16 |
| R6-32 | İki referral ödülü, inviter/invitees ve popup | VERIFIED_LOCAL — iki sahipli API, iki satır + sayfalama; SS 13–15 |
| R6-33 | Kullanıcı detayı çift ayırıcı | VERIFIED_LOCAL — fazladan separator kaldırıldı; user-detail testleri |
| R6-34 | NVIDIA PING sonrası yanlış 499/fallback | VERIFIED_LOCAL — attempt context ayrımı, heartbeat sonrası fallback; içerik sonrası iki yanıt birleştirilmez. Canlı NVIDIA çağrısı açık |
| R6-35 | Sekiz dil ve test/build/lint | PARTIAL — 10.713×8, yeni placeholder farkı 0, 62 Go paketi PASS, build/typecheck ve değişen dosyalarda 0 lint error. Tam Codex suite 997/998; mail onarımı sonrası odaklı 4/4 PASS. Son tekrar uzun prompt testinin hazır oluş yarışı görülünce durduruldu; yalnız test fixture'ı düzeltildi. Son iki dosyanın güncel Vitest cache'i başarılı, runner bitiş özeti alınamadı. Kullanıcı ek ayrıntılı testi kaldırdı; yeni tam-suite PASS iddiası yok |
| R6-36 | Commit/push ve ayrıntılı rapor | VERIFIED_DELIVERY — kod/test/araştırma/rapor `85054ddfba2076aa9953f44d865c4fdf50e23064` ile main'e commit ve origin/main'e push edildi; ardından HEAD, origin/main ve uzak refs/heads/main eşitliği ve temiz ağaç gözlendi. Bu kapanış kaydı ayrı belge commit'ine alınır |

## Çalışma dağılımı

Yedi bağımsız alt ajan 150–156 alanlarını, ana oturum 157 ve ortak entegrasyon/
doğrulamayı yürütür. Ortak router, model migration, locale/statik anahtarlar ve
ana audit dosyaları ana oturumda birleştirilir. Ajanların kendi alanlarındaki
araştırma, değişiklik ve test kayıtları `docs/round6-*-integration.*`
dosyalarında tutulur. Ajan raporu tek başına canlı kabul kanıtı değildir.

### 30 Aralık bağlantı kesintisi

13:24:06–15 UTC arasında beş oturumda `ECONNREFUSED` kaydedildi. İlk devam
çağrısından sonra kesinti öncesi komutlar incelendi. Aynı oturumlara iletilen
bağımsız görevlerin başlangıç kanıtı ve kabul ölçütleri kontrol edildi
(`3013300`, beş mesaj doğrulandı). Aşağıdaki sonuçlar kesinti anına aittir.

| Alan | Son kanıt | Yeniden doğrulanacak davranış |
| --- | --- | --- |
| Model | perf_metrics PASS, RelayTelemetry FAIL | Gerçek kullanımın faturalama öncesi bir kez kaydı |
| Discord | İki expiry testi FAIL | Yeniden başlatmada 72 saatlik silme ve ortak dosya koruması |
| Relay | Deepgram Read 400, WebSocket FAIL | Doğru seçenek, ücret, çift yönlü aktarım ve kapanma |
| Sandbox | Workspace ve native entry PASS | Linux toplam kaynak sınırları ve izole paket kalıcılığı |
| Studio | Arayüzde üç test PASS, önceki async disconnect FAIL | Bağlantı kesilince kabul edilmiş işin sürmesi ve sahibine özel kalması |

## 30 Aralık ara doğrulaması — tarihsel kayıt

Aşağıdaki notlar ara duruma aittir. Güncel tablo ve 31 Aralık raporu daha
yenidir; burada bekliyor denilen router/migration/çeviri, task fiyatı, OpenRouter
araştırması, yerel SS ve Linux sandbox kabulü sonradan tamamlanmıştır.

- Başlangıç `git status --short --branch`: `main...origin/main`, değişiklik yok.
- Çalışma ağacında yedi alanın uygulaması ve ana oturumun onarımları sürüyor;
  Round 6 henüz commit/push edilmedi. Ajan dosyaları tek başına kabul değildir.
- R6-28: eski genel fallback seçicisi kaldırıldı; miras liste Chat alanında
  korunur, başarılı tek bulk kayıtta taşınıp eski anahtar temizlenir. Başarısız
  kayıt taslağı korur. Regresyonlar önce 6 FAIL / 2 PASS, ardından 9/9 PASS;
  etkilenen dosyalarda lint başarılı. Genel frontend kabulü bununla kapanmaz.
- R6-09/29: WARP başlangıcında cancel → Start sonucunu bekle → tek Stop sırası,
  bağlama bağlı probe ve hata sonrası bekleme; sayfadan bağımsız tünel bakımı,
  sınırlı Psiphon ısıtması ve tükenen recovery turlarının yeniden açılması
  uygulanıyor. Son yerel odaklı komut:
  `go test ./service -run '^TestTunnelMaintenance|^TestPsiphonBackgroundWarm|^TestPsiphonRecoveryContinues|^TestVPNGateRepeatedSubscriptions|^TestPsiphonStopDuringRuntime|^TestWarpStartup|^TestPauseUnifiedTunnelAlso' -count=1 -timeout=40s`
  **PASS (.446 s)**; oturum kanıtı `2984899`. Bu canlı tünel/olay nedeni kanıtı
  değildir; geniş yaşam döngüsü ve farklı DB kontrolleri sürüyor.
- R6-05: bootstrap/pending/retry ve prompt görünür-model fiyat kimliği kusurları
  önce gerçek ücretli handler testlerinde FAIL oldu (`2992273`). Yayın/runtime
  lookup şimdi ortak: geçerli exact → lowercase → `*` → `default`, `(0,1000]`.
  Her denemede nötr `1` dahil çarpan yenilenir; cache okuma/yazma yalnız bir kez
  çarpılır. Tiered tahmin ve settlement rounding/saturation öncesinde çarpılır;
  bağımsız araç ek ücretleri indirilmez, özgün expression/group audit korunur.
  `go test ./controller ./service ./relay/helper ./model -run '^TestRelayBootstrapChannelPricesCache|^TestRelayNeutralRetry|^TestRelayPendingAttemptRefreshes|^TestRelayPromptChannelDiscount|^TestTieredSelectedChannel|^TestTieredChannelMultiplier|^TestGetChannelModelDiscountMatches|^TestPricingChannelMultiplierIncludesCache' -count=1 -timeout=90s`
  **dört paket PASS** (`2993491`: .712/.443/.200/.357 s). Per-call/asenkron task
  fiyatının yeniden kurulması ve submit sonrası ayarlama zinciri ayrıca
  inceleniyor; bu sonuç bütün faturalama kabulünü kapatmaz.
- Model ajanının tarayıcı çağrısı `browser.disconnected` ile engellendi;
  OpenRouter SS araştırması ve canlı son kullanıcı kabulü henüz yok.
- Güncel tam backend/frontend suite, üretim build'i, sekiz dil entegrasyonu ve
  SS kabulü tamamlanmadı. Önceki genel test/lint başarısızlıkları açık kalır.
