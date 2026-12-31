# Round 7 — 33 maddelik onarım ve üretim inceleme raporu

Bu rapor kullanıcının Round 6 sonrasında bildirdiği 33 sorunu izler. Çalışma ana ajan tarafından yapıldı; yeni alt ajan başlatılmadı. Kullanıcının son tercihi uyarınca yeni ekran görüntülü kabul turu ve tam test suite'i yapılmadı. Aşağıdaki sonuçlar kod incelemesi, odaklı regresyonlar ve belirtilen gerçek sunucu gözlemleriyle sınırlıdır.

## Sonuçların anlamı

- **Uygulandı:** İlgili kod/UI değiştirildi; bu, her harici sağlayıcının üretimde başarıyla çalıştığı anlamına gelmez.
- **Kısmi / dış engel:** Yerel hata giderildi ancak ayrıca belirtilen ağ, sağlayıcı veya mimari şart açık.
- Tarihsel Round 6 raporları bu dosyadan daha eski olabilir. Özellikle CryptoNow araştırması aşağıda düzeltilmiştir.

## 33 madde

| # | Sonuç | Yapılan iş / kalan somut sınır |
| --- | --- | --- |
| 1 | Uygulandı, framing sınırı var | Blog server proxy için HTTPS public origin ve admin draft preview grant yolu düzeltildi. Grant reader, origin, method, revision ve süreyle sınırlı; public yol taslak kabul etmiyor. Üretimde incelenen 136 numaralı yazı yayımlanmamıştı. Google/ChatGPT iframe'lerinin kendi X-Frame-Options/CSP engeli ve izinli origin dışındaki hedefler açılmaz. |
| 2 | Uygulandı | .env.example içine Deepgram callback, sandbox runtime/cgroup/bootstrap/AppArmor/UID-GID, renderer socket/image/seccomp, WARP endpoint ve ödeme şifreleme değişkenleri açıklamalarıyla eklendi. Host servis/env/AppArmor örnekleri tools/webpage-renderer altında. |
| 3 | Kısmi / WARP ağ engeli | 831 binden fazla proxy'yi dashboard/otomatik atamada belleğe yükleyen sorgular kaldırıldı; SQL summary, bounded listeler, sağlıklı güncel aday sorgusu ve indeksler eklendi. WARP endpoint override var. Gerçek hostta mevcut ve yeni registration ile UDP handshake denendi: giden paket var, gelen yanıt yok; WARP bağlantısı sağlanamadı. |
| 4 | Kısmi / Aepi upstream 401 | Studio'nun doğrulanmış dashboard PAT/session → gateway zinciri düzeltildi; provider auth hatası açıkça ayrıştırılıyor. Aynı sunucudan kanal 163 anahtarıyla doğrudan, ücret oluşturmayan /v1/me ve /v1/jobs çağrıları aynı 401 Authentication required yanıtını verdi. Public /v1/models 200 auth kanıtı değildir. Ücretli video denenmedi. |
| 5 | Etkilenen alanlar gözden geçirildi | İlgili backend regresyonları, beş frontend test dosyası, değişen TS/TSX lint/format, typecheck ve üretim build kontrol edildi. Bütün sitenin ve bütün canlı sağlayıcıların hatasız olduğu iddia edilmiyor. |
| 6 | Uygulandı | Admin kullanım günlüğünde User-Agent ve sınırlı request-header allowlist'i gösteriliyor. Authorization, Cookie, API key, query ve rastgele header'lar kopyalanmıyor; admin_info kullanıcı loglarından çıkarılıyor. |
| 7 | Uygulandı, olay açıklandı | Log 614797'de önce kanal 349 HTTP 429, sonra kanal 346 ve yaklaşık 6 saniyede downstream cancel görüldü. Son deneme arayüzde ayrıca gösteriliyor. Gerçek istemci iptali 499 audit'te kalıyor, provider/model failure sample'ına yazılmıyor. İptalden sonra diğer kanallara ücretli iş gönderilmez. İstemcinin neden iptal ettiği bilinmiyor. |
| 8 | Uygulandı | Modeli sabitle alanının çevresindeki yinelenen ayırıcı kaldırıldı. |
| 9 | Uygulandı | Yalnız bot mention'ı sekiz dilde hazır selamlama döndürüyor; AI çağrısı başlatmıyor. |
| 10 | Uygulandı | Yalnız yapılandırılmış AI sohbet kanalında kullanıcı + kanal kapsamında repliesiz geçmiş sürüyor. Başka kanal/kullanıcı geçmişi karışmıyor; açık mention yeni dal davranışı korunuyor. |
| 11 | Uygulandı | Model detayında Try ve tam/küçük ekran aksiyonları başlığın sağına taşındı; dar ekranda wrap korunuyor. |
| 12 | Uygulandı | İki modalite alanı ikon gösteriyor; erişilebilir isimler screen-reader etiketiyle korunuyor. |
| 13 | Uygulandı | 480p, 720p, 1080p, 1440p ve 2160p/4K için ayrı USD/s tarifesi; form, model kartı, detay ve grup fiyatları. Backend seçili çözünürlük × saniye × grup × kanal hesabını uygular; n korunur, provider duration/quality faktörü ikinci kez uygulanmaz. Remix özgün çözünürlük/süreyi saklar ve miras alır. Eksik tarife/geçersiz süre reddedilir. |
| 14 | Kısmi / upstream istemci şartı | İlk seçim öncesi JSON stream/tools okunuyor; araçlı Playground isteği agent sayılıyor. Uygun OpenAI adaptöründe responses-only Chat→Responses dönüşümüne izin veriliyor; body passthrough açıkken dönüşüm seçilmez. Gerçek kanal 356 etkin ve doğru gruplardaydı. Doğrudan Responses kontrolünde sağlayıcı resmi CLI fingerprint şartıyla 403 döndürdü; bu kısıt aşılmadı. |
| 15 | Uygulandı | Destek talebinde is_admin && user_id==0 mesajları etkin dilde Artificial intelligence / Yapay zeka olarak gösteriliyor. |
| 16 | Uygulandı, erişim politikası korunuyor | Public fetch adres denemesi iki saniyeyle sınırlı; 5xx durumunda yapılandırılmış renderer fallback'i var. Hostta özel Unix socket broker ve sabit digest'li izole Chromium kuruldu. Gerçek UID10001 socket → browser JS hydration geçti; dağıtılmış son API üzerinden example.com render isteği 6.541 saniyede başarılı oldu. Her sitenin bot/login/framing politikasını geçme garantisi yok. |
| 17 | Uygulandı | Resmi status provider/component alanları ortak Base UI Select'e geçirildi. |
| 18 | Uygulandı | AA bölümü daha sade gruplandırıldı; dekoratif kutu yoğunluğu azaltıldı. Kartlar semantik erişilebilir grup etiketi taşıyor. İlgili 14 React testi geçti. Yeni görsel kabul turu yapılmadı. |
| 19 | Uygulandı | Provider TPS/TTFT/uptime değerleri için kalıcı ölçüm fallback'i ve abilities.group sorgusu düzeltildi. Ölçülmemiş TPS/TTFT uydurulmuyor. |
| 20 | Uygulandı | Activity dahil yeni metinler sekiz locale'e eklendi. |
| 21 | Uygulandı | Ranking leaderboard, pulse, arama ve history/tooltip görünen adı kullanıyor; route ve React key canonical model ID olarak kalıyor. |
| 22 | Uygulandı | A recent successful check and free capacity… açıklaması sekiz dile eklendi. |
| 23 | Uygulandı | Discord model seçicileri, API key whitelist ve wallet bakiye dökümünde display_name, yoksa ID gösteriliyor; saklanan kimlik değişmiyor. |
| 24 | Uygulandı | Sabit Discord talimat embed'inde koşullu boş satır trim edildi. |
| 25 | Uygulandı, sağlayıcı retleri devam edebilir | Image/video terminal durumunda progress/ack temizleniyor; auth/HTTP/provider hataları sekiz dilde açıklanıyor. Başarısız iş processing metniyle bırakılmıyor. Gerçek Aepi anahtarı hâlâ 401 döndürüyor. |
| 26 | Uygulandı | Prompt model değişiklikleri katalog/pricing cache'ini geçersizleştiriyor. Alias, backend'in etkin gruplarını ve provider'larını miras alıyor. Açık visible-model fiyatı korunuyor; yoksa backend'in fiyat sözleşmesi kullanılıyor. Model alias'ı adı altında gerçek backend'e yönlendiriliyor. |
| 27 | Açıklandı | Aşağıdaki birleşik model + mapping örneği gerçek DTO alanlarını kullanıyor. Aynı kanaldaki variant sırası ile farklı kanalların priority/weight'i ayrı ayarlardır. |
| 28 | Üretim yolu doğrulandı | Dar host AppArmor profili ve private-container cgroup bootstrap eklendi. API kalıcı olarak UID/GID10001'e düşüyor, guest root namespace içinde kalıyor; izolasyonsuz fallback yok. Ayrı gerçek Docker container'ındaki bootstrap → Python testi ve dağıtılmış ana API üzerinden Python yürütmesi geçti (son sürümde 0.523s, guest UID 0; /data ve Docker socket görünmüyor). |
| 29 | Uygulandı, canlı merchant kabulü yok | PayGate, CryptoNow, NOWPayments ve ePayVista diğer sağlayıcıların yanında üst sekmelere alındı. CryptoNow için doğru cryptnow.io v2 sözleşmesi araştırılıp public/private project keys, canonical HMAC, invoice ve webhook eklendi. Yalnız belgeli sandbox'lar gösteriliyor; gerçek merchant ödemesi yapılmadı. |
| 30 | Uygulandı | Model bağış ayarı ortak Switch kullanıyor. Önceki ePay/multisağlayıcı yolları korunuyor. Direct Link doğrulanmış HTTPS hedefini doğrudan açıyor; tutar formu/order POST/otomatik bakiye yok. Tek direct sağlayıcılı banner da doğrudan açılıyor. |
| 31 | Üretimde doğrulandı | Çoklu aggregation yerine hafif log sütunlarının tek streaming taraması ve dar BYOG sorgusu kullanılıyor. Büyük other payload alanı ana taramadan çıkarıldı; MySQL zaman indeksi zorlanıyor. 20s deadline, 250k aggregate-key sınırı, iki compute slotu, cache/singleflight korunuyor. Üretim 30d refresh 7.166s, cache 0.004s; 213.977 consume kaydı ve 31 bucket başarıyla döndü. |
| 32 | Uygulandı | Hiç gözlemi olmayan model özetleri %100 yeşil gösteriyor. Bu, ölçülmüş uptime olduğu iddiası değildir; ölçülen tarihçedeki gerçek boşluklar null kalır. TPS/TTFT veri yoksa tahmin edilmez. |
| 33 | Tamamlanmadı | Namespace/cgroup sandbox çalışır hale getirildi; guest root, ayrı runtime ve kaynak sınırları korunuyor. Paylaşılan kernel'in sysinfo benzeri syscall'ları host toplam kapasitesini açığa çıkarabilir. KVM mevcut fakat microVM backend'i uygulanmadı; tam host kapasitesi gizliliği tamamlandı diye sunulamaz. |

## Birleşik model ve mapping örneği

Aynı sağlayıcı kanalında aynı modelin hızlı ve daha yavaş varyantını tek public ID altında sunmak için kanalın Combined Models editöründe alias olarak `my-model`, variant olarak önce `my-model-fast`, sonra `my-model-standard` ekleyin. Show variants kapalı olsun.

Kanal setting JSON'unun ilgili parçası:

```json
{
  "combined_models": {
    "my-model": {
      "show_variants": false,
      "variants": [
        { "model": "my-model-fast", "max_context_tokens": 128000 },
        { "model": "my-model-standard", "max_context_tokens": 128000 }
      ]
    }
  }
}
```

Kanalın ayrı Model mapping alanı:

```json
{
  "my-model-fast": "upstream-fast-id",
  "my-model-standard": "upstream-standard-id"
}
```

Kullanıcı `my-model` ister. Uygun varyantlar tanımlanan sırayla değerlendirilir; context sınırı ve retry/fallback politikası geçerlidir. Mapping'i alias'a geri bağlamayın; variant ID'sini gerçek upstream ID'sine bağlayın. Varyantlar farklı sağlayıcı kanallarındaysa her kanala aynı public ID'yi ekleyip o kanalda gerçek upstream'e map edin; hızlı kanalın priority'sini yükseltin. Retry politikası ve hata türü izin verdiğinde diğer kanal değerlendirilir. İstemci iptali veya içerik çıktıktan sonra tüm kanallara yeni iş dağıtılacağı garantisi yoktur.

## Ödeme sağlayıcıları — araştırma düzeltmesi

| Sağlayıcı | Gerçek sözleşme | Sandbox |
| --- | --- | --- |
| PayGate.to | Dedicated API ve merchant-owned checkout; emekliye ayrılmış shared root kullanılmaz. Callback sözleşmesi korunur. | Belgelenmiş sandbox doğrulanmadı; üretim olarak işaretli. |
| NOWPayments | API key + IPN secret, sitedeki crypto ödeme popup'ı. | Ayrı resmi sandbox root/credentials; resmi bakım sınırlaması raporlanır. |
| ePayVista | Legacy ePay'den ayrı API, callback secret ve hosted checkout. | Resmi /sandbox/testnet yolu, ayrı kimlik bilgileri. |
| CryptoNow | https://cryptnow.io v2 project public/private key, recursively sorted JSON HMAC-SHA256, hosted invoice ve imzalı response/webhook. | Belgelenmedi; hayali test modu eklenmedi. |

CryptoNow'nun önceki raporda tanımlanamadığı ve kapalı tutulduğu bilgisi tarihsel kalmıştır; doğru domain bu turda belirlendi. İmzalı create/response, yanlış imza/tutar ve duplicate callback testleri geçti. İmzalı callback doğrulaması gerçek merchant hesabıyla uçtan uca ödeme yapıldığı anlamına gelmez.

Resmi kaynaklar:

- https://cryptnow.io/en/docs-v2/webhooks
- https://paygate.to/docs/payment-gateway-api/index.html
- https://epayvista.com/llms.txt
- https://pay.epayvista.com/sandbox
- https://documenter.getpostman.com/view/7907941/2s93JusNJt
- https://documenter.getpostman.com/view/7907941/T1LSCRHC

## Doğrulama

- Son odaklı Go koşumu: middleware, controller, relay/helper, model, service ve service/discordbot **6/6 paket PASS**. Playground agent ilk seçimi, prompt model, video çözünürlük fiyatı, CryptoNow, blog draft grant, Studio video auth, kanal yetenekleri, Discord mention/history, proxy/statistics kapsamı.
- Son istatistik regresyonu model **1.858s**, controller **3.402s PASS**. BYOG true/false, tarih aralığı, hata kaydı, kanal/model/grup/kullanıcı/dışlanan kullanıcı filtreleri mevcut SQL summary ve series sonuçlarıyla eşleşti. SQLite başlangıcında boş grup sütun adı hatası mevcut güvenli quoting helper'ıyla giderildi.
- Ayrıca `TestVideoResolutionPriceChargesSecondsAndChannelMultiplierOnce` remix mirası dahil **PASS**.
- `TestPromptModelCatalogInheritsBackendGroupProviderAndPrice` **PASS**: alias katalogda backend grubu/provider/fiyatını miras alıyor.
- Sekiz locale'de 11 yeni çeviri anahtarının tamamı mevcut; eksik 0. Değişen 63 Go dosyasında gofmt temiz; 113 değişen/yeni metinde strict UTF-8 ve kontrol karakteri taraması temiz.
- Frontend odaklı 5 dosya toplam **38 test PASS** (AA 14 testi yeniden çalıştırıldı; diğer dört dosyanın 24 testi geçti).
- Son `bun run typecheck`: **PASS**.
- Değişen 34 TS/TSX dosyasında oxlint: **0 error, 32 warning**. Uyarılar any/console ve mevcut stil kuralları; bunlar hatasız tüm repo lint iddiası değildir.
- `bun run build:check`: **PASS**, tüm lazy chunk'lar 65216.9 kB, gzip 18853.6 kB. Bu toplam ilk sayfa transfer boyutu değildir.
- Go1.26.1, Linux/amd64, CGO=0 üretim binary build: **PASS**. Dockerfile'ın toolchain'iyle aynı sürüm kullanıldı; eski image'ın GODEBUG ayarı Go1.27 ile uyumlu değildi.
- Gerçek host private-container sandbox bootstrap testi: **PASS, 0.56s**, API10001 → Python guest0; /data ve Docker socket görünmedi.
- Gerçek host renderer socket/browser JS hydration: **PASS, 3.39s**; UID/GID10001 istemci ve sıfır kalan worker container.
- Yeni ekran görüntülü test ve tam suite yapılmadı. Canlı Discord/merchant ödemesi ve ücretli model üretimi denenmedi.

## Üretim dağıtımı ve geri dönüş

Dağıtım ve son doğrulama 31 Aralık 2026 21:49 UTC sonrasında tamamlandı (Türkiye saatiyle 1 Ocak 2027). Public https://pixrouter.com/api/status HTTP 200, success=true ve r7-31c5425f6021 sürümünü döndürüyor. Son container c1760aca51a5, image pixrouter-api:r7-31c5425f6021; restart sayısı 0. Son 150 log satırında panic veya statistics deadline hatası yok.

Üretim binary SHA-256: 31c5425f60212facb42d2640898c13100b9af5ee6bac679091cf0e4e7aec9e8d. Yerel Linux/amd64 Go1.26.1 derlemesi ile sunucuya aktarılan dosyanın hash eşitliği doğrulandı; mevcut base image üzerine yalnız binary değiştirilerek image üretildi.

| Gerçek son API kontrolü | Sonuç |
| --- | --- |
| 30 gün statistics refresh | HTTP 200 / success=true / 7.166s; 213.977 request, 31 zaman bucket |
| Aynı statistics görünümü, cache | HTTP 200 / success=true / 0.004s |
| Python sandbox | HTTP 200 / success=true / 0.523s; bwrap, exit 0; guest UID 0, /data ve Docker socket yok |
| JavaScript destekli web render | HTTP 200 / success=true / 6.541s; rendered=true, 2540 byte |
| Proxy listeleme (önceki R7 image) | HTTP 200 / success=true / 0.021s |
| Ana API süreci | UID/GID 10001, CapEff=0; renderer systemd servisi active |

İstatistik nedeni gerçek veride ayrıştırıldı: yaklaşık 282 bin satırlık 30d aralıkta büyük other payload alanını CASE içinde okumak bile 45 saniyeyi aşıyordu. Aynı hafif sütunlar zaman indeksiyle 6.599s, ayrı dar BYOG sorgusu 2.371s sürdü. Yeni endpoint bu payload alanını ana taramaya almıyor. Süreler bu veritabanı ve ölçüm anı içindir; bütün aralık ve yükler için sabit süre garantisi değildir.

Özel yedek: /opt/pixrouter-r7/backups/20261231T212317Z. Container inspect ve gzip SQL dump root-only saklanıyor; dump 796330163 byte. Orijinal container better-new-api-r7-rollback-20261231t212317z ve orijinal image korunuyor. İstatistik güncellemesi öncesindeki R7 container da better-new-api-r7-prestats-20261231t214834z adıyla durdurulmuş halde saklanıyor. Deployment kayıtları aynı özel yedek dizininde; çalışan container durdurulup adı değiştirilerek önceki container tekrar better-new-api adıyla başlatılabilir. Şema eklemeleri geri dönüş için silinmedi.

Container tüm Config/HostConfig, CasaOS etiketleri, mount, ağ ve kaynak ayarları kopyalanarak değiştirildi. Host network ve privileged önceki kurulumda zaten açıktı; bu dağıtım container seviyesinde unprivileged kurulum iddiası taşımaz. Ana API bootstrap sonrasında kalıcı olarak UID/GID10001 ve sıfır etkin capability ile çalışıyor. Global userns sysctl, kanal anahtarları, WARP kimliği ve docker-compose.yml değiştirilmedi.

Hostta pixrouter-bwrap AppArmor profili, pixrouter-renderer.service ve private Unix socket kuruldu. Renderer image sabit digest ile çalışır: pixrouter-webpage-renderer@sha256:2e3c9dbbb3e60f2bb04b6a640254846d558e50ff47393645873f5af90f526b67. Browser worker network=none, readonly, non-root, cap-drop-all, no-new-privileges ve RAM/CPU/PID limitleriyle açılır; kaynaklar API tarafındaki SSRF kontrollü broker üzerinden gelir. API içine Docker socket eklenmedi.

Gelecekte CasaOS uygulaması yeniden oluşturulursa WEBPAGE_RENDERER_SOCKET=/run/pixrouter-renderer/render.sock, PLAYGROUND_SANDBOX_APPARMOR_PROFILE=pixrouter-bwrap ve /run/pixrouter-renderer:/run/pixrouter-renderer:ro mount korunmalıdır. Örnek host kurulumu tools/webpage-renderer/README.md dosyasındadır. Bu turda compose dosyası değiştirilmediği için dışarıdan yapılan bir CasaOS reinstall bu ek container ayarlarını kendiliğinden yeniden üretmeyebilir.

API kontrolleri için yalnız önceden NULL olan root PAT alanına geçici rastgele değer CAS ile atandı; finally içinde tam değer eşleşmesiyle NULL geri yüklendi. Temizlik sonucu 1 satır, özel marker yok ve PAT alanı tekrar NULL. Var olan parola veya browser session değiştirilmedi; sırlar rapora/araç çıktısına yazılmadı.

## Açık kalan somut konular

1. WARP'ın sunucudan UDP yanıtı alamaması.
2. Aepi'nin kayıtlı kanal anahtarını doğrudan 401 ile reddetmesi.
3. Sub2API'nin resmi istemci şartıyla 403 dönmesi; gateway iç seçimi ile ayrı bir kısıttır.
4. Tam host kapasitesi gizliliği için paylaşılan kernel dışında bir sandbox backend'i.
5. Gerçek merchant ve Discord/media kabulü; sitelerin kendi erişim/framing politikaları.
