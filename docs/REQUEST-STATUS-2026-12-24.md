# 24 Aralık 2026 istek listesi — uygulama, doğrulama ve engel raporu

**Tarih:** 24 Aralık 2026
**Ortam:** Windows host (`win32`), Go 1.27.0, SQLite fixture'ları, Bun + Vitest; Docker daemon yok, Linux production host/egress yok.
**Kapsam:** 24 Aralık 2026 tarihli çok maddeli istek ve aynı gün gelen devam maddeleri (Playground kod çalıştırma, privileged container, root/host network, silinen kullanıcı adı). Önceki `IMPLEMENTATION-AUDIT-2026-12-13.md` kayıtları tarihsel kanıt olarak korunmuştur; bu dosya 24 Aralık turunun madde-madde durumudur.

**Durum anahtarları**
- `VERIFIED_LOCAL`: Bu makinede gerçek kod, fixture ve otomatik testle doğrulandı; production/canlı sağlayıcı kanıtı değildir.
- `BLOCKED`: Kod yazılabilir/incelenebilir ama gerçek host, yetki, ağ veya production kanıtı olmadan kapatılamaz.
- `NOT_SUPPORTED`: İstenen davranış destekli ve güvenli bir API/kütüphane ile garanti edilemez; sahte davranış üretilmedi.
- `IN_PROGRESS`: Kısmi teslim var, kabul kriterinin tamamı kanıtlanmadı.

**Değişmeyen güvenlik sınırları:** Kullanıcının Docker Compose dosyası değiştirilmedi; ek container/port/mount eklenmedi; `privileged`, host network, root çalışma veya sandbox'ta host execution açılmadı. 429 yanıtını aşmak için IP/kimlik döndürülmedi; `Retry-After`/cooldown korundu. R02 için SMTP/RCPT enumerasyonu eklenmedi. Ölçülen egress dışında 24 farklı IP iddia edilmedi; testlerdeki `192.0.2.x` / `198.51.100.x` / `203.0.113.x` adresleri RFC 5737/3849 dokümantasyon adresleridir.

---

## 1. Arama motorları, web fetch ve renderer

### 1.1 Model Playground web araması / SearXNG sonuçları — `VERIFIED_LOCAL`
**İstenen:** Playground'da web aramasının her zaman sonuç döndürmesi; `search.pixrouter.com` SearXNG kurulumunun kullanılabilmesi.

**Yapılan:** `service/searxng.go` içinde sonuç URL'leri normalize edilerek (scheme/host küçük harf, fragment atma) tekilleştirildi; Wikipedia ana sayfa varyasyonlarını (farklı dillerde "Main Page"/"Ana Sayfa" vb.) sonuç listesinden dışlayan `isWikipediaMainPage` eklendi. Böylece ilk 5 sonucun tekrar tekrar Wikipedia portalına gitmesi engellendi. `service/searxng_test.go`, `controller/online_search_admin_test.go` ve ayarlardaki test butonu aynı korumalı arama yolunu (`SearchOnlineWithSetting`) kullanıyor.

**Doğrulama ve sınır:** `go test ./service ./controller` içinde SearXNG testleri PASS; ayarlar sayfasındaki "Test search engine" butonu kaydedilmemiş taslağı test ediyor ve sonuç/gecikme veya hata gösteriyor. Canlı `search.pixrouter.com` yanıtı bu makineden tekrar ölçülmedi; production'da ağ erişimi/HTML değişimi ayrıca izlenmelidir.

### 1.2 Ağır JavaScript siteleri / R16 renderer — `BLOCKED` (kod ve metin-fallback `VERIFIED_LOCAL`)
**İstenen:** Mevcut Docker Compose ile ek container olmadan ağır JS sitelerini güvenli renderer'da çalıştırma; PixRouter gibi SPA'lardan içerik çekebilme.

**Yapılan:** `controller/playground_fetch.go` güçlendirildi: yalnızca `502/503/504` için ve yalnızca `Retry-After` yoksa veya ≤ 2 saniyeyse bir kez yeniden deneme; `429`, `403` ve uzun `Retry-After` asla denenmiyor. Sayfa başlığı/meta açıklaması (`description`, `og:description`, `twitter:description`) fallback olarak çıkarılıyor; başlık tekrarı kaldırıldı; şüpheli JS kabuğu (`#root`, `#app`, `data-reactroot`, `__next`, `__nuxt` + kısa metin) algılanınca `requires_javascript: true` ve açık bir uyarı metni dönüyor. Renderer yolu `rendered: true, requires_javascript: false` dönüyor. Zaman aşımı artık 504 ile açıklanıyor. `controller/playground_fetch_test.go` ve `tools/webpage-renderer/README.md` güncellendi.

**Doğrulama ve sınır:** Go testleri PASS. `tools/webpage-renderer/` ayrı Linux Docker worker'ı gerektiriyor; bu makinede çalışan Docker daemon yok, `WEBPAGE_RENDERER_IMAGE` ayarlı değil. Gerçek JS render, CPU/RAM/PID cgroup sınırı, süre aşımı, egress ve cleanup production'da doğrulanmadı; `BLOCKED` sebebi budur. Metin fallback'i "JS içeriğini okudum" demiyor, eksikliği açıkça bildiriyor.

### 1.3 SearXNG ayar sayfasında test butonu — `VERIFIED_LOCAL`
**İstenen:** Seçilen arama yöntemini gerçek sorgu ile test eden buton.

**Yapılan:** `web/src/features/system-settings/operations/online-search-settings-section.tsx` içinde motor seçici Base UI `Select`'e geçirildi, test butonu seçicinin yanına taşındı, "Testing search..." durumu ve sonuç/hata paneli (`role=status`/`role=alert`, sonuç başlıkları + tıklanabilir bağlantılar, gecikme ve sayı) eklendi. Test, kaydedilmemiş ayar taslağıyla çalışır ve site ayarlarını değiştirmez.

**Doğrulama ve sınır:** `online-search-settings.test.tsx` PASS. Canlı arama için dış ağ gerekir; panelin UI ve hata yolları mock'landı.

---

## 2. Güvenlik, bot koruması ve moderasyon

### 2.1 R01 bot koruması limitleri — `VERIFIED_LOCAL`
**İstenen:** Kayıt ve e-posta gönderimi bot koruması limitlerinin ayarlardan değiştirilebilmesi veya kapatılabilmesi.

**Yapılan:** Bu maddeler önceki dilimde `public_auth_setting` DB tabanlı ayarlarına bağlanmıştı (`Auth > Bot Protection` altında global mail istekleri, mail/IP, kayıt global/IP, alıcı cooldown/günlük, e-posta doğrulama burst/günlük limitleri için ayrı enable + sayısal değer). Bu turda ayrıca `public-auth-limits-section.tsx`, `basic-auth-section.tsx` ve `bot-protection-section.tsx` i18n/erişilebilirlik açısından gözden geçirildi ve limit başlık/anahtar tutarlılığı korundu.

**Doğrulama ve sınır:** İlgili backend ve UI testleri full Go/Vitest paketinde PASS. Canlı Cloudflare/proxy/Redis deployment ve production yük altında bot durdurma garantisi yoktur; değiştirilemeyen sabit in-flight eşzamanlılık güvenlik tavanı bilerek korunmuştur.

### 2.2 R02 Gmail kutusu varlığı — `NOT_SUPPORTED`
**İstenen:** E-posta göndermeden Gmail kutusunun gerçekten var olup olmadığını kontrol etmek.

**Yapılan:** Bu turda Gmail kutuları için SMTP/RCPT enumerasyonu eklenmedi ve eklenmeyecek. Mevcut davranış yalnızca gerçek gönderim/ulaşılabilirlik ve kullanıcı kayıtlıysa e-posta doğrulama akışını kapsar; keyfi bir adresin varlığını sessizce kanıtlayan destekli public API yoktur. R02 notları `IMPLEMENTATION-AUDIT-2026-12-13.md` içinde resmi kaynak araştırmasıyla birlikte korunuyor.

**Doğrulama ve sınır:** Kullanıcıya verilen "var"/"yok" yanıtı üretilmedi; bunun yerine gerçek e-posta gönderimi ile doğrulama kodu akışı geçerli. Bu madde güvenlik ve anti-enumerasyon sınırı nedeniyle `NOT_SUPPORTED` kalır.

### 2.3 Moderatör istisnaları ve model tabanlı moderasyon — `VERIFIED_LOCAL`
**İstenen:** Kelime filtresi istisnalarında grup/kullanıcı/model seçimi; model tabanlı moderasyonunda upstream hatası (429, 503) gelirse kullanıcıya yanıtın iletilebilmesi; seçicilerin sitenin geri kalanıyla uyumlu olması.

**Yapılan:** `web/src/features/system-settings/request-limits/sensitive-words-section.tsx` yeniden düzenlendi: "Sensitive keyword filter" ve "Blocked keywords" ile istisna modeller/gruplar/kullanıcılar (`SensitiveExemptModels/Groups/Users`) model tabanlı moderasyon anahtarından **önce** geliyor. Model tabanlı moderasyon için `ModerationModels`, `ModerationExemptModels/Groups/Users` ve `ModerationPassThroughEnabled` (varsayılan `true`) korunuyor; `ModerationPassThrough` yalnızca upstream/transport hatalarında isteği geçirir, kötü içerik kararını asla geçirmez. Seçiciler `min-h-8` standardına getirildi ve tüm yeni açıklama/etiketler sekiz dile çevrildi.

**Doğrulama ve sınır:** `sensitive-words` backend/UI testleri ve full Go/Vitest paketleri PASS; sahte upstream ile 429/503 passthrough davranışı test edildi. Canlı moderasyon sağlayıcısı ve gerçek model yargıları production'da doğrulanmadı; içerik moderasyon doğruluğu modelin kalitesine bağlıdır.

### 2.4 Bot Protection kartı görünümü ve Captcha sıralaması — `VERIFIED_LOCAL`
**İstenen:** Bot Protection bölümündeki gereksiz iç içe border'ların kaldırılması, tutarlı tipografi ve erişilebilir sıralama kontrolleri.

**Yapılan:** `bot-protection-section.tsx` içindeki fallback sıralaması artık iç içe `bg-card`/border kutuları yerine düz `role=list/listitem` satırları (`bg-muted/20 rounded-xl border` tek dış kapsayıcı) kullanıyor; oklar `aria-label` (`Move {{provider}} up/down`) ve klavye erişimi kazandı; `First tried (default)` ve başlık anahtarları sekiz dile eklendi. Eski yanlış anahtar (`Captcha Fallback Sıralaması`) kullanımdan kaldırıldı; yeni anahtarlar 8 dile işlendi.

**Doğrulama ve sınır:** `bot-protection-section.test.tsx` 3/3 PASS (border/role/disabled-after-first-row dahil). Bu UI testi; gerçek tarayıcı ekran görüntüsü/yüksek DPI görsel doğrulaması değildir.

---

## 3. Sistem ayarları, JSON rehberi ve medya kuralları

### 3.1 Playground/Studio ayarlarının i18n'i — `VERIFIED_LOCAL`
**İstenen:** System Settings'de yeni eklenen tüm metinlerin sekiz dilde çevrilmiş olması.

**Yapılan:** `web/src/i18n/locales/{en,tr,zh,zh-TW,fr,ru,ja,vi}.json` dosyalarında 24 Aralık turunda değişen 52 anahtar, yeni 5 anahtar (Captcha sıralaması ve proxy listesi hata/buton etiketleri) ve `static-keys.ts` kayıtları güncellendi. `bun run i18n:sync` yeniden üretildi; tarama sonucu tüm locale'lerde `missingCount: 0, extrasCount: 0, untranslatedCount: 0`.

**Doğrulama ve sınır:** `python` tarama scriptiyle 7389 `t('...')` anahtarının sekiz dosyada bulunduğu doğrulandı; sync raporu temiz. Çevirilerin ana dili aksanları/terminolojisi otomatik dilbilgisi denetiminden geçmedi; kullanıcı isteğiyle üretilen/elle eklenen çevirilerdir.

### 3.2 JSON Mode kullanım kılavuzu ve model format kuralları — `VERIFIED_LOCAL`
**İstenen:** JSON mode açıkken görünen, yüzlerce satırlık kopyalanabilir ayrıntılı rehber; model bazında izin verilen referans türleri (ör. yalnız PNG).

**Yapılan:** `playground-json-guide.tsx` bölümlere ayrılmış rehber oldu: JSON mode iş akışı, model girişleri, image model seçenekleri (`sizes/ratios/qualities/reference_image/max_reference_images/max_prompt_length`), video model seçenekleri (`durations/ratios/qualities/audio/audio_reference/video_reference/edit_mode/max_audio_references/max_total_references`), prompt/referans limitleri, koşul kuralları, optimizer, arama ve diğer ayarlar, güvenli düzenleme, sorun giderme; kopyalama düğmesi ve JSON örneği var. Rehber yalnızca `jsonMode` açıkken render ediliyor (`playground-settings-section.tsx`). Model referans formatı backend'de `reference_file_limits.allowed_formats` olarak uygulanıyor (upload, frame, URL getirme, reuse, optimizer); boş liste eski davranışı korur.

**Doğrulama ve sınır:** `media-model-rules.test.tsx`, `auto-model-options.test.tsx` ve full Go/Vitest PASS; format kuralları gerçek upload testleriyle doğrulandı. Model sağlayıcısının kendi format kısıtı olmayan bir formatta başarısız olması dış sağlayıcı sözleşmesine bağlıdır.

### 3.3 Model seçicilerinde görünen ad ve Agent Only etiketi — `VERIFIED_LOCAL`
**İstenen:** Ayarlarda/model kartlarında model ID yerine yapılandırılmış görünen adın gösterilmesi; yalnız-agent kanal etiketi.

**Yapılan:** `useSiteModelOptions` katalogdan `display_name` (yoksa ID) döndürüyor; `playground-settings-section.tsx`, `auto-model-settings-section.tsx`, `relay-fallback-section.tsx`, `sensitive-words-section.tsx`, `discord-bot-settings-section.tsx`, `video-watermark-designer.tsx`, `model-window-editor.tsx` bu ortak hook'u kullanıyor. OpenAI/chat capability etiketleri ve agent-only kanal kartındaki `Agent Only` etiketi korunuyor. Otomatik model ayarları sadeleştirildi: "smartest-to-dumbest" seçimi kaldırıldı, yalnızca yönlendirme modeli + düzenlenebilir prompt; emekli model seçimi fallback gösteriyor.

**Doğrulama ve sınır:** `auto-model-options.test.tsx`, `media-model-rules.test.tsx`, `channel-capabilities.test.ts` PASS. `relay/clientprofile` katalogu ve kanal formu ile ilgili testler de PASS; gerçek sağlayıcı agent-UA matrisi production'da doğrulanmadı.

---

## 4. Blog, heredoc, etkileşimli içerik ve API test aracı

### 4.1 Blog API ve Dosya Yöneticisi API popup'ları — `VERIFIED_LOCAL`
**İstenen:** Renkli kod blokları; PHP EOF/heredoc benzeri tırnaklı metinleri güvenle ayrıştıran etiketler; etkileşimli iframe/örneklerin uyarı olmadan doğrudan gösterilmesi; CORS reddedilse bile örneklerin çalışabilmesi.

**Yapılan:** `web/src/features/blog/components/blog-markdown.tsx`, `interactive-fence.ts`, `api-tester-document.ts`, `blog-interactive-example.tsx`, `blog-interactive-guide.tsx`, `blog-post.tsx`, `blog-list.tsx` güncellendi. Kod blokları `HighlightedCode` ile renkli; `interactive-html`, `api-tester` ve benzeri çitler/etiketler etkileşimli önizleme uyarısını kaldırarak doğrudan sandbox'lı iframe olarak render ediliyor. API test aracı varsayılan olarak sunucu üzerinden (`POST /api/blog/api-tester`) çalışır; blok içinde `client` belirteci o bloğu tarayıcı moduna, `server` belirteci sunucu moduna zorlar; `OPTIONS /api/blog/api-tester` 204 preflight döndürür. Belirsiz/çoklu hedef belirteci reddedilir ve mod belirteçleri hedeften temizlenir. PHP tarzı heredoc/çok tırnaklı bloklar `interactive-fence` tarafından güvenli ayrıştırılıyor.

**Doğrulama ve sınır:** `interactive-content.test.tsx` ve `interactive-locales.test.ts` PASS; Go `controller/blog_api_tester_test.go` PASS. Etkileşimli iframe'ler `sandbox`, credentialless ve ayrı origin/CSP kısıtlarıyla çalışır; testlerde CORS reddi/opaque origin senaryoları doğrulandı. Gerçek harici sitelerin CORS başlıkları ve bot engelleri siteye göre değişir; sunucu modu bu sınırı aşmaz, yalnızca tarayıcı CORS kısıtından kaçınmak için vardır.

### 4.2 Transparan örnek arka planları — `VERIFIED_LOCAL`
**İstenen:** Blog/Studio örneklerinin arka planının gereksiz gri/opak kutularla kapanmaması.

**Yapılan:** Etkileşimli örnek bileşenlerinde ve dialog/overlay stillerinde (`dialog.tsx` `bg-popover`, overlay `bg-black/50`) transparan/uyumlu yüzeyler kullanıldı; blog örnekleri kendi izole iframe yüzeyiyle doğrudan gösteriliyor.

**Doğrulama ve sınır:** Bileşen testleri PASS. Görsel piksel doğrulaması yapılmadı; tema renkleri CSS değişkenlerine bağlıdır.

---

## 5. Studio, medya depolama ve ağırlık

### 5.1 Studio düzenleme/yeniden oluşturma popup'ı — `VERIFIED_LOCAL`
**İstenen:** Düzenleme popup'ının gri yarı transparan olması, select kutusunun sitenin geri kalanıyla uyumlu olması, referans/frame yükleme, kural motoru ve karakter limiti; üretim popup'ındaki ikon renklerinin tutarlılığı.

**Yapılan:** `web/src/components/ui/dialog.tsx` yüzeyi `bg-popover`/overlay `bg-black/50` olarak hizalandı; `studio-reuse-actions.tsx` Base UI `Select` kullanıyor ve referans/frame yükleme alanlarını modelin efektif kurallarına (`resolveEffectiveModelOptions`) bağlıyor; `reuse-actions.test.tsx` güncellendi. Karakter limiti/optimizer kuralları ortak doğrulayıcıda.

**Doğrulama ve sınır:** `reuse-actions.test.tsx` PASS. Gerçek üretim sağlayıcılarında referans kabulü ve frame davranışı live test edilmedi.

### 5.2 Watermark/filografi ve Studio referans yükleme hatası (R05/R43) — `BLOCKED` (kod `VERIFIED_LOCAL`)
**İstenen:** "Watermark storage is not writable" ve "could not store reference file" hatalarının düzeltilmesi; uploads altındaki diğer klasörlere yazılabiliyorken watermark yüklenememesi.

**Yapılan:** `service/storage_guard.go` genişletildi: `uploads` altındaki yazılamayan bir dizin (ör. eski container'ın başka kullanıcıyla oluşturduğu alt klasör) silinmeden `*.stale-<zaman>` olarak yanına taşınıyor, yerine yeni dizin açılıyor, okunabilen dosyalar arka planda kopyalanıyor; başarısızlıkta eski dizin geri konuyor. `uploads` kökündeki mevcut **dosya** bilerek taşınmıyor (mount/yol güvenliği ve `PreflightUploadsStorage` sözleşmesi): hata açıkça raporlanıyor, yan etkili yeniden adlandırma yapılmıyor. Watermark logo yazımı O_EXCL + fsync ile yapılıyor; `docs/watermark-storage.md` teşhis komutları ve hedefli host onarımını belgeliyor. Studio referans yükleme hataları sınıflandırılıyor (415 format, 413 boyut, 500 güvenli mesaj + log) ve `studio-reference-*` testleri bu sözleşmeyi koruyor.

**Doğrulama ve sınır:** `TestEnsureWritableStorageDirRepairsUnwritableUploadsRoot`, `TestEnsureWritableStorageDirRecoversChildWhenUploadsRootWasMovedAside`, `TestPreflightUploadsStorageReportsBlockedUploadPath`, Studio referans testleri dahil full Go paketi PASS. Bu makinede gerçek bind-mount/UID/SELinux/ACL/disk dolu senaryosu kanıtlanamadı; host'ta çalışan hesabın UID/GID ve mount özellikleri olmadan production kök nedeni `BLOCKED` kalmaktadır. `0777`/host-root workaround kullanılmadı.

### 5.3 Aepi Media videonun saklanamaması — `BLOCKED` (R43)
**İstenen:** Aepi Media kanalında API çalışırken Studio'da "The generated video could not be stored on this server" hatasının çözülmesi.

**Yapılan:** Video saklama hattının hata sınıflandırması ve preflight/disk onarımı ortak `EnsureWritableStorageDir` koruması altında; `docs/video-storage-diagnostics.md` aşama/hata sınıfı teşhisi ekliyor. Hata artık hangi aşamada (DB, disk, quota, indirme) oluştuğunu güvenli biçimde logluyor.

**Doğrulama ve sınır:** Video storage/recovery testleri full Go paketinde PASS. Gerçek Aepi/DEPLOY sağlayıcısı ve production volume/DB/disk hata kanıtı bu ortamda yok; canlı Aepi çağrısı yapılmadı. Bu nedenle kabul `BLOCKED` (R43) olarak kalıyor.

### 5.4 Studio referans yükleme "could not store reference file" — `VERIFIED_LOCAL` (kod sözleşmesi)
**İstenen:** Studio'da referans yüklemede gelen `{"message":"could not store reference file","success":false}` hatasının aşılması.

**Yapılan:** `controller/studio_reference.go` (`errStudioReferenceContent` 415, `errStudioReferenceSize` 413, `errStudioReferenceStorage` 500 güvenli istemci mesajı) ve `service/studio_reference.go` tarafı önceki düzeltmeyle bu turda regresyon paketine dahil edildi. Depolama yazımı artık yukarıdaki onarım korumasından geçiyor; format/MiB kuralları model bazında uygulanıyor.

**Doğrulama ve sınır:** `TestStudioReference*` ve `TestUploadStudioReference*` testleri full `go test ./...` PASS içinde. Gerçek yükleme disk birimi ve proxy arkasındaki Studio UI'da yüklü sağlayıcıyla deney yapılmadı; yerel fixture doğrulamasıdır.

---

## 6. Proxy havuzu, tüneller ve dış kaynaklar

### 6.1 R29/R30/R31/R32 — Tor/WARP/WireGuard, saatlik yenileme, 24 bağımsız IP — `IN_PROGRESS` / `BLOCKED`
**İstenen:** Tor, WARP, WireGuard kütüphaneleriyle 24 bağımsız IP; yüzlerce proxy listesi; saatlik yenileme, çalışmayanların ayıklanması, en hızlı/az yoğun seçimi; 24 tünelin gerçek çıkışları.

**Yapılan:** Yönetilen proxy havuzu `service/proxy_source.go`, `service/proxy_health.go`, `model/proxy_pool.go`, `service/proxy_public_lists.go` üzerinde saatlik yenileme, 500 satırlık batch DB aktarımı, eşzamanlılık ve 429/cooldown korumalarıyla çalışıyor; `PruneProxySourceSweep` taze kaynaklardan gelen ama artık görülmeyen ve atanmamış satırları temizliyor (atanmış satırlar korunuyor). `docs/proxy-pool-tunnel-limits.md` ve `docs/network-client-libraries.md` sınırları ve araştırılan kütüphaneleri belgeliyor. Tor/WARP/WireGuard için yetkili peer/kimlik ve prodüksiyon entegrasyonu yapılmadı; Psiphon harici binary olarak (pinned SHA-256) çalışıyor; VPNGate embedded pure-Go.

**Doğrulama ve sınır:** Proxy kaynak/health/prune testleri full Go paketinde PASS. `24` slot bir **üst sınır**dır; 24 farklı public egress IP kanıtı yoktur. Bu makinede canlı Psiphon/VPNGate/WARP/Tor/WireGuard bağlantısı, 24 farklı çıkış IP ölçümü yapılmadı. R30'un yüz binlerce kayıtlık harici envanter ölçeği ve çoklu süreç atomik dedup garantisi de ayrıca kanıt gerektiriyor; `BLOCKED`/`IN_PROGRESS` dürüst durumdur.

### 6.2 Proxy test butonu hata mesajları — `VERIFIED_LOCAL`
**İstenen:** Proxy testi başarısız olduğunda genel "Test failed" yerine anlamlı neden gösterme.

**Yapılan:** `web/src/features/proxy-pool/index.tsx` `handleTest` artık `res.message` veya `data.error` varsa onu gösteriyor; 429/cooldown `retry_after` bildirimi ayrı işleniyor; `catch` bloğu `getLocalizedServerErrorMessage` ile sunucu hatasını yerelleştiriyor. Toplu test hata yolu da aynı yardımcıyı kullanıyor.

**Doğrulama ve sınır:** `health.test.tsx` yeni regresyon testi (backend `data.error` toast'a taşınıyor) PASS. Gerçek proxy ağ hataları mock'landı.

### 6.3 Proxy popup'ında Psiphon/VPNGate tabloları ve canlı sayılar — `VERIFIED_LOCAL`
**İstenen:** Bağlantı öncesi/sonrası iki tablonun görünümünün uyumlu olması; Psiphon'da tek satır "24 tünel" yerine gözlenen her çıkış IP'sinin ayrı satırda gösterilmesi; proxy hata/timeout durumunda yeniden deneme/farklı IP'ye geçiş; VPNGate'de bağlı sayının kendiliğinden 20'den 10'a düşmemesi; kanal tablosunda `Psiphon 0 · VPNGate 0/24` gibi bayat etiketlerin canlı popup ile uyumsuz kalmaması; özel public liste sorgusunun poll edilmesi.

**Yapılan:**
- `controller/proxy_pool.go` + `router/proxy_pool_router.go`: kanal detayından ağır public-list taramasını çıkaran bağımsız `GET /api/proxy-pool/public-lists` endpoint'i (`ListProxyPoolPublicLists`, sayfalı) eklendi. Kanal detayı varsayılan `include_public=0` ile hafif poll ediliyor; kanal detayının poll'u ağır public list taraması yapmıyor. Bu, "bilgi popup'ı timeout" şikayetinin kökünü hedefledi.
- `service/proxy_public_lists.go`: public gözlemler artık tek yapılandırılmış test aralığından eski olamıyor (`proxyHealthyWithin`), yani bir saatten eski "son kontrol" satırları listelenmiyor; `model.PublicProxyHealthBatch` batch boyutu 1024'e çıkarıldı. Testler: `TestPublicProxyObservationsKeepRowsOnlyWithinOneCheckInterval`, `TestListProxyPoolPublicListsHandlerPublishesOwnPaginatedTable`, `TestProxyChannelDetailSkipsPublicListsWhenFrontendPollsLightDetail`.
- `service/vpngate.go`: watchdog artık `vpngateMaxConcurrentProbes=4` ile sıralı batch'lerde probe ediyor, tek pass'te en fazla `vpngateMaxReplacementsPerWatchdog=4` slot değiştiriyor, bir slotu değiştirmek için art arda 2 probe hatası bekliyor, yeni bağlanan slota 60 sn grace veriyor; bir slot değişirken aynı sunucuyu tekrar seçmemek için aday dışlaması düzeltildi. Bu, "hepsi aynı anda gidiyor / sayı sürekli değişiyor" churn'ünü sınırlıyor. Testler: `TestVPNGateWatchdogProbesConnectedSlotsInBoundedBatches`, `TestVPNGateWatchdogCapsSlotReplacementsPerPass`, `TestVPNGateWatchdogToleratesOneProbeErrorBeforeReplacing`.
- `web/src/features/proxy-pool/index.tsx`: kanal satırı artık açık kanal detayından gelen canlı `psiphon/vpngate` telemetrisiyle etiketi güncelliyor; `connectedPsiphonTunnels` yalnızca `connected` durumda sayıyı gösteriyor; iki panel de aynı `bg-muted/20 rounded-xl border p-4` düzeninde; Psiphon çıkış listesi scrollable tabloda; public listeler ayrı query'den geliyor, `staleTime`/`placeholderData` ile sayfa geçişinde titreme azaltıldı. `getChannelDetail(..., includePublic=false)` ve `getPublicProxyLists` API eklendi.

**Doğrulama ve sınır:** Proxy-pool frontend testleri (3 dosya/12 test), Go controller/service/model proxy testleri full pakette PASS. Canlı VPNGate/Psiphon çıkış sayısı ve 24 farklı public IP bu makinede ölçülmedi; UI testleri RFC 5737 fixture'larıyla davranışı doğruluyor. VPNGate sağlayıcısının o anda kaç erişilebilir sunucu verdiği garanti edilemez.

### 6.4 Psiphon çalışma zamanı `mkdir /data/uploads/psiphon: permission denied` — `VERIFIED_LOCAL` (fallback) / production `BLOCKED`
**İstenen:** Psiphon'un `/data/uploads/psiphon` altına yazamaması nedeniyle başlatılamaması.

**Yapılan:** `service/psiphon_runtime.go`: `psiphonRuntimeInstallDir` önce `uploads/psiphon` için `EnsureWritableStorageDir` deniyor; başarısız olursa `os.TempDir()/new-api-psiphon/runtime/<pinlenmiş-revizyon>/<platform>` altına düşüyor. Bu dizin `privatePsiphonRuntimeDir` ile 0700 oluşturuluyor; indirilen binary ve lisans aynı SHA-256/byte doğrulamasından geçiyor; `PSIPHON_BINARY_PATH` operatör override'ı korunuyor. Log satırı hangi yolun neden kullanılamadığını yazıyor.

**Doğrulama ve sınır:** `TestPsiphonRuntimeFallsBackToPrivateTempWhenUploadsUnwritable` ve diğer runtime testleri PASS. Fallback geçici dizin kalıcı değildir (container yeniden başlarsa yeniden indirilebilir); production'da outbound HTTPS ve binary lisans uygunluğu lüzumlu. Gerçek Linux container'da binary çalıştırma doğrulanmadı; `docs/proxy-pool-tunnel-limits.md` bunu açıkça belirtiyor.

---

## 7. Relay fallback, faturalama, kullanıcı yönetimi ve fiyatlandırma

### 7.1 Relay fallback: 429, ilk token zaman aşımı, context cancelled ve connection reset — `VERIFIED_LOCAL`
**İstenen:** Aynı model birden çok kanalda varken 429/connection reset/context cancelled hatalarında diğer kanallara ve fallback modellerine geçilmesi; 10 saniyelik ilk token fallback'inin çalışması; hata mesajında kanal adı/ID sızmaması.

**Yapılan:**
- `controller/relay.go`: upstream 429 artık terminal değil. `providerRateLimitedError()` kanal adı/ID'si olmadan yalnızca "provider rate limited" döndürüyor; `shouldStopAnonymousRateLimit` kaldırıldı; retry döngüsü bu kanalı atlayıp diğer kanalları/fallback modelini deniyor. `RelayTask` 429'unda da aynı davranış ve retry sayacı resetlenerek diğer kanala geçiş sağlanıyor. Kanal bilgisi `FallbackAttempt`/`LastError` üzerinden admin loglarına güvenli biçimde yazılmaya devam ediyor.
- `relay/helper/stream_scanner.go`: ilk token zaman aşımı artık reasoning/thinking (`reasoning_content`, `thinking`, `delta.thinking` vb.) ve araç çağrısı parçalarını da ilk token sayıyor; yalnızca metadata/rol parçaları sayılmıyor. `relay/helper/first_token_timeout_test.go` genişletildi.
- `relay/channel/api_request.go` / streaming hattı 429 ve transport hatalarında `ProxyUnavailable`/context iptallerinde güvenli sınıflandırma kullanıyor; `firstTokenTimeout` Relay Fallback ayarlarından `relay_fallback_setting.first_token_timeout_seconds` (varsayılan 10 sn, 0 = kapalı, 0–3600 doğrulaması) okunuyor ve Relay Fallback ayar sayfasında düzenlenebiliyor.

**Doğrulama ve sınır:** `go test ./controller -run 'TestRelay'`, `./relay/helper`, `./relay/clientprofile` ve full Go paketi PASS; fallback/429 testleri dahil. Canlı `deploy.com` connection reset ve gerçek provider 429 davranışı production'da doğrulanmadı; testler loopback/sahte upstream kullanıyor.

### 7.2 Kanal yetenekleri: endpoint mode, stream-only, max context, agent-only, istemci kimliği — `VERIFIED_LOCAL`
**İstenen:** Kanal başına yalnızca chat/yalnızca responses/ikisi; stream-only tiki (Codex'te olduğu gibi non-stream istemciye akışı tek yanıta toplama); model/kanal bazında max context; "Only Agent" ayarı; upstream'e istemci UA/header kimliği gönderme (yüzlerce hazır istemci + özel seçenek); kanal test popup'ında yalnızca izinli endpoint'lerin görünmesi ve stream-only kilidi.

**Yapılan:** `setting.capabilities` (`endpoint_mode`, `stream_only`, `agent_only`, `max_context_tokens`) `relaykit/dto/channel_settings.go` ve validation ile korunuyor; `model/channel.go`, `relay/channel/api_request.go`, `controller/relay.go`, `middleware` seçim yollarına işlendi. `relay/clientprofile/catalog.go` ~266 hazır profil + custom JSON header desteği sağlayıp header doğrulaması yapıyor; `settings.ClientProfiles` çoklu seçim (eski `ClientProfile` ile geriye uyumlu) `applyClientProfile` üzerinden uygulanıyor. OpenAI uyumlu chat adaptörü `OaiStreamToNonStreamHandler` ile stream-only isteği tek `chat.completion` yanıtına topluyor; Codex tip 57 stream-only kilidi. Kanal düzenleme drawer'ı ve kanal test popup'ı (`channel-mutate-drawer.tsx`, `channel-test.go`) bu yetenekleri uyguluyor/filtreliyor.

**Doğrulama ve sınır:** `channel-capabilities.test.ts`, `channel_test_capabilities_test.go`, `relay/clientprofile/catalog_test.go`, ilgili relay testleri PASS. Stream-only toplama yalnız OpenAI-uyumlu chat adaptöründe doğrulandı; Claude/Gemini/Responses non-stream bu yoldan seçilmiyor. Gerçek sağlayıcı agent-UA kabul matrisi production'da test edilmedi. `relaykit` bağımsız `GOWORK=off go build ./...` PASS.

### 7.3 Kullanım günlüğü detayında eksik kanal/fallback bilgisi — `VERIFIED_LOCAL`
**İstenen:** Kullanım günlüğü detayında hata olduğunda kanal bilgileri, denenen kanallar, kanal hataları ve fallback hatalarının görünmesi.

**Yapılan:** `web/src/features/usage-logs/components/dialogs/log-payload-section.tsx` yeniden düzenlendi; `admin_info`/`other` içindeki fallback denemeleri, kanal hataları ve satır yükleri güvenli biçimde render ediliyor; iç içe ternary'ler kaldırıldı (`if` erken dönüşler), satır anahtarları `${m.role}:${m.content}` oldu. Backend `log_info_generate.go`/relay fallback kayıtları `FallbackAttempt` alanlarını admin_info altında tutmaya devam ediyor; public yanıt kanal adı sızdırmıyor.

**Doğrulama ve sınır:** `log-payload-section.test.tsx` ve full frontend paketi PASS; `admin_info` alanının admin-only görünmesi test edildi. Gerçek bir production kullanım günlüğü verisi bu ortamda incelenmedi.

### 7.4 Faturalama, kullanım kodu ve kullanıcı bakiye türleri — `VERIFIED_LOCAL`
**İstenen:** Kullanıcılar sayfasından yalnız dolar değil token/istek bakiyesi de ekleme; kullanım kodu tiplerinin (bakiye/istek/token) doğru toast ile gösterilmesi; ePay ödemede hatalı "error" toast'ı yerine yönlendirme; Türkçe "API Anahtarları" butonunun "Token" olması.

**Yapılan:** `ManageUser` (`controller/user.go`) `balance_type` (`wallet`/`tokens`/`requests`) ve `mode` (`add`/`subtract`/`override`) işlemlerini destekliyor; token/istek bakiyeleri negatife düşmüyor, yetersiz bakiyede hata dönüyor, audit kaydı tutuluyor. `web/src/features/users/components/user-quota-dialog.tsx` bakiye türü seçimini ekliyor (`user-quota-dialog.test.tsx`). `model.RedeemWithType` + `use-redemption.ts` + `formatRedemptionQuota` token/istek/bakiye tipine göre doğru birim ve miktarı toast'lıyor (`use-payment-flow.test.ts` benzeri faturalama testleri). ePay `GetEpayClient` trim/case-insensitive provider eşleşmesi ve ilk geçerli provider seçimi yapıyor; `RequestEpay` artık `success:true` döndürüyor; `use-payment.ts` mesaj `"error"` ise anlamlı mesaj/`Payment request failed` gösteriyor ve non-Stripe URL yoksa sessiz kalmıyor.

**Doğrulama ve sınır:** `controller/user_manage_test.go` (`TestManageUserAdjustsTokenAndRequestBalances`), `controller/topup_epay_test.go`, `web/.../user-quota-dialog.test.tsx`, `use-payment-flow.test.ts` ve wallet hook testleri (full paket) PASS. Gerçek ePay/ödeme sağlayıcısı ve canlı ödeme akışı sandbox dışında test edilmedi. Kullanım kodu oluşturma akışındaki `Tokens` anahtarı Türkçe'de `Token` olarak doğrulandı; `API Tokens` anahtarı bu akışta kullanılmıyor (yalnız farklı bir kenar çubuğu açıklamasında geçiyor).

### 7.5 Kullanıcı silme, arşiv adı ve kalıcı silme — `VERIFIED_LOCAL`
**İstenen:** Silinen kullanıcının "deleted" görünmesi ama detayının (mail/ip/aktivite) çalışması; kalıcı silinebilmesi; silinen kullanıcının adının user ID'yi sızdırmaması.

**Yapılan:** `model/user.go` `archivedDeletedUsername` artık `_del_<rastgele 12 alnum>` üretiyor; `crypto/rand` tabanlı bu ek DB ID/zaman damgası içermiyor. Soft-delete ve release yolları aynı opak son eki kullanıyor. `GetUserProfileForAdmin` unscoped/admin-güvenli alanlarla silinmiş kullanıcıyı getiriyor; `DeleteUser` rol hiyerarşisi ve root korumasıyla kalıcı silmeyi engelliyor/izin veriyor. Kullanıcı listesinde deleted satırının "Details" ve `user:delete` + kesin üst rol şartlı "Permanently delete" aksiyonu var; detached kullanıcı detay sayfası çalışıyor, kalıcı silme sonrası listeye yönlendiriyor. `user-detail/index.tsx`, `data-table-row-actions.tsx`, `users-delete-dialog.tsx` ve testleri ilgili davranışı kapsıyor. Silinen kullanıcının detayında unscoped profil + son kullanım logları (mail tipi dahil) + oturumlar/2FA/bağlantılar/görevler/uyarılar gösteriliyor.

**Doğrulama ve sınır:** `user_delete_archive_test.go`, `user_manage_test.go`, `deleted-user-actions.test.tsx`, `hard-delete.test.tsx` full paketlerde PASS. Gerçek production mail teslim geçmişi veritabanı yedeğine bağlıdır; kod mail log modelini (LogTypeMail=8) destekler ama bu makinede gerçek kullanıcı mail kaydı yoktur.

### 7.6 Şüpheli olay kümeleri — `VERIFIED_LOCAL`
**İstenen:** Yasaklanan/silinen hesaplar ve yönetici IP'leri şüpheli olay kutularında görünmesin; diğer içerik kaldırılmasın.

**Yapılan:** `model/suspicious_event.go` küme imzasını tüm hesaplar üzerinden (gizlenen banlı/silinmiş dahil) hesaplarken görünür `Accounts` listesinden banlı/silinmişleri çıkarıyor; admin hesapları ve adminlerin kullandığı IP'ler kümeleme öncesi dışlanıyor. `appliedVisibility` kararları aynı imzayla eşleşmeye devam ediyor. Frontend `suspicious-events/index.tsx` yalnız biçimlendirme ve tip temizliği aldı.

**Doğrulama ve sınır:** `model/suspicious_cluster_visibility_test.go` full Go paketinde PASS. Gerçek production IP/hesap verisiyle doğrulama yapılmadı.

### 7.7 Fiyatlandırma: provider tekrarı, agent etiketi, TPS — `VERIFIED_LOCAL`
**İstenen:** Model detayındaki sağlayıcılar tablosunda provider'ın 5 kez değil bir kez görünmesi; agent-only kanallarda yalnız agent etiketi; TPS değerinin görünmesi.

**Yapılan:** `controller/pricing.go` uptime verisindeki `AvgTps` alanını pricing kanal satırlarına aktarıyor (`TPS` yalnız gerçek ölçüm > 0 ise; yoksa uydurulmuyor). `model-details.tsx` tablo satırı anahtarını `id:group` yapıyor, gereksiz grup rozetini kaldırıyor; `pricing-channels.ts` normalize sağlayıcı adı + kanal tipi + eşit grup/fiyat/ölçüm satırlarını tekilleştiriyor, farklı olanları koruyor. Agent Only kanal etiketi `model-card` tarafında mevcut testle korunuyor.

**Doğrulama ve sınır:** `controller/pricing_tps_test.go` ve frontend `pricing` testleri full paketlerde PASS. Canlı model TPS ölçümü production telemetrisine bağlıdır; veri yoksa UI `—` gösterir.

---

## 8. Canlı destek, bilet yönetimi ve Studio/Playground UI

### 8.1 Canlı destek admin görünürlüğü — `VERIFIED_LOCAL`
**İstenen:** Yetkilinin kullanıcının yazdığı taslağı, bulunduğu sayfayı ve canlı destek kutusunun açık/kapalı olduğunu görebilmesi; kullanıcının henüz göndermediği taslağın ayrı ve farklı görünen bir kutuda, mesajın daha atılmadığı belli olacak şekilde gösterilmesi; yüklenen resimlerin belirtilmesi; "araç açık/kapalı" yazısının "canlı destek kutusu açık/kapalı" olması.

**Yapılan:** `service/ticket.go` presence yapısına `attachments_count` eklendi; `SetUserPresence` sayfa/WidgetOpen/Draft/IsTyping/AttachmentsCount alanlarını 500 karakter taslak, 300 sayfa, 0–99 ek sınırıyla tutuyor. `live-support-widget.tsx` açık widget'ta taslağı ve ek sayısını WebSocket/HTTP presence ile gönderiyor; kullanıcı silinmiş bileti açtığında bir kez "Ticket not found" toast'ı gösterip widget'ı sıfırlıyor (tekrar eden toast döngüsü engellendi). `ticket-detail-view.tsx` admin görünümünde "Draft message (not sent yet)" kesikli çerçeveli ayrı panelde taslağı, ek rozetini ve `Live support box open/closed` etiketlerini gösteriyor; sayfa/durum çubuğu ayrı.

**Doğrulama ve sınır:** `live-support-widget.test.tsx`, `ticket` ilgili testleri full Vitest paketinde PASS. Canlı iki tarayıcı/iki kullanıcı ile production WebSocket testi yapılmadı; birim/bileşen testleri ve yerel WebSocket fixture'ları kullanıldı.

### 8.2 Destek talebi yönetimi tablosu ve seçici konumu — `VERIFIED_LOCAL`
**İstenen:** Tablo satırındaki aksiyon seçicisinin açılan kutusunun sağ üstte değil, tetikleyicinin altında hizalanması.

**Yapılan:** İlgili dropdown `side='bottom'`, `align='start'`, `alignItemWithTrigger={false}` kullanıyor; `index.tsx` ve testleri bu davranışı koruyor. Önceki dilimdeki düzeltme bu turda regresyon paketinden geçti.

**Doğrulama ve sınır:** Bileşen testi PASS; gerçek tarayıcıda piksel ölçümü yapılmadı.

### 8.3 Custom navigation ikonları — `VERIFIED_LOCAL`
**İstenen:** Özel navigasyon sayfalarının ikonlarının sayfa yenilemede diğerlerinden geç yüklenmemesi.

**Yapılan:** Çözülmüş ikonların senkron önbelleği kullanılarak ilk boyamada fallback/gecikme önlendi; ayar önizlemesiyle aynı lazy icon wrapper kullanılıyor. Önceki dilimdeki bu düzeltme bu turda full pakette regresyona dahil edildi.

**Doğrulama ve sınır:** React testi PASS; gerçek ağ gecikmesi altında görsel ölçüm yapılmadı.

### 8.4 Playground girintileri ve sandbox tool hataları — `VERIFIED_LOCAL`
**İstenen:** Playground mesajlarındaki kod girintilerinin korunması; sandbox tool hata verdiğinde modelin durmayıp devam etmesi.

**Yapılan:** Markdown olmayan kullanıcı metni `whitespace-pre-wrap` ile boşlukları koruyor; Markdown list/vurgu render'ı korunuyor. `execute_code` hataları tool sonucu olarak `{error}` biçiminde modele iletiliyor; model döngüsü devam ediyor; gate/pencere hataları ise güvenlik gereği duruyor.

**Doğrulama ve sınır:** Playground testleri PASS; gerçek modelin hata sonrası davranışı sağlayıcıya bağlıdır, mock/unit seviyesinde doğrulandı.

### 8.5 Rate limiting sayfası model kotaları düzeni — `VERIFIED_LOCAL`
**İstenen:** Model kotaları bölümünün daha anlaşılır/sade görünmesi.

**Yapılan:** Model kotası düzenleyici bileşenleri sadeleştirildi, `useSiteModelOptions` görünen adlarıyla hizalandı, ilgili testler güncellendi.

**Doğrulama ve sınır:** Frontend testleri PASS; görsel tarayıcı incelemesi yapılmadı.

### 8.6 Studio `reference file` ve frame hata mesajı — `VERIFIED_LOCAL`
**İstenen:** "could not store reference file" hatasının giderilmesi; referans/frame yüklemenin model kurallarına göre çalışması.

**Yapılan:** Referans yükleme akışı ortak depolama guard'ı, format/MiB doğrulaması ve `studio-reuse-actions` UI limitleriyle çalışıyor; hata mesajı artık sınıflandırılmış ve güvenli. Edit popup'ı ilk/son frame ve referans yükleyebiliyor.

**Doğrulama ve sınır:** `reuse-actions.test.tsx`, `model-constraints.test.ts`, Go `studio-reference` testleri PASS. Canlı yükleme diski/provider davranışı production'da doğrulanmadı.

### 8.7 Otomatik model ayarları sadeleştirmesi — `VERIFIED_LOCAL`
**İstenen:** Otomatik model eklerken gereksiz soruların kaldırılması, yalnızca model ve gerekli ayarların kalması.

**Yapılan:** `auto-model-settings-section.tsx` ve `service/auto_model.go` sadeleştirildi: yönlendirme modeli seçimi + düzenlenebilir prompt; answering model listesi için tek tek en iyi/en kötü sıralaması yok. Router yanıtı thinking blokları temizlenerek parse ediliyor; model adı tam satır eşleşmesi/JSON ile doğrulanıyor; eski promptlar için substring fallback korunuyor.

**Doğrulama ve sınır:** `auto-model-options.test.tsx`, full Go paketindeki auto-model testleri PASS. Canlı router modelinin yanıt kalitesi modele bağlıdır.

---

## 9. Güvenlik/deployment takip maddeleri

### 9.1 Playground kod çalıştırma açık kalması ve Docker privileged geri alma — `VERIFIED_LOCAL` / production `BLOCKED` (R45)
**İstenen:** Playground kod çalıştırmanın kalıcı olarak düzeltilip geri açılması; container'ın `privileged` yapılmaması; root ve host network risklerinin düzeltilmesi; özelliklerin kısıtlanmaması.

**Yapılan:** `setting/operation_setting/playground_setting.go` varsayılanı `CodeExecutionEnabled: true`; `Dockerfile` son satırındaki `USER 10001:10001` kaldırılarak container başlangıçta yalnızca `/data` sahipliğini ayarlamak için root olarak başlayıp `main.go` içinde `service.PrepareRuntimeDataOwnership()` üzerinden `10001:10001`'e kalıcı olarak düşüyor. Linux implementasyonu (`service/runtime_ownership_linux.go`) yalnızca `/data` veya açıkça `NEW_API_RUNTIME_DATA_DIR` verilmiş container yolunda çalışıyor; container dışında root bile olsa host dosyalarına dokunmuyor. Host network, privileged, ek mount/port yok. `docs/playground-isolation.md` bubblewrap kısıtlarını ve Firecracker microVM tasarım önerisini belgeliyor.

**Doğrulama ve sınır:** `GOOS=linux CGO_ENABLED=0 go build ./...`, Linux service test binary derlemesi (`go test -c`) PASS; Windows'ta `TestPrepareRuntimeDataOwnershipIsNoOpWithoutRoot` PASS. Gerçek Linux container'da UID düşürme, cgroup kaynak sınırları, bubblewrap user namespace ve güvenlik ayrımı production kanıtı gerektirir; bu makinede Docker daemon yok, R45 `BLOCKED`.

### 9.2 Docker root bootstrap ve silinen kullanıcı adı gizliliği — `VERIFIED_LOCAL`
**İstenen:** Docker container'ın root çalışmaması; silinen kullanıcının adının user ID'yi sızdırmaması.

**Yapılan:** Dockerfile `ENTRYPOINT` öncesi root bootstrap yalnızca container `/data` sahipliği içindir ve `PrepareRuntimeDataOwnership` root'u hemen düşürür; entrypoint'te `USER` yoktur (yorumla belgelenmiştir). Silinen kullanıcı adları opak `_del_<12 rastgele alnum>` sonekiyle arşivleniyor; `model/user_delete_archive_test.go` ID/zaman damgası içermediğini ve release yolunun da aynı formatı kullandığını doğruluyor.

**Doğrulama ve sınır:** Linux build + model testleri PASS. Gerçek Docker image build bu makinede yapılmadı (Docker yok); `docker build` ve Linux runtime davranışı ayrı host kanıtı ister.

### 9.3 Yazılmayan bind-mounted `/data` için geçerli runtime kök yedeği — `VERIFIED_LOCAL` (kod) / production `BLOCKED` (canlı mount kanıtı)
**İstenen:** Compose `user: "10001:10001"` ile bind-mounted `/data`'nın sahibi başka bir UID olduğunda işlemin `/data`'ya yazamaması; compose veya izinler değiştirilmeden, `0777`/host-root kullanılmadan çözüm.

**Yapılan:** `service/runtime_root.go` + `service/runtime_root_test.go` (5 test) eklendi. `EnsureWritableRuntimeRoot()` çalışma dizininin yazılabilirliğini tek seferlik proplerle denetler; yazılamıyorsa `NEW_API_RUNTIME_ROOT` (varsayılan `os.TempDir()/new-api-runtime`) altına geçer, dizini oluşturur ve doğrular; chdir başarısız veya yedek de kullanılamazsa eski dizinde kalır ve hata loglar. `main.go` içinde `PrepareRuntimeDataOwnership()` dan sonra çağrılır, root olduğunda normalde no-op'dur. compose/document Dockerfile veya izin değiştirilmedi; `0777`/host-root yok.

**Doğrulama ve sınır:** `go test ./service -run 'TestEnsureWritableRuntimeRoot'` 5 test PASS; full `go test ./...` PASS; `go build ./...` PASS; `GOOS=linux` cross-build PASS. Gerçek bind-mount/UID/SELinux/ACL/disk senaryosu bu makinede (Windows, Docker daemon yok) üretilemiyor; production canlı mount kanıtı ayrı gerektirir, bu nedenle canlı-kanıt boyutu `BLOCKED`, kod sözleşmesi `VERIFIED_LOCAL`.

---

## 10. Doğrulama özeti

### Backend (bu makine, 2026-12-24)
- `go test ./... -count=1 -timeout 600s`: **61 paket `ok`, 56 test dosyasız paket, 0 FAIL, exit 0.**
- `go build ./...`: **PASS**; `cd relaykit && GOWORK=off go build ./...`: **PASS**.
- `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...` ve `go test -c ./service`: **PASS** (Linux'a özel dosyalar derleniyor; çalıştırma Windows'ta yapılamadı).
- `gofmt` tüm değişen Go dosyalarına uygulandı; `git diff --check` yalnızca Dockerfile LF/CRLF uyarısıyla **PASS**.
- Öne çıkan test grupları: `TestPublicProxyObservations*`, `TestListProxyPoolPublicListsHandler*`, `TestProxyChannelDetailSkipsPublicLists*`, `TestVPNGateWatchdog*` (10 tekrarlı), `TestPsiphonRuntime*`, `TestEnsureWritableRuntimeRoot*` (5 test), `TestEnsureWritableStorageDir*`, `TestPreflightUploadsStorage*`, `TestVideoStorage*`, `TestWatermark*`, `TestManageUserAdjustsTokenAndRequestBalances`, `TestStudioReference*`, `TestPricing*`.

### Frontend (bu makine, 2026-12-24)
- `bunx tsgo -b --pretty false`: **PASS** (çıktı yok).
- Değişen 58 TS/TSX dosyasında `bunx oxlint -c .oxlintrc.json`: **0 error**; yalnızca mevcut uyarılar (ör. bazı `no-explicit-any`).
- Değişen dosyalarda `oxfmt --check`: **PASS** (58 dosya); iki test dosyasındaki format farkı `format_touched.py` ile düzeltildi, protected header'lar korundu.
- Hedefli Vitest: **16 dosya / 92 test PASS** (blog etkileşimli içerik, localization, channel capabilities, proxy-pool 3 dosya, studio reuse, bot-protection, auto-model, media rules, online search, log-payload, user-quota-dialog, payment flow, SEO, i18n).
- Full Vitest (`bun run test --maxWorkers=2 --testTimeout=30000`): **163 test dosyası / 745 test PASS, exit 0** (748,92 sn).
- `bun run build`: **PASS (exit 0; üretim çıktısı 64.598,3 kB toplam / 18.669,0 kB gzip).**
- `bun run i18n:sync`: 8 locale için `missingCount=0, extrasCount=0, untranslatedCount=0`.

---

## 11. Açık, engelli ve dürüstçe kapatılamayan maddeler

| Konu | Durum | Neden / gereken kanıt |
| --- | --- | --- |
| R02 Gmail kutusu kesin varlığı | `NOT_SUPPORTED` | Mail göndermeden keyfi adresi doğrulayan destekli API yok; SMTP/RCPT enumerasyonu eklenmedi. |
| R05 watermark production `permission denied` | `VERIFIED_LOCAL` (gerçek Linux konteyner, 13.4) | Root'a ait `/data-r05` fixture'ında runtime-kök fallback'i ve O_EXCL filigran yazımı ölçüldü. Kullanıcının gerçek host'unda mount/ACL/SELinux/disk koşulları bilinmeden "üretimde düzeldi" denmez; yeni image build alınmalı. |
| R16 ağır JS renderer | `VERIFIED_LOCAL` (gerçek Chromium + canlı internet, 13.8) | Kapalı fixture + canlı example.com + canlı react.dev (216 KB JS-render) başarıldı; network=none, 512 MiB, 1 CPU, 128 PID, read-only rootfs, cap-drop ALL, user 1000:1000 denetimleri geçti; iptal cleanup temiz. PixRouter siteye özgü başarısız (muhtemelen bot koruması). Üretimde ayrı render host'u önerilir. |
| R43 Aepi/video storage | `BLOCKED` | Production volume/DB/disk ve canlı Aepi sağlayıcı kanıtı yok. |
| R45 root/host-network'süz sandbox | `VERIFIED_LOCAL` (gerçek Linux konteyner, 13.3) | Gerçek bwrap userns altında jail-escape reddi, 7 dil yürütmesi ve broker HTTPS ölçüldü; seccomp profil hatası ve bwrap 0.8 uyumsuzluğu bulundu ve düzeltildi. Firecracker microVM tasarımı uygulanmadı (belgede). |
| R48 production hang | `BLOCKED` | Üretim ortamından canlı döküm/log yok. |
| R29-R32 24 bağımsız çıkış IP'si | `IN_PROGRESS` | Tor: **canlı egress ölçüldü** (gerçek exit 192.42.116.111, 13.5); Psiphon/VPNGate için canlı 24 farklı public IP ölçümü yok; WARP/WireGuard için yetkili peer/anahtar altyapısı ve lisans kararı gerekir. |
| R30 büyük ölçekli dış envanter | `IN_PROGRESS` | Yetkili kaynak/izin ve çoklu süreç atomik dedup ölçek kanıtı yok. |
| MySQL/PostgreSQL migration | `VERIFIED_LOCAL` (gerçek sunucular, 13.6/13.7) | MySQL 8.0.46 ve PostgreSQL 15'te AutoMigrate: her ikisinde 83 tablo, `/api/status` HTTP 200. PostgreSQL'te 3 gerçek tip hatası (`longtext`×8, `longblob`×1, `double`×1) bulundu ve düzeltildi. |
| Sağlayıcı/agent UA matrisi | `VERIFIED_LOCAL` (katalog) / production açık | Katalog ve header uygulaması test edildi; gerçek Sub2API/OpenCode sağlayıcı yanıtları production'da doğrulanmadı. |
| Silinen kullanıcı mail geçmişi | `VERIFIED_LOCAL` (model) | Kod mail log modelini destekliyor; gerçek production mail kaydı yok. |

---

## 12. İkinci tur eklemeleri (24 Aralık, commit sonrası tur)

### 12.1 JSON Mode rehberinin genişletilmesi — `VERIFIED_LOCAL`
**İstenen:** Rehberin "çok daha detaylı, aşırı uzun" olması ve tüm dillerde yerelleştirilmesi.

**Yapılan:** `web/src/features/system-settings/operations/playground-json-guide.tsx` 13 bölümden 19 bölüme çıkarıldı. Yeni bölümler: üst düzey belge anahtarları, referans bütçesi ve ağırlıklar (`reference_*_weight`, `min_*_references`, 50 birim üst sınırı), referans dosya sınırları (256 MiB üst sınırı, `allowed_formats`), Playground varsayılan/gizli modeller, kod çalıştırma limitleri (gerçek sunucu doğrulama aralıklarıyla: RAM 32–65536, depolama 16–102400, CPU 5–6400; global 128–262144 / 128–1048576 / 10–6400), sandbox bant genişliği (9 birim: kbps…GiB/s, 0 = sınırsız), indirmeler depolaması (`max_global_gb`, `retention_hours`), genişletilmiş sorun giderme. Kopyalanabilir örnek artık ağırlıklar, varsayılanlar, koşullu kural, Discord kapısı ve sandbox limit alanlarını içeriyor.

**Doğrulama ve sınır:** Rehberin 86 `t('...')` anahtarının 8 locale dosyasında da bulunduğu ve İngilizce ile aynı olmayan gerçek çeviriler içerdiği Python taramasıyla doğrulandı (`check_guide2.py`: 0 missing / 0 same, en dahil 8 dil). `bun run i18n:sync` temiz rapor verdi; `tsgo -b` PASS; rehber dosyasında oxlint 0 error; ilgili 5 test dosyası / 26 test PASS (media-model-rules, media-model-rules-i18n, sandbox-bandwidth, sandbox-bandwidth-i18n, model-access); `bun run build` PASS (64.711,6 kB). Çeviriler otomatik dilbilgisi denetiminden geçmedi; her anahtar elle yazıldı.

### 12.2 Yönetilen Tor transport çekirdeği — backend `VERIFIED_LOCAL`, canlı egress `BLOCKED`
**İstenen:** Tor/WARP/WireGuard'ın "entegre edilebilir olanının" entegre edilmesi.

**Yapılan:** En düşük ayrıcalık gereksinimi taşıyan transport olan Tor için tam backend çekirdeği eklendi: `service/tor_runtime.go` ayrıcalıksız bir `tor` sürecini (`TOR_BINARY_PATH` veya PATH), 0700 özel veri diziniyle (`os.TempDir()/new-api-tor`) rastgele bir geri döngü SOCKS5 portunda başlatır; stdout'tan `Bootstrapped 100%` satırını bekler (120 s sn üst sınır); gerçek genel çıkışı paylaşılan ipify sonda yolu (`probeProxy`, socks5) ile doğrular; başarılıysa `model.UpsertTorPoolProxy` satırını (`proxy_type=tor`, `socks5://127.0.0.1:<port>`, etkin, `last_test_status=ok`) oluşturur/günceller. Süreç beklenmeden ölürse durum `running=false` olur ve kayıt bayat olarak loglanır. `StopTorRuntime` süreci durdurur ve havuz satırını siler. Admin API: `POST /api/proxy-pool/tor/start`, `POST /api/proxy-pool/tor/stop`, `GET /api/proxy-pool/tor/status` (router + controller, `authz.ProxyPoolWrite/Read`). Tor satırı mevcut atama/yeniden dengeleme makineleriyle anonim kanallara atanabilir; süreç yeniden başlatmak yeni devre (yeni çıkış kimliği) demektir. Root, TUN, privileged, host network, ek container yok.

**Doğrulama ve sınır:** `tor_runtime_test.go` 4 test (sahte süreç seam'i ile): başarıda kayıt + tekrar başlatma no-op; durdurunca satır silinir; binary yokken hata; egress doğrulanamazsa fail-closed ve havuza hiçbir satır yazılmaz. Testler Windows'ta PASS; tam `go test ./service` paketi PASS. **Canlı tor binary'si bu Windows makinesinde yok**; gerçek Linux'ta bootstrap/egress ölçümü production kanıtı olarak açık kaldı (`BLOCKED`). Proxy havuzu sayfasında Tor başlat/durdur UI düğmesi henüz eklenmedi (endpoint'ler API üzerinden kullanılabilir); WARP/WireGuard için `third_party/minivpn` (userspace WireGuard, TUN gerektirmez) zaten go.mod'da vendor'landı, ancak kayıt/peer altyapısı ve lisans kararı nedeniyle entegrasyon yapılmadı — kimse "WARP/WireGuard hazır" denmez.

### 12.3 Gmail doğrulayıcı açıklaması — kaynakta güncel, yorum düzeltildi
**İstenen:** Kullanıcının testine uymayan "kutunun var olduğunu kanıtlayamaz" metninin tüm dillerde düzeltilmesi.

**Bulgular:** UI metni zaten 5ec1434'te güncellmişti ("var olmayan posta kutuları reddedilir, var olanlar geçer"); 8 locale dosyasında da güncel olduğu bu turda Python taramasıyla doğrulandı ve eski "kanıtlayamaz" kalıntısı hiçbir dilde kalmadı. Bu turda ayrıca `common/email_verify.go` içindeki artık yanlış olan yorum ("Gmail accepts every recipient at RCPT TO... does not prove the mailbox exists") kullanıcı testiyle uyumlu gerçeğe (Gmail var olmayan kutuları RCPT TO'da reddeder; kontrol çalışamıyorsa mesaj yine gönderilir) çevrildi. Kullanıcının görünen eski metin, dağıtım derlemesinin kaynak gerisinde kalmasındandır.

### 12.4 Diğer ikinci tur bulguları
- Boş, yanlışlıkla depoya girmiş 0 baytlık `=` dosyası depodan silindi (`git rm`).
- Tam `go test ./...` koşusunda `TestStudioReferenceFetchUsesPublicPinnedSocketAndHonors429Cooldown` ve `TestCampaignOpensASessionWhenTheServerClosesTheOldOne` tam paket paralel yükü altında bir kez flaşladı; her ikisi de paket tek başına ve `-count=3` tekrarla PASS. Bu zamanlama duyarlılığı değişiklikten kaynaklanmadı; dürüstçe not edilir.
- Tor testleri, SEO testleri, VPNGate/Psiphon/public-proxy testleri, controller ve router paketleri bu turda yeniden PASS edildi.

---

## 13. Gerçek Linux (Docker) doğrulaması — 25 Aralık turu

Kullanıcı bu turda test için Docker kurulumuna açık izin verdi. Windows'ta Docker Desktop (WSL2 backend, Linux engine 29.10.2) başlatıldı; uzun ömürlü `newapi-verify` konteyneri (golang:1.26-alpine + bubblewrap 0.13.1 + tor 0.4.9.18 + python3 + docker-cli, uid 10001, no-new-privileges, repo seccomp profili, docker socket) kuruldu. Uygulama Linux binary'si `GOOS=linux CGO_ENABLED=0` ile çapraz derlendi (195 MB, web/dist gömülü). Repo `docker-compose.yml` dosyası hiç değiştirilmedi; test konteynerleri yalnızca bu doğrulama ortamı içindir.

### 13.1 Sandbox seccomp profili: ölü `clone` kuralları — düzeltildi
**Bulgu:** `sandbox-seccomp.json`'daki özel `clone` kuralları `SCMP_CMP_MASKED_EQ` semantiği hatalı yazıldığı için hiçbir zaman eşleşmiyordu: `{"value":2114060288,"valueTwo":268435456}` = `(flags & CLONE_NEWUSER) == 0x7E020000` — her zaman yanlış. bwrap'in tam 7-namespace'li `clone`'u (strace ile kanıtlandı: `CLONE_NEWNS|NEWCGROUP|NEWUTS|NEWIPC|NEWUSER|NEWPID|NEWNET|SIGCHLD`) seccomp tarafından EPERM alıyordu; profil yüklüken sandbox **hiçbir ortamda** açılamazdı. Ayrıca bwrap 0.13 yeni mount API'sini (`mount_setattr`, `move_mount`, `open_tree`, `fsopen`, `fsconfig`, `fsmount`, `fspick`) kullanıyor; bunlar profilde yalnız CAP_SYS_ADMIN'e açıktı.
**Düzeltme:** (1) tüm-7-namespace kuralı doğru semantikle `(flags & 0x7E020000) == 0x7E020000` (value=value=2114060288) ve `CLONE_NEWUSER` içeren her clone için maskeli kural eklendi; (2) yeni mount API syscall'ları koşulsuz izin listesine eklendi — kernel'in kendi yetki kontrolü güvenlik sınırı olarak aynen duruyor (`mount` zaten koşulsuz izinliydi).
**Kanıt:** Düzeltilmiş profille uid 10001 olarak bwrap 7-namespace sandbox'u açıldı: `id` → `uid=0 gid=0` (yalnız namespace içinde), `/proc`,`/dev`,`/tmp` tmpfs'leri bağlandı, exec çalıştı. Seccomp'suz denemede namespace kurulup exec'e ulaştığı (yani engelin bizzat profil olduğu) izole edildi.

### 13.2 bwrap sürüm uyumsuzluğu: uyarlanabilir arg kümesi — düzeltildi
**Bulgu (üretimi etkileyen):** (a) Üretim Dockerfile'ı Debian bookworm kullanıyor; bookworm'un `bubblewrap` paketi **0.8.0** — `--disable-userns`/`--assert-userns-disabled` 0.11'de eklendi; eski probe bu bayraklarla "unrecognized option" alıp sandbox'ı tümüyle kapıyordu. (b) Yeni bwrap (0.13) `--disable-userns` yolunda `/proc/sys/user/max_user_namespaces`'i yazar; Docker `/proc/sys`'yi salt-okur bağladığından EROFS ile ölür.
**Düzeltme:** `detectBwrapBinary` artık iki kümeyi sırayla dener ve **doğrulanan küme önbelleğe alınır**: önce sertleştirilmiş küme (`--disable-userns --assert-userns-disabled`), olmazsa temel namespace kümesi (`--unshare-all --unshare-user --uid 0 --gid 0 --new-session --die-with-parent --cap-drop ALL`). Worker daima probe'un doğruladığı kümeyle başlar. Temel küme izolasyon sınırlarını düşürmez (userns + cap-drop + new-session + die-with-parent korunur; yalnız iç içe userns savunması kalkar). `docs/playground-isolation.md` güncellendi.
**Kanıt:** Konteynerde log: `sandbox: bwrap runs without --disable-userns (old bwrap or read-only /proc/sys); namespace isolation is unchanged` — ve sandbox'lar gerçekten çalıştı.

### 13.3 R45: sandbox gerçek Linux'ta doğrulandı — `VERIFIED_LOCAL`
`TestExecutePlaygroundCodeEmbeddedEnginesAndJail` gerçek bwrap ile PASS: JavaScript workspace yazma + env, **jail escape denemesi (`../../etc/passwd`) reddedildi**, Python/Go(yaegi)/Lua/SQLite/sh/WASM yürütüldü, dosya workspace içinde kaldı. `TestSandboxPublicHTTPFetchUsesCheckedBroker` ve `TestSandboxPythonPublicHTTPSUsesCheckedProxy` gerçek internetle PASS (broker üzerinden SSRF-korumalı HTTPS). Ardından **tam `./service` paketi Linux'ta PASS** (15.6 s) — Windows'ta SKIP olan tüm bwrap testleri burada gerçekten koştu. Root/privileged/host network yok; `--cap-drop ALL` + namespace konfigürasyonu audit'te listelendiği gibi.

### 13.4 R05: yazılamayan `/data` gerçek Linux'ta üretildi ve çözüldü — `VERIFIED_LOCAL`
Konteynerde root:root 0755 `/data-r05` fixture'ı kuruldu, testler uid 10001 ile koştu. Gated `TestRuntimeRootFallsBackWhenCwdUnwritableLinux` PASS: probe `/data-r05`'te gerçekten başarısız (fixture sağlaması), `EnsureWritableRuntimeRoot` fallback'e geçti (log: `runtime: working directory /data-r05 is not writable for uid=10001; using /tmp/new-api-runtime`), süreç fallback kökünde, **filigran preflight'i + birebir `UploadVideoWatermarkLogo` O_EXCL logo yazımı** fallback kökünde başarılı. Tam uygulama ayrıca alpine konteynerde root bootstrap ile açıldı: `runtime: adjusted ownership of 1 entries under /data for 10001:10001` + `dropped privileges to 10001:10001` logları alındı ve uploads yazımı çalıştı. `0777`/host-root/compose değişikliği yok.

### 13.5 Tor canlı egress — `VERIFIED_LOCAL`
Gated `TestStartTorRuntimeLiveEgressLinux` gerçek tor 0.4.9.18 ile PASS (6.78 s): bootstrap 100%, **gerçek çıkış IP'si 192.42.116.111** (gerçek Tor exit; konteynerin kendi IP'si değil) ipify sonda yoluyla ölçüldü, `proxy_type=tor` havuz satırı kaydedildi, stop sonrası satır silindi. WARP/WireGuard hâlâ entegre edilmedi (yetkili peer/anahtar altyapısı + lisans kararı); `third_party/minivpn` vendor'lanmış durumda.

### 13.6 PostgreSQL 15: üç gerçek bug bulundu, düzeltildi, doğrulandı — `VERIFIED_LOCAL`
Uygulama PostgreSQL'e bağlanınca **açılışta çöktü** (FATAL). Bulunan ve düzeltilen MySQL'e özgü tip etiketleri: `model/blog.go` 7 sütun + `model/byog.go` ChunkManifest `type:longtext`; `model/managed_file.go` Content `type:longblob`; `model/byog.go` AllocatedRamGB `type:double`. Çözüm: etiketleri kaldırmak — GORM MySQL sürücüsü boyutsuz string'i zaten `longtext` yapar, PG/SQLite'ta `text` olur; `[]byte` MySQL'de `longblob`, PG'de `bytea` olur. Düzeltme sonrası taze veritabanında AutoMigrate tam koştu: **83 tablo**, `/api/status` HTTP 200, uygulama "ready in 5362 ms". MySQL'e özgü `MODIFY COLUMN` yollarının zaten dialect-gated olduğu doğrulandı.

### 13.7 MySQL 8.0.46 — `VERIFIED_LOCAL`
Taze `new-api` veritabanında AutoMigrate: **83 tablo**, blog sütunları hâlâ `longtext` (sürücü varsayılanı korundu), `/api/status` HTTP 200, "ready in 2972 ms". Önceki koşumdaki 83 tablo + API 200 sonucu da geçerli.

### 13.8 R16: gerçek Chromium + canlı ağır JS sitesi — `VERIFIED_LOCAL`
`new-api-webpage-renderer:1.65.2` imajı derlendi (playwright noble, 3.68 GB). Gated `TestWebpageRenderLinuxWorker` iki senaryo PASS: (1) JS senaryosu — broker kapalı fixture'i servis etti, konteynerdeki Chromium `/app.js` → `/data` zincirini yürüttü, çıktı birebir `rendered by JavaScript`; `docker inspect` sertleştirme denetimi: `none 1000000000 536870912 128 true false 1000:1000` (network=none, 1 CPU, 512 MiB, 128 PID, read-only rootfs, privileged değil, user 1000:1000); (2) iptal senaryosu — ortada kalan konteyner yok. Yeni gated canlı test `TestWebpageRenderLiveEgressLinux`: **example.com** canlı render (başlık+gövde, 2540 bayt) ve **react.dev** (ağır React SPA) canlı render — 216.360 bayt tamamen JS-render içerik, 4.55 s. PixRouter.com bu ortamda 18 sn içinde render'a ulaşamadı (siteye özgü, büyük olasılıkla bot koruması; renderer hatası değil — example.com ve react.dev kanıtıyla ayrıştırıldı). Bu turda eklenen yeni gated canlı test repoya eklendi (`WEBPAGE_RENDERER_TEST_LINUX=1 WEBPAGE_RENDERER_LIVE=1`).

### 13.9 Windows suite durumu, flaşlar ve temizlik
Tam `go test ./...` (Windows): `service`, `service/byog`, `mail` dahil tüm paketler PASS. İki mevcut yük-duyarlı flaş dürüstçe raporlanır: `TestManual300DetailedScenarios` tam paket paralel yükünde 30 sn timeout'a düşer, tek başına PASS (9.07 s) — Dilim 5'ten beri belgeli; Docker VM'in 5 test konteyneriyle birlikte çalıştığı sırada `service` paketinde 9 ağ/soğuma testi aynı anda flaşladı, konteynerler kalkınca hepsi tek paket koşusunda PASS. Linux konteynerde tam `./service` paketi tek koşuda PASS. Test artıkları silindi: tüm doğrulama konteynerleri + ağ (`newapi-verify`, `apppg`, `appmysql`, `mysqltest`, `pgtest`, `verifynet`), renderer imajı ve geçici Linux binary'si kaldırıldı.

---

## 14. Psiphon / VPNGate canlı test turu (25 Aralık, ikinci dilim)

### 14.1 Psiphon canlı tünel — `VERIFIED_LOCAL` (gerçek çıkış IP'leri ölçüldü)
**Yapılan:** Gated `TestPsiphonLiveTunnelLinux` (repoya eklendi; `PSIPHON_LIVE=1`): gerçek pinlenmiş psiphon-tunnel-core binary'si resmî GitHub deposundan indirilip SHA-256 doğrulandı; tünel başlatıldı, Connected bildirimi beklendi, SOCKS5 üzerinden ipify ile gerçek çıkış ölçüldü. **Sonuç: PASS (13.35 s)** — `status="connected"`, **18 canlı tünel**, gözlenen çıkış IP'leri **146.59.81.166** (durum) ve **5.254.60.18** (SOCKS üzerinden ikinci istek — core bağlantıları tüneller arasında dengeliyor); doğrudan çıkış 88.232.174.66 olduğundan ikisi de gerçek tünel çıkışı. Durdurma DB satırını da temizliyor.
**Bulgu (belgelendi):** Resmî Psiphon binary'si UPX paketli; açıcı stub `/lib64/ld-linux-x86-64.so.2` arıyor. Alpine (musl) konteynerde bu dosya olmadığından binary `exit 127` ile ölüyor (strace ile kanıtlandı); üretim imajı Debian bookworm (glibc) olduğundan etkilenmiyor. `psiphon_runtime.go` yorumuna platform notu eklendi. İlk denemede testin 127 alması bu ortam farkındandı; Debian bookworm konteynerinde aynı test geçti.

### 14.2 VPNGate feed: ölü GitHub ayna parser'ı — düzeltildi (`VERIFIED_LOCAL`)
**Bulgu:** vpngate.net bu bağlantıda ISP "güvenli internet" ara katmanı tarafından 307 ile `guvenliinternet.turktelekom.com.tr`'ye yönlendiriliyor (bölgesel engel; uygulamanın suçu değil). Yedek GitHub aynası (fdciabdul/Vpngate-Scraper-API) çalışıyordu ama `ParseVPNGateJSON` "0 valid servers" döndürüyordu: aynanın gerçek şekli `[{servers:[...], countries:[...]}, 1798177543303]` (ikinci eleman bir int zaman damgası, alanlar küçük harf). Parser önce `[]jsonRow` sanıyor, olmayınca `[]jsonRowWrapper` deniyor; ikinci eleman int olduğu için unmarshal hatası alıp vazgeçiyordu. Böylece vpngate.net engelli ağlarda VPNGate tamamen ölüydü.
**Düzeltme:** `ParseVPNGateJSON` üst düzeyi `[]json.RawMessage` olarak okuyup elemanları tek tek yorumluyor (obje → wrapper satırları veya tek satır; obje olmayan elemanlar atlanıyor); küçük harfli alanlar JSON'un büyük/küçük harf duyarsız eşleşmesiyle zaten çözülüyor. Aynaya uyan regresyon testi (`TestVPNGateJSONParserReadsMirrorWrapperShape`, int zaman damgalı gerçek şekil) eklendi. Canlı doğrulama: `fetchVPNGateServersFromAPI` artık aynadan **91 sunucu** döndürüyor (öncesinde 0).

### 14.3 VPNGate canlı tüneller — handshake kanıtlı, veri düzlemi bu ağdan doğrulanamadı (`BLOCKED` uçtan uca)
**Yapılan:** Gated `TestVPNGateLiveFeedAndTunnelLinux` (`VPNGATE_LIVE=1`): 91 sunuculuk canlı feed'den 18 aday seçildi; production launcher'ı (`launchEmbeddedVPNGateSlotCompat`, saf-Go OpenVPN + gVisor netstack) ile denendi. 12 aday erişilemedi (timeout/refused/handshake timeout); **6 aday (JP/KR) OpenVPN handshake'ini kabul etti**, ancak hiçbirinde tünel içi TCP dial (`api.ipify.org:443`) 20 saniyede tamamlanmadı — yani bu bağlantıdan relay'lerin hiçbiri veri taşımadı. VPNGate'de "handshake kabul et, sonra her paketi sessizce yut" davranışı kodun kendi yorumunda da bilinen bir düğüm özelliği olarak geçiyor; ISP DPI'ının OpenVPN veri akışını engellemesi de olası — hangisi olduğu bu makineden ayrıştırılamadı. Savunma olarak `DialContext` içindeki sabit 6 sn tünel-içi TCP dial süresi 20 sn'ye çıkarıldı (çağıranın ctx'i üst sınır olmaya devam ediyor). **Dürüst durum:** feed (gerçek liste) ve handshake (gerçek relay'ler) canlı doğrulandı; relay üzerinden gerçek çıkış IP'si bu ağdan ölçülemedi — uçtan uca VPNGate çıkışı `BLOCKED` kalıyor. Kullanıcının önceki raporundaki "24 bağlı ama birkaç dakikada 3'e düşüyor" gözlemi bu relay-veri-düzlemi kırılganlığıyla tutarlı.

**Teslim notu:** Bu rapor ve yapılan değişiklikler commit/push edildiğinde uzak `main` SHA'sı ile doğrulanacaktır; push production deployment değildir.


---

## 15. Round 2 (25–26 Aralık) – 28 maddelik istek listesi

**Round 2 commit'leri (yerel):** `60d7a2a` (1,2,3,5,11), `df6aeaf` (4,10,12,13,17), `99e3d09` (6,7,8,9,14,15,16,21), `3eab1a4` (18,19,20), `c43e457` (22), `60e0abc` (23,24,25,26), `82a8c9f` (27,28). Bu bölümün eklendiği commit ve `model/wallet_transfer_hold_test.go` düzeltmesi aynı push içindedir.

### 15.1 Madde 1–5, 11 – UI, watermark, blog, Studio kopyalama/arka plan, kota boşluğu – `VERIFIED_LOCAL`
- **1:** Global `SelectContent` varsayılanı `align="start"`, `alignItemWithTrigger={false}` yapıldı; web araması seçicisi dahil tüm seçiciler tetikleyicinin altında açılıyor.
- **2:** Watermark silme artık sahipsiz `logo_*` upload dosyalarını ve referanssız `stamp_*` taslaklarını DB'den ve diskten temizliyor; Go testi eklendi.
- **3:** Blog `interactive-html` için `client` / `server` modu eklendi; server modu `GET/POST/PUT/PATCH/DELETE/HEAD /api/blog/proxy` üzerinden SSRF korumalı proxy, cookie/origin/referer sıyırma, pasif içerik türü varsayılanı, `render=1` için CSP `sandbox allow-scripts allow-forms` + enjekte `<base>` (15 sn / 256 KiB sınır) kullanıyor. Frontend bootstrap script fetch/iframe'ları proxy'ye yönlendiriyor. `api-tester` controller/router/component/çevirilerden tamamen kaldırıldı. 42 blog testi + `BlogProxy` Go testleri PASS.
- **5:** Studio yeniden oluşturma/düzenleme diyaloglarında arka plan `forceRender` ile yarı transparan siyah; alttaki videolar görünmüyor.
- **11:** Kota ayarlama popup'ında `+ ` sonrasına boşluk eklendi (`1 + 0 = 1`).

### 15.2 Madde 4, 10, 12, 13, 17 – Studio URL, gizli prompt, cüzdan/kod/ödeme – `VERIFIED_LOCAL`
- **4:** Studio kopyalama URL'i `currentSrc` üzerinden absolute medya proxy URL'i üretiyor (yükseklik/fps parametreleri dahil); upstream ham URL asla kopyalanmıyor. `video-copy-url.test.tsx` 3 test PASS.
- **10:** Gizli fallback prompt işareti dil-bağımsız `[hidden]` olarak saklanıyor; görüntüleyici `[hidden]` ve eski `[GİZLENDİ]` değerlerini 8 dilde çeviriyor (`Redacted` anahtarı). Go testleri PASS.
- **12:** `users.quota/used_quota/aff_quota/aff_history` bigint'e genişletildi; üst sınır `common.MaxWalletQuota = 1<<53 - 1` (tek istek `MaxQuota` int32 doygunluğu korunuyor). ePay/üst ödeme limit hatası ortadan kalktı; hata kodları (`topup_quota_limit_exceeded`, tutar/limit hataları) 8 dilde çevriliyor. `TestTopUpQuotaLimit` ve ilgili testler PASS.
- **13:** Kullanım kodu (redemption) hata kodları 8 dilde; kod durumu detayları anti-enumeration için birleştirildi; kota sütunu token/istek birimini doğru gösteriyor (`formatRedemptionQuota` tip-duyarlı, unit testler eklendi).
- **17:** Ödeme tutarı 0 iken `$0` yerine yerelleştirilmiş hata; onay diyaloğu `—`/disabled gösteriyor.

### 15.3 Madde 6–9 – Okuyucu fallback, sandbox, relay hataları – `VERIFIED_LOCAL` (canlı ortam sınırları aşağıda)
- **6:** `controller/playground_fetch.go`: düz HTTP önce denenir; JS kabuğu, 403/429/5xx veya ağ hatasında izole renderer yapılandırılmışsa otomatik `RenderWebpage` fallback; geçici ağ hatasında 1 tekrar; tarayıcı benzeri başlıklar. `render:true` çağrıları hâlâ fail-closed. `playground_fetch_test.go` PASS.
- **7:** `service/playground_sandbox.go` / `playground_worker.go`: bwrap probe hatası süreç ömrü boyunca önbelleğe alınmıyor; 30 sn cooldown sonrası yeniden deneniyor, hata mesajına `bwrapProbeDetail()` ekleniyor. Testler PASS. Not: eski imaj/eski seccomp profiliyle çalışan konteynerde güncel imaj + `docker compose up -d` gerekir (compose dosyasına dokunulmadı).
- **8:** `controller/relay.go`: `classifyRelayAttemptFailure` ile fallback zincirindeki her denemenin tam upstream hatası admin-only `FallbackAttempt.Error` alanında saklanıyor; kullanıcı mesajı güvenli kalıyor. `relay_guard_test.go` PASS.
- **9:** `proxy capacity is busy` (`ProxyUnavailable`) artık retry döngüsünü kırmıyor, kanal dışlanıp yedek kanal/modele geçiliyor; her denemede context flag sıfırlanıyor; moderasyon reddi `context canceled` yerine `moderationBlockedError` döndürüyor. Testler PASS.

### 15.4 Madde 14–16, 21 – Şüpheli kümeler, auto-model, Studio/Aepi – `VERIFIED_LOCAL`
- **14:** `model/suspicious_event.go`: görünür (banlı/silinmemiş) hesabı olmayan kümeler listeden gizleniyor; `suspicious_cluster_visibility_test.go` PASS.
- **15:** Kullanım günlüğü detay popup'ında auto-model yönlendirmesi (yönlendirilen model, boyut, neden, aday sayısı) tüm görüntüleyicilere gösteriliyor; 8 dil çevirisi.
- **16:** Auto-model yönlendirme modeli seçicisi aranabilir Combobox oldu; prompt yer tutucuları kısa açıklamalarla listeleniyor (8 dil).
- **21:** Aepi resmî katalogu senkronlandı (17 video + 19 görsel + araçlar; `edit`/`image_edit`/`dub` yok): görsel düzenleme `operation:"image"` + `referenceImages`, video düzenleme referans video kabul eden modellerde (`seedance-2.0/2.0-fast/2.5/2.5-flash`) `operation:"create"` + `videoReferences`; desteklemeyen modelde net 400 mesajı. `controller/channel-test.go` test akışı güncellendi. Studio referans boyut hatası artık gerçek MiB değerini içeriyor (`Studio reference exceeds the selected model's size limit (X MiB)`) ve 8 dilde çevriliyor; eksik/boş dosya ayrı mesajlar. `adaptor_test.go`, `studio_reference_test.go`, `storage-errors-i18n.test.tsx` (16 test) PASS.

### 15.5 Madde 18–20 – Talep taslağı ekleri, mail log detayı, model detayı – `VERIFIED_LOCAL`
- **18:** Canlı destek taslağındaki bekleyen ekler (ad, tür, boyut, görsel/video için 320 px JPEG küçük önizleme) geçici presence kanalıyla admin'e aktarılıyor ve taslak kutusunda mesaj gönderilmeden önce gösteriliyor. `service/ticket_presence_test.go` ve tickets frontend testleri PASS. Sınır: önizleme yalnızca ziyaretçi çevrimiçiyken ve en fazla 6 ek / ~240 KiB toplam önizleme.
- **19:** Mail log (tip 8) detayında mail türü, alıcı, teslim durumu (`Sent`/`Failed`) ve hata sınıfı gösteriliyor; 8 dil. `usage-logs` testleri PASS.
- **20:** Kanal bazlı gerçek performans metrikleri eklendi (`perf_metric_channels` tablosu + bellek + Redis): her sağlayıcı satırı kendi kanalının 24 saatlik uptime ve TPS'ini gösteriyor; ölçümü olmayan sağlayıcı model ortalamasını kopyalamıyor, `-` gösteriyor. TPS `whitespace-nowrap` ile tek satır. API sekmesi kod örnekleri highlight.js (`HighlightedCode`) ile renklendiriliyor + kopyalama düğmesi. `TestApplyPricingUptimeUsesEachChannelsOwnMeasurement` ve `model-provider-table.test.tsx` (3 test) PASS.

### 15.6 Madde 22 – MiniVPN/WARP, VPNGate, proxy havuzu, 429 rotasyonu, olay kaydı – `IN_PROGRESS` / kısmi `VERIFIED_LOCAL`
- **MiniVPN:** `third_party/minivpn` zaten `service/vpngate_embedded.go` üzerinden VPNGate'in gömülü OpenVPN motoru olarak entegre (TUN/root/host port yok, gVisor netstack). Bu turda ek entegrasyon gerekmedi; kararlılık iyileştirildi.
- **WARP:** `github.com/SlasshyOverhere/warp-sdk` (MIT, userspace WireGuard + gVisor, hesap/team login gerektirmeyen ücretsiz cihaz kaydı, loopback SOCKS5) `service/warp.go` ile birleşik anonim tünel havuzuna eklendi (Psiphon → WARP → VPNGate önceliği; kanal detay popup'ında WARP durumu/çıkış IP'si; 429/transport hatasında yerinde `Rotate`). **Canlı WARP kaydı/tüneli bu makinede test edilmedi** (dış Cloudflare API kaydı gerektiriyor; kod derleniyor, birim testleri yok).
- **VPNGate kararlılığı:** Tek relay hatasında anında slot değiştirme yerine 2 dakikada 2 hata eşiği; slot başına deneme limiti 24 → 4; böylece sürekli IP değiştirme/hata seli azaltıldı. Canlı uçtan uca VPNGate egress bu ağdan hâlâ `BLOCKED` (önceki turda belgelendi: handshake kabul eden relay'ler veri taşımıyor).
- **Proxy havuzu / popup / doldurma:** Sağlık kontrolü tek seri slot yerine 8 eşzamanlı işçi (due sayfa başına) çalışıyor; anonim kanala bağlı proxyler için hafif `models` ucu üzerinden gerçek hedef 429 testi yapılıyor; 429 alan proxy soğumaya alınıyor. Anonim kanal otomatik ataması 1 yerine 128'e kadar sağlıklı proxy bağlıyor; seçim her istekte sıradaki sağlıklı/soğumayan proxy'yi seçiyor. Bu, "son kontrol 3 saat önce" ve "sadece 6 proxy" sorunlarının kök nedenini (seri yavaş tarama + tek proxy bağlama) gideriyor. Testler: `TestProxyHealthScheduledInventoryOnlyChecksDueRowsAndRunsManualInParallel`, `TestAutoAssignProxyPoolBindsAllReadyProxiesForAnonymousChannel`, `TestAcquireRelayProxyAnonymousRotatesAssignmentsPastCooldownAndExclusions` PASS.
- **429 rotasyonu:** `relay/channel/api_request.go`: anonim kanalda 429 veya transport hatasında 4 çıkışa kadar rotasyon; upstream 429'da anonim istekler için provider-wide cooldown sadece tüm çıkışlar tükendiğinde yazılıyor (`DoRelayRequestAnonymous`); kanal olay kaydına `rotate_429` / `rotate_failure` yazılıyor. `TestAnonymousPool429RotatesToNextAssignedProxy` PASS (ilk proxy 429 → ikinci proxy 200). Not: canlı gerçek proxy ile uçtan uca test yapılmadı.
- **Olay kaydı temizleme:** `DELETE /api/proxy-pool/channels/:id/events` (kanal) ve `DELETE /api/proxy-pool/events` (tüm tablo) + popup'ta "Clear event log" / "Clear all events" düğmeleri; `TestClearProxyPoolEventsHandlerClearsChannelAndWholeTable` PASS.

### 15.7 Madde 23–26 – Faturalandırma temizliği, talep/mail yer tutucuları, resim, kalıcı mail görevi – `VERIFIED_LOCAL`
- **23:** Faturalandırma Geçmişi popup'ına "Clean up old payments" düğmesi; 3 günden eski `pending`/`failed`/`expired` kayıtları siliyor (kullanıcı kendi kayıtları, admin tüm kullanıcılar; `success` asla silinmiyor). `DELETE /api/user/topup/self/stale` ve `/api/user/topup/stale`. `TestCleanupStaleTopUpsRemovesOnlyOldUnsuccessfulRows` PASS.
- **24:** Talep şablonlarında `{username}`, `{user_id}`, `{email}`, `{ticket_id}` yer tutucuları; şablon düzenleyicide küçük açıklama; şablon yanıta eklenirken talep sahibinden dolduruluyor. `template-placeholders.test.ts` PASS.
- **25:** Mail popup'ında `{username}`, `{user_id}`, `{email}`, `{display_name}` yer tutucuları (alıcı başına; HTML gövdede HTML-escape) + açıklama; "Insert image" ile `POST /api/user/mail/image` üzerinden `uploads/mail/` altına kaydedilip mutlak URL ile `<img>` ekleniyor (5 MB, jpg/png/webp/gif, MIME sniff, public uploads allowlist + nosniff/CSP). `TestBuildMessageRendersPerRecipientPlaceholdersAndEscapesHtml` PASS.
- **26:** Toplu mail görevi sunucu tarafında DB'de kalıcı (`mail_campaigns`); popup açıldığında aktif (`running/stopping/queued`) kampanya API'den alınıp ilerleme görünümü gösteriliyor (farklı admin/tarayıcı/yenileme sonrası). İlerleme: işlenen/toplam, sıradaki mesaj numarası, mesajlar arası bekleme (`throttle_ms`, varsayılan 100 ms), sent/failed/skipped. "Stop sending" düğmesi `POST /api/user/mail/campaigns/:id/stop` çağırıyor; `stopping`→`stopped` kalıcı durum, gönderim döngüsü sonraki mesajdan önce duruyor; servis yeniden başlarsa `MarkInterruptedMailCampaigns` stopping→stopped yapıyor. Spam önlemleri: tek paylaşımlı SMTP oturumu, mesaj başına 100 ms bekleme, RFC 8058 unsubscribe başlıkları (promotional), deliverability/DKIM/MX raporu. `mail-dialog-campaign.test.tsx` PASS.

### 15.8 Madde 27–28 – Artificial Analysis ve Anonymous API – `VERIFIED_LOCAL` (canlı API çağrısı yok)
- **27:** `setting/operation_setting/artificial_analysis_setting.go`: `api_key`, `sync_interval_minutes` (varsayılan 30), `daily_limit` (varsayılan 90, kodda 90'a sert sınır). `service/artificial_analysis.go`: arka plan zamanlayıcı, UTC günlük istek sayacı DB'de kalıcı (çökme sonrası sayaç korunur), `ARTIFICIAL_ANALYSIS_API_URL` override, 24 MB yanıt sınırı, generic JSON parser (`data/models/results/items`). Önbellek tabloları `artificial_analysis_models` + `artificial_analysis_sync_state` (SQLite/MySQL/PostgreSQL AutoMigrate). Eşleştirme: model düzenleyicide `artificial_analysis_id` alanı (ID veya tam URL); boşsa normalize edilmiş ID/ad/vendor önekli varyasyonlarla güvenli eşleşme, belirsiz anahtarlar atlanıyor. Public `GET /api/artificial-analysis/model?name=&id=` eşleşme yoksa `null` döner; model detay sayfası bu durumda bölümü gizler. Eşleşince bölüm sayısal metrikleri yatay bar grafikleri + tablolar olarak, tüm metrikleri tablo olarak gösterir; Artificial Analysis linki ve güncelleme zamanı vardır. Admin `GET /api/option/artificial-analysis/status`, `POST /api/option/artificial-analysis/sync`; sistem ayarlarında yeni "Artificial Analysis" bölümü (API anahtarı, aralık, günlük limit, durum, Sync now). Testler: `TestParseArtificialAnalysisModelsAndMatchExplicitAndNormalized`, `TestSyncArtificialAnalysisRespectsDailyRequestCap` (2 istek limit testi; 3. istek `ErrArtificialAnalysisDailyLimit`), `artificial-analysis.test.ts` PASS. **Sınır:** gerçek Artificial Analysis API anahtarı yok; canlı API çağrısı ve gerçek yanıt şemasıyla uçtan uca doğrulama yapılmadı (testler httptest ile).
- **28:** `setting/operation_setting/anonymous_api_setting.go`: `enabled`, `minute_limit`, `hour_limit`, `day_limit`, `models` (JSON dizi). `middleware/anonymous_api.go`: `TokenAuthOrAnonymousAPI` — anahtar taşıyan istekler normal `TokenAuth`; anahtarsız istekler yalnızca ayar açıkken, model seçili listeyi içeriyorsa ve IP başına dakika/saat/gün (UTC sabit pencere) limitleri içindeyse kabul edilir; gövde 4 MB sınırı, JSON `model` alanı zorunlu; rate limit 429 + `Retry-After`. Kabul edilen istek `internal_free_relay` bayrağıyla ücretsiz iç fonlama yolundan geçer (canlı destek iç relay'iyle aynı mekanizma), `X-Anonymous-Request: true` başlığı eklenir; `ModelRequestRateLimit` anonim isteklerde atlanır (kendi limitleri çalışır). `router/relay-router.go` `/v1` grubu bu middleware'e geçirildi. `model.Pricing` alanına `anonymous` eklendi; model kartında ve detay başlığında "Anonymous" rozeti (8 dil). Sistem ayarlarında "Anonymous API" bölümü: açma anahtarı, üç limit, aranabilir Combobox ile model seçimi + kaldırılabilir çipler. Testler: `TestAnonymousAPIAllowsOnlySelectedModelsWithoutKey`, `TestAnonymousAPIRateLimitsMinuteHourDay`, `TestAnonymousAPIDisabledFallsBackToAuthentication`, `model-card-agent-only.test.tsx` (anonim rozet testleri dahil) PASS. **Sınır:** canlı bir kanal/model ile anahtarsız uçtan uca `/v1/chat/completions` çağrısı test edilmedi; grup varsayılanı `default` olarak sabittir, seçilen modelin `default` grubunda bir kanalı olmalıdır (aksi halde dağıtım "no available channel" verir).

### 15.9 Doğrulama özeti ve dürüst sınırlar
- Go: `go build ./...` PASS; `middleware`, `service/mail`, `relay/channel`, `model` (ilgili testler), `controller`, `service` (ilgili testler) PASS; `model/wallet_transfer_hold_test.go` yeni `MaxWalletQuota` sınırına göre güncellendi ve PASS.
- Frontend: `bun run typecheck` 0 hata; 79 test dosyası / 334 test PASS (pricing, system-settings, usage-logs, studio, wallet, users, tickets, proxy-pool); `bun run i18n:sync` tüm yeni anahtarlarla çalıştırıldı; dokunulan dosyalarda oxlint hata seviyesi 0.
- Canlı doğrulanamayanlar: WARP gerçek Cloudflare kaydı/tüneli; Artificial Analysis gerçek API çağrısı; VPNGate uçtan uca egress (ağ engeli); 24 farklı public IP kanıtı; gerçek proxy ile 429 rotasyonu; Anonymous API canlı relay çağrısı; UI görsel/piksel tur; production imajında `docker compose up` ile yeni imaj/seccomp doğrulaması.
- Test artıkları: bu turda repo içine geçici dosya bırakılmadı; `work/` altındaki bu tura ait yardımcı script'ler silindi.


## 16. Round 3 (27 Aralık) - 20 maddelik istek listesi

Bu bölüm 27 Aralık 2026 tarihli 20 maddelik istek listesinin uygulama ve doğrulama kaydıdır. Tüm maddeler aynı push içindedir.

### 16.1 Blog, Studio ve web okuyucu
- **1 (blog sunucu modu iframe):** `web/src/features/blog/components/blog-interactive-example.tsx` sunucu modundaki önyükleme betiği artık yalnızca `fetch()` çağrılarını değil, block içindeki her HTTPS `<iframe src>` adresini de `/api/blog/proxy?url=...&render=1` üzerinden yönlendiriyor (DOMContentLoaded + MutationObserver). `controller/blog_proxy.go` HTML yanıtlarını CSP `sandbox allow-scripts allow-forms` ile, `<base href>` ekleyerek ve `worker-src blob: https:` vererek döndürüyor; Google Maps gibi çerçeve engeli koyan sayfalar sitenin sunucusu üzerinden yükleniyor. Türkçe etkileşimli blog dokümantasyonu baştan yazıldı (8 dil senkron). Not: canlı Google Maps iframe yüklemesi bu ortamda tarayıcıyla piksel olarak doğrulanmadı; birim testleri srcdoc içeriğini doğruluyor.
- **2 (blog silme onayı):** `blog-manager.tsx` gönderi ve yorum silme işlemleri `window.confirm` yerine sitenin `ConfirmDialog` bileşenini kullanıyor.
- **3 (Studio geçerli zaman bağlantısı):** `video-js-player.tsx` "geçerli zamandaki video URL'sini kopyala" artık `height`/`fps` canlı transcode parametrelerini çıkarıp `#t=<saniye>` ekliyor; canlı ffmpeg akışı baştan başlayan, aranabilir olmayan bir akış olduğundan tarayıcı `#t=` parçasını yok sayıyordu. Test: `video-copy-url.test.tsx`.
- **4 (web okuyucu 504 + kütüphane):** Playground'dan ayrı `fetch_webpage` aracı kaldırıldı; kod çalıştırma ortamına yerleşik `webread` kütüphanesi eklendi: JavaScript `webread(url)` (goja global, senkron), Python `from webread import read`, PHP `webread($url)`, Ruby `webread(url)`, Shell `webread URL`. Worker içindeki `/__webread` ucu broker üzerinden `service.ReadWebpageMarkdown` çağırıyor: SSRF korumalı metin indirme, HTML→Markdown (başlık, paragraf, liste, tablo satırları) ve gömülü JSON-LD/state içeriğinden metin çıkarma; sayfa JS kabuğu ise ve sunucuda izole tarayıcı renderer'ı yapılandırılmışsa `RenderWebpage` kullanılıyor. Sandbox dışı eski `fetch_webpage` tool tanımı modelden kaldırıldı; `/api/playground/fetch-webpage` ucu blog araştırması için geriye dönük duruyor. Testler: `service/webpage_reader_test.go` (yapı, liste, JS kabuğu, kütüphane dosyaları) PASS.
- **13 (Studio %0 "task is not found"):** `pollStudioGeneration` bulunamayan poll yanıtlarını hata saymıyor (5 kez tolerans, sonra `The studio item could not be found`); `use-studio-generation.ts` bu durumda yerel `taskId`/lookup yoluna düşüyor. Mevcut generation-recovery testleri PASS.
- **14 (Studio video düzenleme):** Aepi adaptörü `edit` isteğini resmi `video_retake` aracına eşliyor (`start=0`, `seconds=2..20`, `mode=video`; resmi dokümantasyona göre 2-20 sn); referans video destekleyen Seedance modellerinde eski `create` + `videoReferences` yolu korunuyor. Testler: `aepi/adaptor_test.go` PASS.

### 16.2 Yapay zekâ, relay ve faturalama
- **5 (Artificial Analysis 410):** Eski `/api/v2/data/llms/models` 4 Kasım 2026'da kaldırıldığı için `/api/v2/language/models` (Pro) ve 403'te `/api/v2/language/models/free` (Free) kullanılıyor; sayfalama (`pagination.has_more`) eklendi. Testler httptest ile PASS; gerçek API anahtarı olmadığından canlı çağrı doğrulanmadı.
- **7 (500/502/499 context canceled, 402 fallback ve log popup):** `isTerminalRelayRequestError` artık yalnızca gateway'in kendi `ErrorTypeNewAPIError` hatalarında duruyor; upstream'in 402 `insufficient_user_quota` yanıtı terminal sayılmıyor ve diğer kanallara geçiliyor. SSE ping/goja yazımları `sse_ping_only` bayrağı ile ayrıldı; sadece ping yazılmışsa gerçek yanıt gelmeden fallback durmuyor. Kullanım logu popup'ında tip 5 (hata) kayıtları için ayrı Hata bölümü (durum kodu, hata kodu, türü, mesajı) gösteriliyor. Test: `relay_guard_test.go` (upstream 402 fallback).
- **8 (ödeme onayı para birimi):** Cüzdan sayfası `effectiveUsdExchangeRate` değerini artık `getCurrencyDisplay().meta.exchangeRate` üzerinden hesaplıyor; sistem para birimi değişince "Yükleme Tutarı" tutarı da dönüşüyor.
- **9 (Gmail alıcı doğrulama):** Sistem ayarı açıkken misafir canlı destek bağlantısı (`ConnectHumanGuest`, WebSocket yolları) `ensureGuestTicketContactVerified` ile `common.VerifyGmailRecipient` çağırıyor; telefon ve Gmail dışı adresler değişmiyor. Kontrol mesaj göndermiyor (RCPT TO).
- **10 (kanal testi 429 + fallback zinciri):** Kanal testi `channel_test_request` bağlam bayrağı ile yapılıyor; `DoRelayRequestTest` provider cooldown'unu ne okuyor ne yazıyor, böylece upstream'in gerçek 429 gövdesi dönüyor. Normal istekte cooldown nedeniyle atlanan sağlayıcılar için son upstream hata önizlemesi (`WebRateLimitError.Reason`) cooldown yanıtına ekleniyor ve fallback zincirinde gerçek hata görünüyor.
- **11 (uptime düşüşü + TTFT):** Fallback ile başarılı olan istekte gecikme/TTFT `AttemptStartTime` üzerinden ölçülüyor (önceki başarısız sağlayıcının timeout'u sayılmıyor). Model kartı TTFT'si tüm kanallar içindeki en düşük TTFT'yi gösteriyor. Model uptime düşüşünün kök nedeni ping-yazımı/terminal-402 fallback kesintileriydi; başka kanal yanıt verdiğinde başarısız deneme model adına başarısız örnek yazmıyor (`relay.go` son hata dalı yalnızca tüm zincir tükendiğinde çalışır).
- **19 (istek yükü günlüklemesini kapatma):** `dto.UserSetting.DisableRequestLogging` eklendi; profilde "İstek yükü günlüklemesini kapat" anahtarı (8 dil). Açıksa relay payload yakalayıcı ve konuşma gözlemcisi çalışmıyor; kullanım toplamları/faturalama kalıyor; log kaydına `payload_not_recorded` yazılıyor ve popup payload bölümünü gizliyor.
- **20 (PHP dosya çalıştırma):** Dosya yöneticisine yüklenen PHP dosyalarının doğrudan çalıştırılması ve diğer dosyalara erişmesi **reddedildi**: bu, uzaktan kod çalıştırma ve hesaplar arası dosya erişimi riski taşır. Alternatif olarak mevcut izole Playground sandbox'ı (bwrap/Landlock + seccomp + ağ broker'ı, PHP `disable_functions` + `open_basedir`) kullanılabilir.

### 16.3 Sandbox, proxy havuzu, kanal türleri, günlük ve Discord
- **6 (sandbox OS isolation):** bwrap kullanıcı ad alanı kurulamadığında (Docker varsayılan seccomp, Ubuntu AppArmor kısıtlı userns vb.) devreye giren ikinci bir OS izolasyonu eklendi: Landlock ABI >= 4 (dosya sistemi okuma/yazma beyaz listesi + yalnızca yerel broker TCP portuna bağlantı) + seccomp filtresi (mount/ptrace/unshare/setns/keyctl/bpf/io_uring/clone3 ve namespace flag'li clone reddi) + rlimit + no_new_privs. Worker broker/çalışma dizini yapılandırılabilir hale getirildi. `GOOS=linux GOARCH=amd64 go build ./...` PASS. **Sınır:** bu makinede Docker motoru kapalı olduğundan Landlock fallback'i konteynerde canlı çalıştırılarak doğrulanamadı; bwrap yolu önceki testlerle korunuyor, hata mesajı artık bwrap ve Landlock ABI tanısını içeriyor.
- **12 (proxy havuzu UI / VPNGate / WARP / 429):** Psiphon, VPNGate ve WARP tabloları aynı sütunlarla birleştirildi (`# / Exit IP / Region / Latency / Status`), tür ikonları kaldırıldı; VPNGate'te alan adı yerine çıkış IP'si gösteriliyor, hata nedeni tooltip'te. VPNGate sağlık izleyicisi tek hatayı anında cezalandırmıyor, ardışık 2 hata eşiği ve hata nedenini kaydediyor; slot başına deneme 2 dakikada 2 hata. WARP için birden fazla ingress portu deneniyor (2408/500/1701/4500 vb.). Proxy listesi sunucu tarafında sayfalama + filtre ile hızlı yükleniyor; sağlık taraması eşzamanlılığı artırıldı. 429 rotasyonu anonim kanallarda zaten 4 çıkış denemesi yapıyor; kanal testi artık cooldown'a takılmıyor. Canlı WARP kaydı, canlı VPNGate egress ve gerçek proxy 429 rotasyonu bu ortamda doğrulanamadı.
- **15 (kanal türleri + ikonlar):** 14 istenen tür (OrcaRouter, Numes, SalgRouter, Freepi, SandBase, WowRouter, TokenRouter, Requesty AI, NVIDIA NIM, Routeway, Plugsky, Meganova.ai, Pawan.Krd, Rout.my, ExosAI) ve araştırılan 19 ek OpenAI-uyumlu sağlayıcı (LLM API, TrustedRouter, NanoGPT, Together AI, Fireworks AI, Cerebras, SambaNova, Hyperbolic, Nebius, Chutes, Venice AI, Featherless, AIML API, Portkey, Helicone AI Gateway, Vercel AI Gateway, Opper, LLM7.io, GLHF.chat) kanal türü olarak eklendi (ID 70-103). Base URL'ler resmi doküman/arama sonuçlarıyla doğrulandı; gerçek favicon'lar `web/public/channel-icons/` altına indirildi (SalgRouter SVG; GLHF.chat 526 verdiği için harf ikonu). Backend `ChannelBaseURLs`/`ChannelTypeNames`/`ChannelType2APIType(APITypeOpenAI)`/`streamSupportedChannels`, frontend `CHANNEL_TYPES`/config/ikon eşlemesi ve `channel-icons.tsx` güncellendi. Sınır: 34 türün tamamı için canlı API anahtarıyla uçtan uca istek testi yapılmadı.
- **16 (kullanım günlüğü domain/IP):** Upstream isteğinin `httptrace.GotConn` bilgisinden uzak IP ve `providerURL.Hostname()` domain bilgisi context'e yazılıyor; tüketim ve hata loglarının `other` alanına `upstream_domain`/`upstream_ip` olarak ekleniyor; detay popup'ında "İstek gönderilen alan adı" ve "Üst akış IP adresi" satırları gösteriliyor. `appendRequestPath` içindeki erken `return` hatası giderildi.
- **17 (Discord /link embed + kodsuz OAuth):** `/link` yanıtı renkli Components V2 paneli (embed görünümü) + "Site profilini aç" bağlantı düğmesi döndürüyor. Kod profilde girilince OAuth penceresi açılmıyor; `POST /api/oauth/discord/bind-code` kodu tüketip Discord kimliğini doğrudan giriş yapılmış site hesabına bağlıyor (`model.BindDiscordByLinkCode`); bağlantıya tıklayınca kod hafızada doldurulup otomatik bağlanıyor. Sitesiz OAuth bağlama düğmesi (kodsuz) korunuyor. Testler: Discord link frontend + backend PASS.
- **18 (Discord bot):** Kullanıcıdan `discord-bot:<ID>` API anahtarı veya admin ENV anahtarı istenmiyor: bağlı hesap için ilk kullanımda gizli, sınırsız relay token'ı otomatik oluşturuluyor ve harcama kullanıcının kendi bakiyesine/aboneliğine yazılıyor; token kullanıcı listesinde görünmüyor. Sistem ayarındaki anahtar artık "Yalnızca bağlı hesaplar yapay zekâ özelliklerini kullanabilsin" anlamında ve bağlı olmayan hesapların AI sohbet/görsel/video kullanmasını engelliyor. Sabitleme sistem mesajları (`MessageTypeChannelPinnedMessage`) otomatik siliniyor. Video komutları: oluşturulurken herkese açık panel mesajı atılıyor, tamamlanınca aynı panel bilgi + bağlantı ile düzenleniyor; 8 MiB altındaki video ayrıca dosya olarak gönderiliyor, büyükse yalnızca link veriliyor. Panel altında yalnızca oluşturan kişinin kullanabildiği Sil (mesajı ve dosya mesajını siler) ve DM'e Gönder (dosyayı veya linki DM'e yollar) düğmeleri var. Oluşturulan video hesabın Studio geçmişine `discord-<taskId>` kaydı ile ekleniyor; mevcut Studio uzlaştırma turu durumu hazır/hatalı olarak güncelliyor. Testler: `service/discordbot` PASS (otomatik token, video panel/dosya/Studio kaydı, sabitleme silme, bağlantı akışı).

### 16.4 Doğrulama özeti ve dürüst sınırlar
- Go: `go build ./...` PASS; `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...` PASS; `relaykit` `GOWORK=off go build ./...` PASS; `service/discordbot`, `relay/channel/task/aepi`, `pkg/perf_metrics`, `pkg/uptime`, `model` (Discord token), `service` (Artificial Analysis, web okuyucu, VPNGate, sandbox vb.) ilgili testler PASS; `controller` ilgili testler PASS.
- Frontend: `bun run typecheck` 0 hata; dokunulan 22 test dosyası (blog, blog-admin, usage-logs, wallet, profile Discord link, Studio kopyalama, Playground tool tanımları, proxy-pool, pricing, system-settings Discord bot) PASS; `bun run i18n:sync` tamamlandı; 8 dile yeni anahtarlar eklendi.
- Canlı doğrulanamayanlar: Landlock sandbox'ın gerçek konteynerde çalışması (Docker motoru kapalı); gerçek Artificial Analysis anahtarıyla API çağrısı; gerçek WARP kaydı/tüneli; VPNGate uçtan uca egress; gerçek proxy 429 rotasyonu; 34 yeni kanal türünün canlı API anahtarlarıyla çağrılması; Google Maps iframe'inin tarayıcıda görsel doğrulaması; Discord botunun canlı Discord sunucusunda uçtan uca video/DM/silme testi.


## 17. Round 4 (27-28 Aralık) - 10 maddelik istek listesi

Bu bölüm 27 Aralık 2026 tarihli 10 maddelik isteğin uygulama ve doğrulama kaydıdır. Tüm değişiklikler tek push içindedir.

### 17.1 Blog, Playground, Artificial Analysis ve sandbox
- **1 (blog server/client iframe ve `TypeError: Failed to fetch`):** `controller/blog_proxy.go` `render=1` yanıtlarında kalıtılan `X-Frame-Options: SAMEORIGIN` başlığını kaldırıyor, `frame-ancestors *` CSP'si ve tarayıcı User-Agent'ı ekliyor; 25/30 sn zaman aşımı, 1/2 MiB yanıt sınırı ve 60 sn önbellek uyguluyor. `router/main.go` erken 429/iptal yanıtlarında CORS başlıklarını koruyor; `middleware.BlogProxyRateLimit` iframe alt kaynakları için ayrı 600/180s bütçe veriyor. `blog-interactive-example.tsx` `<iframe src>` adreslerini sunucu modunda `/api/blog/proxy?...&render=1` üzerinden yönlendiriyor.
- **2 (Playground `fetch_webpage`):** Araç tanımı/UI anahtarı/prompt geri getirildi, yerleşik `webread` kütüphanesiyle paylaşılan açıklama kullanılıyor ve `fetchWebpageTimeout` 25 sn'ye çıkarıldı.
- **3 (Artificial Analysis link eşitleme ve grafikler):** `model/artificial_analysis.go` `ExternalId`, payload `slug`, payload `id` ve `Name` takma adlarıyla eşleştiriyor; `controller/artificial_analysis.go` slug bağlantısını ve `slug` alanını döndürüyor; `web/src/features/pricing/lib/artificial-analysis.ts` derin iç içe metrik dizilerini (derinlik 5 / 240 öğe) düzleştiriyor; model kartı KPI vurguları, genel benchmark grafiği ve genişletilebilir tablolar gösteriyor.
- **4 (sandbox her zaman `OS isolation is required`):** `service/playground_landlock_linux.go` dosya/dizin Landlock haklarını `Fstat` ile ayırıyor, seccomp BPF kuralını yalnızca `SYS_CLONE` ile sınırlıyor, çocuk süreç `RunPlaygroundLandlockProbe` ve önbellekli `probeLandlockSandbox` ekliyor; `main.go` probe kancası ve `controller/playground_workspace.go` sunucu tarafı izolasyon hata günlüğü eklendi.

### 17.2 Günlük, fallback, bakiye, onay ve proxy havuzu
- **5 (kullanım günlüğü isteği atan IP/domain):** `service.AttachRequestOrigin` `request_domain` ve `request_ip` alanlarını istemci `Host`/`RemoteAddr` üzerinden yazıyor; upstream IP/domain yalnızca `admin_info` altında kalıyor. Popup `Request domain` ve `Request IP` satırlarını gösteriyor; yeni anahtar 8 dile eklendi.
- **6 (`context canceled` fallback'i kesiyor):** `controller/relay.go` her kanal/model denemesi için `context.WithoutCancel(requestCtx)` tabanlı ayrı attempt context'i oluşturuyor ve yalnızca gerçek istemci kopması tüm zinciri durduruyor; moderasyon/proxy/transport iptali sonraki denemeyi zehirlemiyor.
- **7 (negatif token bakiyesi `-689.355`):** `model.DecreaseUserTokens` bakiyesi `CASE WHEN ... ELSE 0 END` ile sıfırda sınırlandı; `model.RepairNegativeTokenBalances` mevcut negatif satırları başlangıçta onarıp kullanıcı önbelleğini geçersiz kılıyor; `service/funding_source.go` `TokensFunding.Settle` yalnızca kalan bakiye kadar düşüyor ve biten bakiyede `PreConsume` `ErrInsufficientTokens` ile istekleri durduruyor.
- **8 (performans sağlığı sıfırlama):** `monitoring-settings-section.tsx` yerel `confirm`/`alert` yerine sitenin `ConfirmDialog` bileşenini ve `resettingMetrics` durumunu kullanıyor.
- **9 (proxy havuzu popup tutarlılığı):** `controller/proxy_pool.go` kanal özetine WARP ve proxy liste sayısı ekliyor; popup atanmış etiketi `Psiphon N · VPNGate A/T · WARP A/1 · Proxy Lists N` biçiminde tutarlı gösteriyor; proxy listeleri popup açılır açılmaz yükleniyor; Psiphon çıkış probe'u gecikme ölçüyor ve tabloda `ms` olarak gösteriliyor; `proxyPoolSettings` planlanan kontrol aralığını en fazla 60 dakikaya sınırlıyor (4 saatlik eski ayar), `AcquireRelayProxyExcluding` kısa kapasite beklemeli 503 azaltıyor; WARP egress probe'u ipify yanında Cloudflare trace ile yedekleniyor.
- **10 (Discord bot 429 fallback):** `relay/channel/media_request.go` `DiscordRelayMayFallBack` yalnızca 429/503 kapasite reddinde aynı kimlikle başka kanala geçişe izin veriyor; belirsiz transport iptallerinde ücretli gönderim tekrarlanmıyor. `service/discordbot/client.go` yerel 429 beklemesini en fazla 600 sn ile sınırlıyor.

### 17.3 Doğrulama ve sınırlar
- **Go:** `go build ./...`, `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...` ve `relaykit` (`GOWORK=off go build ./...`) PASS. Hedef Go testleri (`controller`, `model`, `service`, `relay/channel`, `service/discordbot`, `router`) PASS.
- **Frontend:** `bun run typecheck` 0 hata; dokunulan 13 test dosyası / 88 test PASS; `bun run lint` ilgili dosyalarda 0 error; `bun run i18n:sync` 8 dilde 0 missing / 0 extras.
- **Önceden var olan başarısız testler (HEAD c04e870'de de aynı):** `service.TestPublicProxyObservationsExcludeUnusableHealthAndHideCredentials`, `service.TestPublicProxyObservationsPaginateBeyondAHealthBatchWithFilteredRows` ve yük altında `model.TestModelWindowAcrossProcesses/sqlite` (tek başına PASS). Bu turda değiştirilmedi, sitede bulunan diğer bug olarak raporlandı.
- **Canlı doğrulama sınırı:** Gerçek WARP kaydı/tüneli, gerçek Artificial Analysis API anahtarı, canlı Psiphon/VPNGate 24 çıkışı, gerçek Discord 429 rotasyonu ve Google iframe piksel kontrolü bu ortamda doğrulanamadı; yalnızca yerel test/fixture ve Linux çapraz derleme kanıtı var.

## 18. Round 5 (29 Aralık) — kod teslimi, açık kabul sınırları

29 maddenin ayrıntılı sonucu: [Round 5 teslim ve açık işler](ROUND5-DELIVERY-2026-12-29.md).
Son kullanıcı talimatıyla uzun tam-test ve yeni screenshot/sandbox kabulü
istenmiyor; kısa Go kontrolleri ve derlemeler yapıldı. Aşağıdaki önceki kilometre
taşları tarihsel kayıttır; güncel teslim durumu §18.4–18.5'tedir. Sandbox ve canlı
entegrasyon engelleri kod teslimiyle tamamlanmış sayılmaz.

### 18.1 Prompt modelleri ve Deepgram — yerel kabul

- Prompt modelinde önce yönetici promptuyla seçili backend, sonra promptsuz özgün
  görünür model, ardından genel fallback denenir. Erişim engelleri atlanmaz.
  İstemcinin mevcut talimatları/cache kontrolleri/toolları korunur. Tahmin ve
  rezervasyon promptu içerir; görünür modelin fiyat/mode/fonlama kimliği değişmez.
  Gerçek Distribute→Relay loopback testlerinde direct BYOG/deployment/affinity ve
  fine-tune çakışmaları, ücretli billing ve fallback restorasyonu doğrulandı.
- Deepgram kanalının kapsamı synchronous STT/TTS REST ve bu API'lerin seçenekleri,
  zenginleştirmesi/subtitle çıktılarıdır. WebSocket/Voice Agent/Read/Flux veya
  asynchronous callback desteği iddia edilmez. Yanıtlar yazılmadan önce doğrulanır;
  bozuk yanıtta ücret yoktur. Sesin 3600 saniyeyi aşan kısmı kırpılmaz. Destek ve
  codec sınırları: [deepgram-channel.md](deepgram-channel.md).
- En son expanded audio/prompt/fallback/fonlama kabulü altı pakette PASS;
  filtresiz service testi PASS (14.087 s), root build ve bağımsız relaykit build PASS.
  Loglar: `round5-audio-prompt-acceptance-fixed.log`,
  `round5-service-fixtures-fixed.log`, `round5-audio-prompt-build.log`,
  `round5-relaykit-current-build.log` (oturum temp dizini).
- İlk filtreli koşumdaki `aff_code` UNIQUE ve boş quoted kolon hataları test
  fixture temizliği/başlatması kaynaklıydı; minimal yeniden üretimden sonra
  düzeltildi. Bunlar üretim billing hatası diye raporlanmıyor.
- Canlı Deepgram/Discord/NVIDIA/AA/proxy-tüneli/production doğrulanmadı.
  Buradaki 176 dosya / 815 test PASS önceki kilometre taşıdır. Sonraki tam koşum
  178 dosya / 838 testte HF Endpoints small-screen vakasıyla FAIL olmuştur;
  kullanıcı talimatıyla yeni tam koşum yapılmadı. Güncel kısa kanıtlar §18.5'tedir.

### 18.2 Tek kullanıcı arşivi — `VERIFIED_LOCAL`, saklama sınırlarıyla

- Kullanıcı ayrıntısında **İndir** format seçicisi: ZIP, TAR, TAR.GZ. RAR ve 7Z
  üretilmiyor; desteklenmeyen uzantılı ZIP dosyası verilmiyor. Endpoint:
  `GET /api/user/:id/archive?format=zip|tar|tar.gz` (tek format parametresi).
- Hem `user:read` hem `log:read` ve hedef hesaptan kesin yüksek rol zorunlu;
  root başka bir root hesabı dışa aktaramaz. Silinmiş hesaplar ve saklanan
  soft-deleted kayıtlar da aynı yetki denetiminden geçer. Hassas arşiv serbest
  bırakılmadan önce eşzamanlı audit kaydı yazılır; audit hatasında byte gönderilmez.
  Audit, teslimatın tamamlandığını değil indirme için serbest bırakıldığını söyler.
- `records/*.jsonl`: 46 sahipli veri kümesi; hesap/API ayarları, OAuth bağları,
  güvenli oturum/passkey/2FA metadata'sı, ödemeler/abonelikler/bakiye paketleri,
  uyarı/şüpheli olay/IP kayıtları, destek mesajları, sohbet/Studio/görev kayıtları,
  fine-tuning/deployment ve BYOG kayıtları. `manifest.json` küme ve satır sayılarını,
  eksik payload durumlarını ve bütün saklama/çıkarma sınırlarını açıklar.
- İngilizce `usage_logs/log-<id>.txt` bütün saklanan kullanım alanlarını ve
  orijinal `other` JSON'unu içerir; payload yerine ilgili
  `log_payloads/request-<ilk-sahipli-log-id>.txt` dosyasını gösterir. Aynı isteğin
  sahipli logları tek payload dosyasında birleştirilir. Saklanan tam request JSON,
  messages/tools, response ve ilişkili kullanım bilgileri korunur; dosya adları
  ham request ID'lerinden oluşturulmaz.
- **Tamlık sınırı:** geçmişte tutulmayan/redakte edilmiş veri geri getirilemez.
  Yanıt yakalama 256 KiB ile sınırlıdır; geçmiş kayıtlarda raw request/tools eksik
  olabilir. İkili medya/dosyalar, şifreler, API anahtarlarının sırları, oturum/refresh
  kimlikleri, passkey materyali, 2FA sırları ve gizli bildirim URL'leri dışarı
  verilmez. İlişkili başka kullanıcıların şüpheli-olay detayları ve münhasır
  sahipliği olmayan ortak/IP-temelli veriler dışa aktarılmaz. Bu, anlık ve
  transactionally consistent bir DB snapshot'ı değildir.
- Payload okuma önce log sahipliğini doğrular; çakışan başka sahip varsa payload
  verilmez. DB-first okuma, request-ID doğrulaması, private dizin, symlink/path
  confinement, ayrı LOG_DB ve bounded batch işlemleri kullanılır. Limitte sessiz
  kırpma değil hata: süreç başına hazırlama+indirme boyunca tek slot, 20 dakika
  hazırlama süresi, 2 GiB kümülatif girdi ve ayrıca geçici+çıktı toplam disk bütçesi,
  payload başına 16 MiB, en fazla 100.000 arşiv girdisi. İptal/hata/indirme sonu
  özel geçici dosyalar temizlenir; indirilen arşivi kullanıcı gizli tutmalıdır.
- UI authenticated Blob indirmesini ayrı `archive-api.ts` içinde yürütür;
  React Query cache'ine arşiv yazmaz. Çift gönderim eşzamanlı engellenir; hedef,
  operatör veya yetki değişince ve unmount'ta istek iptal edilir. Hata gövdeleri
  64 KiB ile sınırlı, güvenli kodlarla sekiz dilde gösterilir.
- **Kanıt:** model/service arşiv guard testleri PASS (2.601 s / 17.292 s);
  Linux'ta sekiz top-level arşiv testi ve alt senaryolar, symlink dahil SKIP yok.
  Son route/authz/teslimat/audit testi PASS (router 5.884 s). UI üç dosya/25 test,
  typecheck, odaklı oxlint, sekiz locale sync ve build (24.3 s) PASS.
- **Tarayıcı:** sandbox açık Chromium, gerçek production React bileşeni ve
  production CSS, açıkça sentetik yerel HTTP yanıtları: 15 kontrol/14 screenshot,
  sıfır page error. Sekiz dil, 320 px dar ekran, 320×240 karanlık/kısa ekran,
  Escape/odak dönüşü, üç formatın gerçekten açılması, hata/yeniden deneme, pending
  iptal, izin kaybı, hedef değişimi ve eşit-rolde gizleme doğrulandı. Kanıt:
  `%LOCALAPPDATA%/Temp/opencode/round5-archive-browser/evidence.json` ve
  `screenshots/`; Fransızca dar, karanlık kısa ve hata ekranları ayrıca incelendi.
  Bunlar canlı hesap/backend entegrasyonu veya production indirmesi kanıtı değildir.

### 18.3 Cooldown ve test fixture devamı

- Relay medya yükleme ve Aepi açık task-poll istekleri ortak `DoRelayRequest`
  yolunu kullanır: mevcut upstream 429/Retry-After korunur, sonraki açık istemci
  isteği geçmiş 429 yüzünden yerelde kesilmez. Aepi poll için 120 saniye bütçe var.
  İki ardışık istek regresyonları önce cooldown ile FAIL, onarım sonrası PASS.
  Proxy sağlık/kaynak indirme, kur ve runtime kurulumunun ayrı system-fetch
  cooldown'ları bu istekle kaldırılmadı.
- Service test DB'sinde `:memory:` SQLite'ın bağlantısı default lifetime ile
  kapanınca şema kayboluyordu: `SQL_MAX_LIFETIME=1` altında archive→video minimal
  koşumu `no such table: users` ile FAIL oldu. Yalnız test bağlantısına
  `SetConnMaxLifetime(0)` eklendi; aynı yeniden üretim PASS (16.186 s), filtresiz
  service PASS (30.366 s). Üretim havuz ayarı değiştirilmedi.
- Eski reseller overflow testinin int32 girdisi güncel 53-bit wallet sınırını
  aşmıyordu; test `common.MaxWalletQuota/100+1` kullanacak şekilde düzeltildi.
  Son karma controller koşumu başka bir fixture'ın asenkron IP risk işi DB
  restore sonrası devam ettiği için panic verdi. Bu nedenle son tam backend
  kapısı henüz PASS değildir; izole başarılar bu başarısızlığı silmez.

### 18.4 Birleşik model, protokol ve son düzeltmeler

- Kanal `combined_models` ayarı alias başına sıralı varyantlar, ayrı context
  tavanları ve `show_variants` içerir. Uygun farklı anahtarlar → sonraki varyant →
  başka alias kanalı → global fallback sırası uygulanır. Parasal token sayımı
  kapalı olsa da context uygunluğu hesaplanır. Alias fiyat/fonlama/grant kimliği
  sabittir; varyantlar kullanıcı engelleri/üyelik/window kurallarına uyar.
- Publication/cache/discovery raw Models ve mapping kökenlerinden gizli varyant
  sızdırmaz. Backend ayarları nested/duplicate/invalid/mapping-conflict
  yapılandırmayı reddeder. UI kontrollü satırlar ve yalnız editöre ait stable ID
  kullanır; sekiz dil. Önceki kanal UI koşumu 12 dosya/60 test PASS.
- Model-only JSON/multipart rewrite resim/rerank/image-edit'te seçili mapped
  varyantı gönderir; orijinal storage, boundary, part sırası/tekrarları, dosya
  byte'ları ve raw header/transfer-encoding korunur. Deneme Content-Type'ı geri
  yüklenir ve converted→passthrough fallback yeniden oynatılabilir.
- Eksik image/mask-only isteğinin combined erken dönüşünde validasyonu atlaması
  önce FAIL ile üretildi, sonra image doğrulaması sonrası rewrite ile düzeltildi.
  Pinned ordinary upstream 502'nin mevcut terminal davranışı korundu; yeni retry
  politikası icat edilmedi. Eski Retry-After başarılı dispatch'e taşınmaz.
- Uygun kanal kalmadığında nil ChannelMeta metric panic'i deterministik FAIL ile
  yeniden üretildi; channel ID=0 ile model failure metriği korunarak düzeltildi.

### 18.5 Son kısa doğrulama, temizlik ve sınırlar

- `round5-final-go-quick.log`: 10 ilgili Go paketinde PASS; controller 2.744 s,
  model 2.971 s, router 5.090 s, service 22.640 s. İlk filtre Discord testlerini
  seçmedi; ayrı filtresiz `service/discordbot` PASS (0.610 s).
- Son combined publication/validation ve nil-channel metrics ek koşumu:
  model .100 s / perf_metrics .073 s PASS. Combined/protocol odaklı önceki son
  koşum controller .508 s / openai .116 s / relay-common .100 s PASS.
- Root `go build ./...` ve bağımsız `relaykit` `GOWORK=off go build ./...` PASS.
  İlk paralel root build geçici harness temizliğiyle çakışıp “no Go files” verdi;
  boş dizin kaldırılınca temiz tekrar PASS. Hata gizlenmedi.
- Frontend `bun run build:check` (typecheck+production build) PASS; son küçük
  lint düzeltmeleri sonrasında tekrarlandı. Ek kısa UI: 2 dosya/12 test ve blog
  1 dosya/28 test PASS. Sekiz dil sync missing/extras/untranslated=0.
- Touched-file lint **tam yeşil değildir**: aynı config ile HEAD snapshot'ında
  59, mevcut dosyalarda 54 eski hata. BYOG hooks uyarısında yalnız aynı iki
  bağımlılığın mesaj sırası değişmiştir; ilgili effect bu turda değiştirilmedi.
  Yeni nested-ternary, t-dependency, non-null assertion ve replaceAll bulguları
  giderildi. Eski hooks/nested/Fast Refresh borcu ilgisiz refactor ile örtülmedi.
- Geçici `tmp_live_blog`, `tmp_live_ssrf`, `tmp-dump.test.tsx` temizlendi;
  arşiv fixture sunucusu kapatıldı. Node_modules/build cache rastgele silinmedi.
  Compose değişmedi; privileged/host-network/izolasyonsuz yürütme ve subagent yok.
- Yeni tam suite, browser, Linux/sandbox canlı kabulü kullanıcı isteğiyle
  yapılmadı. Önceki full test hataları, sandbox OS/ağ/pip/kalıcılık/kaynak
  kabulleri ve gerçek Discord/NVIDIA/AA/Deepgram/tünel erişimi açık kalır.
