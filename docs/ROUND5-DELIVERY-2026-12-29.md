# Round 5 — 29 Aralık 2026 teslim ve açık işler raporu

Bu rapor 29 maddelik son listenin durumunu gösterir. **Kodun teslim edilmesi,
her maddenin production ortamında çözüldüğü anlamına gelmez.** Yerel test,
sentetik tarayıcı kanıtı ve canlı entegrasyon birbirinden ayrılmıştır. Son kullanıcı
talimatıyla uzun tam-test, yeni screenshot ve canlı sandbox kabul turları yapılmadı;
yerlerine kısa hedefli Go kontrolleri ve derlemeler kullanıldı.

## Madde bazında durum

### 1. Blog interactive HTML server/client modu — kod düzeltildi

Sunucu modundaki proxy yanıtları ve CORS/iframe davranışı, HTML attribute biçimindeki
`mode="server"` seçiminin ayrıştırılması dahil düzeltildi. İstemci modu doğrudan
tarayıcı güvenlik kurallarına tabidir. Proxy SSRF sınırları kaldırılmadı.

Yerel interactive-content dosyasında 28 test geçti. Google gibi sitelerin CSP,
oturum, bot koruması veya alt-kaynak politikaları yüzünden her iframe'in çalışacağı
garanti edilemez; bu teslim için Google ile yeni canlı kabul yapılmadı.

### 2. Playground web okuma / 502–504 — kısmi, canlı kabul açık

HTTP okuma, JS içerik için mevcut renderer'a geçiş ve broker/webread yolu korunuyor.
Blog proxy ve web isteği limit yollarında düzeltmeler bulunuyor. Salt HTML indirmek
ile JavaScript çalıştırarak sayfa okumak aynı şey değildir.

Bu turda bütün JS siteleriyle canlı başarı kanıtı yoktur. Renderer'ın sunucuda
kurulu ve izolasyonla çalışır olması gerekir; siteye özgü bot/oturum duvarları
atlatılmış sayılmaz. Bu maddeyi koşulsuz tamamlandı olarak işaretlemiyorum.

### 3. Artificial Analysis — karşılaştırmalar ve sekiz dil kodda

Veri eşleştirme, farklı payload metriklerinin okunması, benchmark etiketleri,
karşılaştırmalı grafikler ve model bilgileri genişletildi. Model/vendor eşleştirmesi
belirsizse yanlış modele veri bağlamak yerine güvenli eşleşme kullanılır.

Sekiz dilde metinler eklendi; resmi benchmark adları özel isim olarak korunur.
Gerçek AA API anahtarıyla yeni entegrasyon kabulü yoktur; resmi sitenin birebir
kopyası veya orada bulunan her ücretli veri kümesine erişim iddia edilmiyor.

### 4. NVIDIA “Function ... Not found for account” — açıklama/teşhis

Bu upstream mesajı sağlayıcı hesabındaki function/deployment erişimiyle ilgilidir.
Kanal testi ve relay hata işleme/ipuçları iyileştirildi; upstream hatasının yerel
istek hatası sanılarak uygun fallback'i kesmesi önleniyor.

Gateway kodu NVIDIA hesabına eksik entitlement veremez. Gerçek NVIDIA/OpenRouter
hesabıyla kabul yapılmadığından sağlayıcı tarafının düzeldiği söylenemez.

### 5. Kullanım günlüğünde gerçek IP ve domain — uygulandı

Cloudflare-aware `common.RealClientIP` ortak yolu kullanılıyor. Domain için gateway'in
kendi Host'u yerine üçüncü taraf Origin/Referer alan adı dikkate alınıyor; üçüncü
taraf site bilgisi yoksa gateway domain'i uydurulmuyor. Upstream IP/domain,
istek sahibinin IP/domain bilgisinden ayrıdır.

Trusted proxy yapılandırması doğru tutulmalıdır. Origin/Referer bir istemci
beyanı olduğundan kimlik doğrulama veya kesin kaynak ispatı sayılmaz.

### 6. Elle eklenen proxylerin Test düğmesi — uygulandı

Manuel ve planlı sağlık kontrolü yolları ayrıldı, sonuç/hata bilgileri UI'ye
taşındı. Kullanıcıya yalnızca “test edilemedi” yerine kontrol sonucunu gösterecek
sunucu/UI değişiklikleri var. Yerel proxy fixture'larıyla kanıt mevcut.

Her dış proxy'nin gerçekten erişilebilir veya anonim sağlayıcıya uygun olduğu
garanti edilmez; ölü proxy ile testin başarısız olması normaldir.

### 7. Anonim proxy 429, WARP, VPNGate ve sayaçlar — kısmi

Hedef sağlık kontrolü, tünel egress teşhisi, WARP/VPNGate hata işleme ve atanmış
sayılarının tutarlı gösterimi geliştirildi. Psiphon için aktif/toplam gösterimi ve
bağlama açıklamalarında kaynakların kapsanması düzenlendi.

Gerçek WARP kaydı, VPNGate üzerinden veri taşıma ve 24 farklı dış IP bu ortamda
kanıtlanmış değildir. Kod/mock başarısı bu servislerin canlı egress başarısı diye
sunulmuyor.

### 8. 499 / context canceled / fallback — uygulandı, gerçek kopma hariç

Upstream denemesinin iptali ile gerçek istemci bağlantısının kesilmesi ayrılıyor.
Denemeye ait iptal sonraki denemenin context'ini zehirlememeli; gerçekten ayrılmış
istemci için ise yeni upstream işi başlatılmamalı. 402 gibi provider hataları da
gateway'in terminal hesap hatasıyla karıştırılmıyor.

Yanıt istemciye gerçekten yazılmışsa ikinci bir modelin yanıtı aynı gövdeye
eklenmez. “Her 499'da mutlaka fallback” doğru bir sözleşme değildir.

### 9. Discord görünür model adı, turn ve hafıza sıfırlama — uygulandı

Yanıtlarda model görünen adı, konuşma turu bilgisi ve yalnız yanıtın sahibinin
kullanabileceği hafıza sıfırlama etkileşimi eklendi. Konuşma belleği kanal/kullanıcı
bağlamında ayrılıyor; bir kullanıcı başka kullanıcının konuşmasını sıfırlayamaz.

Yerel Discord API fixture'ları bulunuyor. Gerçek Discord sunucusunda yeni canlı
etkileşim turu yapılmadı.

### 10. Discord resim/video/DM/roller/diller — kapsam genişletildi

Doğrudan kanal mesajından oluşturma, komut/mention yolları, model özelliklerine
göre seçenek doğrulama, eşzamanlı oluşturma engeli, hesap bağlama kuralı ve
bağlama zorunlu değilken iç ücretsiz relay kullanımı eklendi/düzeltildi. Panel,
medya eki, DM/silme ve kullanıcıya güvenli genel hata mesajları düzenlendi.

Sekiz dil, kişiye özel çeviri etkileşimleri, guild kanal/rol seçimi ve varsayılan
dil ayarları kodda bulunuyor. Seçilen modelin desteklemediği süre/kalite/referans
özelliği sihirli biçimde oluşturulmaz. Canlı Discord izinleri, dosya boyutu ve
DM gizlilik ayarları ayrıca sınır oluşturur; canlı kabul açık.

### 11. Model uptime'ının sağlayıcı birleşimi — uygulandı

Ölçülen zaman diliminde en az bir sağlayıcı cevapladıysa model o dilimde erişilebilir
sayılır. Bütün sağlayıcılar başarısızsa kırmızı olur. Trafik olmayan dilim ölçülmüş
başarı gibi sayılmaz; kanalın kendi uptime'ı ayrıca korunur.

Bu, sağlayıcı yüzdelerinin aritmetik ortalaması değildir. Saatlik geçmiş olmadan
yalnız toplam oranlardan tam zaman birleşimi hesaplanamaz; UI'nin eldeki veriyle
kullandığı fallback bu ölçüm sınırlamasını ortadan kaldırmaz.

### 12. Tek/çok anahtar dönüşümü; random/polling — uygulandı

Kanal düzenleyicisinde tek anahtardan çok anahtara ve tersine dönüşüm desteklenir.
Mevcut anahtarların korunması/dönüşüm davranışı form tarafında ele alınıyor.

**Rastgele (random)** uygun anahtarlardan rastgele seçer; aynı anahtar art arda
gelebilir ve kısa bir örnekte eşit dağılım garantisi yoktur. **Yoklama (polling)**
uygun anahtarlar arasında sırayla ilerler; devre dışı anahtarlar atlanır. İkisi de
provider limitini kaldırmaz. Birleşik model denemesinde aynı varyant için
denenmiş anahtar tekrar seçilmeyip diğer uygun anahtarlar tüketilir.

### 13. Relay upstream 429 cooldown — kaldırıldı

Relay, medya yükleme ve açık task-poll isteklerinde önceki 429 yüzünden sonraki
açık istemci isteği yerelde kesilmiyor. Mevcut upstream'in son 429 ve Retry-After
bilgisi korunuyor; gerçek sonraki dispatch öncesinde eski denemenin Retry-After'ı
temizleniyor. Başarılı fallback eski 429 başlığını taşımamalı.

Bu değişiklik gateway kullanıcı/API-key kotalarını kaldırmaz. Proxy sağlık/kaynak
indirme, kur ve runtime provisioning gibi **ayrı sistem fetch** işlerinin geri
çekilme koruması tutuldu; bunlar relay isteği değildir.

### 14. Yeni kanal türlerinde Fetch Upstream — uygulandı

Uygun OpenAI-uyumlu yeni türlerde yukarı akış model listesi getirme görünürlüğü
genişletildi. Deepgram da tür/base URL/logo/model getirme yoluyla eklendi.

Düğmenin görünmesi her sağlayıcının aynı `/models` sözleşmesini veya anonim
model listelemeyi desteklediği anlamına gelmez; upstream yetkisi hâlâ gerekir.

### 15. Provider tablosunda kanal türü etiketi — kaldırıldı

Kanal adının yanındaki tekrar eden tür etiketi kaldırıldı. Sağlayıcı/kanal kimliği
ve performans bilgileri korunuyor; backend kanal tipi silinmiyor.

### 16. Prompt'lu modeller — uygulandı ve yerelde sınandı

Görünür model ID'si, görünen adla seçilen backend ve yönetici sistem promptu
tanımlanabilir. Sıra: promptlu backend → promptsuz özgün model → genel fallback.
İstemcinin talimatları ve tools/cache alanları korunur; prompt tahmin ve
rezervasyona dahildir. Backend erişim kuralları atlanmaz.

Görünür modelin fiyat/billing mode/fonlama kimliği sabittir; sunan gerçek model
log/provider semantiğinde ayrı kalır. Yerel ücretli giriş/çıkış/istek/karakter
vakaları ile prompt kaldırılarak geri dönüş testleri mevcut.

### 17. Deepgram — synchronous STT/TTS tamam, bütün ürün ailesi değil

REST `/v1/listen` ve `/v1/speak`, Token auth, ham ses/JSON dönüşümü,
desteklenen zenginleştirme ve altyazı seçenekleri uygulanıyor. Bozuk/yarım
buffered yanıt istemciye yazılmadan ve ücretlendirilmeden reddedilir.

**WebSocket, Voice Agent, Read API, Flux `/v2/speak` ve async callback yoktur.**
Dolayısıyla “Deepgram'ın bütün özellikleri tamam” denmiyor. Destek/ses codec
sınırları [deepgram-channel.md](deepgram-channel.md) dosyasındadır; gerçek anahtarla
canlı kabul yapılmadı.

### 18. OAuth hata mesajlarının i18n'i — uygulandı

Eksik GitHub/OAuth önkoşullarının sabit Çince hata metinleri yerelleştirme yoluna
alındı. Frontend sekiz locale için yeni metinleri içeriyor; backend mevcut dil
kataloğu çerçevesinde hata anahtarları kullanıyor.

### 19. İşlenmiş şüpheli kümenin masum hesapla yenilenmesi — düzeltildi

İşlenmiş kümenin yeniden ihlal olarak açılması, yalnız kısıtlanmış hesaplardan
gelen ilgili etkinliğe bağlandı. Kümede hâlâ serbest olan başka hesabın tek başına
kullanımı eski yaptırımın yenilendiği şeklinde ele alınmıyor.

### 20. Birleşik model ID/varyant/context — uygulandı

Kanal ayarları `combined_models` içinde alias → sıralı varyantlar, her varyantta
`max_context_tokens` ve alias başına `show_variants` saklar. Girdi+istenen çıktı
bağlamına uymayanlar atlanır; bu kontrol parasal token sayımı kapalıyken de çalışır.
Sıra: varyantın uygun farklı anahtarları → sonraki varyant → aynı alias'ı sunan
diğer kanal → genel model fallback'i. Model mapping seçilen varyanttan başlar.

Gizli varyantlar raw Models/mapping kökeninden kataloğa sızmaz; isteğe bağlı ayrı
gösterilir. Alias ücret/fonlama/API-key grant kimliği korunur; varyantlar kişisel
engelleri, üyelik erişimini ve model-window kurallarını aşamaz. Döngü/nested alias,
tekrarlar, alias-mapping çakışması, geçersiz ID/context ve boyut sınırları reddedilir.

JSON resim/rerank ve multipart image-edit passthrough'da yalnız model alanı
yeniden yazılır. Multipart boundary, dosya byte'ları, alan sırası/tekrarları ve
orijinal gövde korunur; yeniden deneme replayable'dır. Eksik image doğrulaması
atlanmaz. Yerel gerçek relay zinciri ve frontend editör testleri geçti; yeni
browser turu kullanıcı talimatıyla yapılmadı.

### 21. Boş token/istek havuzuyla dolu wallet — düzeltildi

Tükenen alternatif havuzlar fonlanmış cüzdana geçişi engellememeli. Wallet
ön-ödeme/mahsuplaşma yolu korunurken bu seçim hatası düzeltildi. API anahtarının
kendi harcama limiti ise cüzdanda da zorunlu kalır; bu limit bypass edilmez.

### 22. Tarayıcı confirm/alert yerine site diyalogları — uygulandı

BYOG ve yönetim ekranlarındaki ilgili native onaylar site `ConfirmDialog`/
`useConfirmDialog` akışlarına geçirildi. İptal halinde silme/güncelleme yapılmaz;
işlem hedefi UI state'inde tutulur. İlgisiz davranış değişiklikleri amaçlanmadı.

### 23. Sandbox OS, ağ/pip/kalıcılık/disk/CPU/root — açık

Mevcut bwrap/Landlock/seccomp/broker temeli korunuyor; kod çalıştırma kapatılmadı.
`docker-compose.yml` değiştirilmedi; privileged/host-network ya da izolasyonsuz
fallback eklenmedi. Ana sunucuda root çalıştırmak çözüm olarak kullanılmadı.

İstenen bütün ağ/paket kurulumu, aynı sohbetin workspace kalıcılığı, fork/disk/CPU
limitleri ve host bilgisinin sızmaması için bu turda production kanıtı yoktur.
Bu büyük madde **tamamlanmış değildir**; uzun sandbox kabulü son talimatla
atlanmıştır. Güvenlik sınırını kaldırıp “çalışıyor” demek yerine açık bırakılmıştır.

### 24. cluster_key veritabanı taşması — düzeltildi

Kolon sınırını aşan şüpheli küme anahtarları deterministik hash kimliğine
indirgeniyor. Büyük küme işlemi ham uzun anahtar yüzünden DB insert/update
taşmasına düşmemeli; kimlik tutarlılığı korunur.

### 25. Kullanıcı durum filtresinin sayfalamada kaybolması — düzeltildi

Hesap durum filtresi route/search ve tablo sayfalama akışında korunur. Sonraki
sayfa normal filtresiz listeye dönmemeli; ilgili kullanıcı arama testleri eklendi.

### 26. Mailde askıda/silinmiş/disabled/banlı hesapları dışlama — uygulandı

Tablodan seçilen alıcılar ve bütün kullanıcılara gönderim yolu sunucu tarafında
etkin/uygun hesaplarla sınırlandırıldı. UI seçimi tek güvenlik kontrolü değildir;
kampanya/alıcı çözümlemesi gönderim tarafında da ele alınır.

### 27. Tek kullanıcı veri arşivi — yerelde doğrulandı, saklanan veri kadar

Kullanıcı ayrıntısında ZIP/TAR/TAR.GZ seçimi var. Hem `user:read`, hem `log:read`
ve kesin yüksek operatör rolü gerekir; root→root yasak. Arşiv serbest bırakılmadan
audit yazılır, audit başarısızsa byte verilmez. 46 sahipli veri kümesi; ayarlar,
bağlamalar, ödemeler, durum/güvenlik metadata'sı ve saklanan kayıtlar dahil edilir.

İngilizce `usage_logs/log-<id>.txt`, payload yerine ilgili
`log_payloads/request-<ilk-sahipli-log-id>.txt` dosyasını gösterir. Saklanan tam
request/messages/tools/response ve kullanım metadata'sı korunur. Başkasına ait
payload, API sırları/parolalar, 2FA/passkey sırları ve ikili medya dışa verilmez.
RAR/7Z desteklenmez. Geçmişte kırpılmış/redakte edilmiş veri yeniden üretilemez;
256 KiB response capture sınırı ve eksiklikler manifestte açıklanır.

Tek slot, 20 dakika, 2 GiB input ve birleşik temp/output disk, 16 MiB/payload,
100.000 entry sınırı vardır; limitte sessiz kırpma değil hata üretilir. Sahiplik,
DB-first okuma, ayrı log DB, symlink/path confinement, iptal ve temizlik denetlenir.
Önceki sentetik browser 15 kontrol/14 screenshot/0 page error'dır; canlı hesap
entegrasyonu değildir. Daha ayrıntılı kayıt ana durum raporu §18.2'dedir.

### 28. Relay fallback yapılmayacak kanallar — uygulandı

Sistem ayarlarında kanal seçicisi var. Dışlama **model değiştirerek genel relay
fallback'e geçildiğinde** uygulanır; özgün modelin sıradan sağlayıcı fallback'ini
engellemez.

Örnek: kullanıcı Opus seçti, OpenRouter başarısız oldu; Opus sunan Anthropic,
dışlama listesinde olsa bile aynı-model sağlayıcı yedeği olarak kullanılabilir.
Kullanıcı NVIDIA modelini seçti, bütün yollar bitti ve sistem başka modele
geçecekse listede seçilmiş kanal o model-değiştiren zincirde kullanılmaz.

### 29. Test/derleme/temizlik/push/rapor — daraltılmış kabul

Son talimat gereği yeni uzun tam-suite, screenshot ve Linux/sandbox canlı turu
yapılmadı. Kısa Go koşumu 10 pakette geçti; Discord bot paketi ilk filtreye
uymadığı için “bot testleri geçti” sonucu o komuttan çıkarılmaz. Yeni combined
validation/publication ve nil-channel metric regresyonları da ayrıca geçti.

Root Go build ve bağımsız `relaykit` build geçti. Frontend typecheck+production
build geçti; ek kısa UI testleri 2 dosya/12 ve blog 1 dosya/28 test geçti.
Sekiz dil sync raporu missing/extras/untranslated=0; bu otomatik sayım profesyonel
çevirmen incelemesi değildir. Tam frontend'in önceki HF small-screen hatası ve
eski full-backend başarısızlığı, kısa koşumlarla silinmiş sayılmıyor.

Doğrulanan geçici blog/SSRF harness dosyaları ve tmp-dump testi temizlendi;
sentetik arşiv sunucusu durduruldu. Build cache/node_modules gibi çalışma
bağımlılıkları gelişigüzel silinmedi. Ayrıntılı doğrulama ve push sonucu ana
durum raporuna kaydedilir.

## Ek bulgular ve öneriler

- Uygun kanal seçilemeyen hata yolunda metrics, nil `ChannelMeta` üzerinden panic
  ediyordu. Deterministik FAIL→PASS regresyonuyla düzeltildi; sağlayıcı kimliği
  uydurulmadan model düzeyi hata metriği tutulur.
- In-memory SQLite test bağlantısının lifetime nedeniyle kapanması şemayı
  kaybettiriyordu. Yalnız test fixture'ında lifetime=0 düzeltildi; üretim havuz
  davranışı değiştirilmedi. Reseller overflow fixture'ı güncel wallet sınırına alındı.
- Asenkron global DB/test lifecycle borcu, HF Endpoints küçük ekran testi ve
  proje genelindeki eski lint hataları ayrıca izlenmelidir; bu teslim tümünü
  düzelttiği iddiasında değildir.
- Öncelik önerisi: staging'de sandbox kaynak/kalıcılık/ağ kabulü; ardından gerçek
  Discord rol/DM/medya matrisi, NVIDIA entitlement, Deepgram anahtarı ve WARP/
  VPNGate egress doğrulaması. Arşivler kişisel veri içerir; erişim denetimi,
  indiren operatörün audit'i ve güvenli saklama politikası korunmalıdır.
