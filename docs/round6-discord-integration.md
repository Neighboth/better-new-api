# Round 6 Discord R6-10–13 entegrasyon ve doğrulama notları

> **31 Aralık 2026 merkezi entegrasyon notu:** Ortak router, normal/hızlı
> migration ve sekiz locale/static-key birleştirmesi ana çalışma ağacında
> tamamlandı. Aşağıdaki ajan teslimine ait “ekleyin”, “ana oturumda kaldı” ve
> geçici derleme/typecheck engeli kayıtları teslim anının tarihsel kaydıdır;
> güncel açık iş listesi değildir. Son doğrulama ve gerçek erişim sınırları için
> [Round 6 kabul kaydı](ROUND6-ACCEPTANCE-2026-12-30.md) esas alınır.
> Yerel fixture sonucu canlı sağlayıcı veya production kabulü sayılmaz.

**Merkezi sonuç:** Discord medya/file migration'ları, expiry sweeper ve sekiz
dil bağlandı. Guild yokken 11 bağımlı seçicinin devre dışı kalması, kanal/rolün
isimle seçimi ve reset yerel tarayıcı fixture'ında doğrulandı. Reply-only geçmiş,
owner/channel/guild/revision sihirbazı, anonim username ve journal/write-fence
silme regresyonları odaklı testlerde geçti. Canlı Discord guild/izinleri ve
production 72 saatlik medya yaşam döngüsü ayrıca kabul gerektirir.

Tarih: 2026-12-30/31
Kapsam: `docs/ROUND6-ACCEPTANCE-2026-12-30.md` içindeki R6-10, R6-11, R6-12 ve R6-13.

Bu belge, başka ajanların ortak çalışma ağacındaki değişikliklerini geri almadan yalnızca Discord kapsamında yapılan uygulamayı, kesin sembolleri, doğrulama komutlarını ve canlı ortamda kalan kabul maddelerini kaydeder. Commit/push yapılmamıştır; `docker-compose.yml`, host-network, privileged veya host-root değişikliği yoktur.

## 1. Merkezi entegrasyon noktaları

Bu çalışma sırasında `main.go`, `model/main.go`, `router/api-router.go` ve genel locale dosyaları ana oturumun sorumluluğunda bırakıldı. Belge yazılırken güncel çalışma ağacında aşağıdaki kayıtlar zaten mevcuttu; nihai birleştirme farklı bir ağaçtan yapılırsa aynı tam adlar kullanılmalıdır.

### Veritabanı migration

`model/main.go`:

- AutoMigrate listesi:
  - `model.DiscordMedia{}`
  - `model.DiscordMediaFile{}`
- Migration/kayıt listesi:
  - `{&DiscordMedia{}, "DiscordMedia"}`
  - `{&DiscordMediaFile{}, "DiscordMediaFile"}`

İlgili model dosyası: `model/discord_media.go`.

`Task.PrivateData.DiscordMediaID` ayrı bir sütun değil, mevcut `Task.PrivateData` JSON alanının parçasıdır. Yeni fiziksel dosya tablosu `discord_media_files`, medya sahibi/yaşam döngüsü tablosu `discord_media`dır.

### Arka plan temizliği

`main.go` içinde video sweeper yanında:

```go
service.StartVideoExpirySweeper()
service.StartDiscordMediaExpirySweeper()
```

`service.StartDiscordMediaExpirySweeper()` (`service/discord_media.go`) ilk turu hemen, sonraki turları saatlik çalıştırır. Process içi durum tutmaz; tüm adaylar ve tombstone kayıtları veritabanındadır, restart sonrası kaldığı yerden devam eder.

Ayrıca genel `service.sweepVideoAssets()` (`service/video_storage.go`) başında `SweepDiscordMedia(now)` çağrılır ve Discord ledger’ına ait `VideoAsset` satırları eski genel sweeper tarafından çift silinmesin diye atlanır.

### HTTP route’ları

Discord kaynak seçicileri:

- `GET /api/option/discord-bot/guilds` → `controller.GetDiscordBotGuilds`
- `GET /api/option/discord-bot/channels` → `controller.GetDiscordBotChannels`
- `GET /api/option/discord-bot/roles` → `controller.GetDiscordBotRoles`

Kayıt: `router/api-router.go`; yetki: `middleware.RequirePermission(authz.SystemSettingRead)`.

Yönetici video tablosu:

- `GET /api/admin/video/list` → `controller.AdminListVideos`
- `POST /api/admin/video/delete` → `controller.AdminDeleteVideo`

Kayıt: `router/api-router.go`; grup `middleware.AdminAuth()` altındadır. Yeni anonim medya için herkese açık dosya/URL route’u eklenmemiştir.

Discord relay claim’i için yeni route yoktur. Mevcut:

- `POST /v1/images/generations` → `controller.Relay(..., RelayFormatOpenAIImage)`
- `POST /v1/videos` → `controller.RelayTask`

istekleri `X-Discord-Media-Claim` başlığını taşır.

### Locale

Genel `web/src/i18n/locales/*.json` ve `static-keys.ts` bu kapsamda doğrudan düzenlenmedi. Yeni frontend anahtarlarının sekiz dil karşılığı:

- `docs/round6-discord-translations.json`

Biçim: `dil → anahtar → çeviri`. Sekiz dil: `en`, `tr`, `zh`, `zh-TW`, `fr`, `ru`, `ja`, `vi`.

Discord bot gömlek/etkileşim metinlerinin sekiz dil karşılıkları ise kod içinde `service/discordbot/i18n.go` ve `service/discordbot/i18n_media.go` dosyalarındadır; bunlar frontend locale dosyası değildir.

## 2. R6-10 — Guild kapısı, isimli seçiciler, dil ve başlık

### Frontend

Dosya: `web/src/features/system-settings/operations/discord-bot-settings-section.tsx`

Kesin semboller:

- `SITE_LANGUAGES`: Dil seçici değerleri yerine anlaşılır yerel adlar (`English`, `Türkçe`, `简体中文`, `繁體中文`, `Français`, `Русский`, `日本語`, `Tiếng Việt`) gösterir.
- `normalizeLanguage`: Eski/alternatif dil kodlarını sekiz desteklenen koda normalize eder.
- `fetchDiscordOptions`: Guild ID yoksa istek atmaz; HTTP 200 içindeki `success:false` sözleşmesini ve `code` alanını korur.
- `DiscordChannelField`: Kanalı ham ID ile değil, Discord’dan gelen `{id,name}` seçenekleriyle seçtirir. Seçili ID listede yoksa ham ID gösterilmez; `Selected channel is unavailable` durumu ve disabled ek seçenek gösterilir.
- `DiscordRoleMultiField`: Rolleri isimli `MultiSelect` ile seçtirir; erişilemeyen seçim için ham ID yerine `Selected role is unavailable` etiketi ve uyarısı kullanılır.
- `resourceStatus`: Guild eksik, yükleniyor, izin hatası, genel yükleme hatası, boş kanal/rol listesi durumlarını açıklar.
- `guildReady`: `guildId.trim().length > 0`; guild yokken kanal, rol, model ve video alanları disabled olur. Video anahtarı guild değişiminde/eksik guild’de `false` sıfırlanır.
- `Role Permissions` başlığı aynı ayar sayfası başlık düzeninde `text-base font-semibold` ile render edilir.

Guild değişiminde React Query anahtarı guild ID içerir; eski guild’in kanal/rol yanıtı yeni guild’in seçenekleriymiş gibi sızmaz.

### Backend

Dosya: `controller/discord_guild.go`

- `GetDiscordBotGuilds`
- `GetDiscordBotChannels`
- `GetDiscordBotRoles`

Guild doğrulaması ve yetki hataları:

- Upstream 401/403 → `DISCORD_PERMISSION_DENIED`
- Diğer upstream/erişim hataları → `DISCORD_UNAVAILABLE`

Bot tarafında guild eksik/uyumsuzsa guild’e bağlı sohbet, görüntü, video ve rol işlemleri çalışmaz; DM ve guild’den bağımsız token/dil gibi ayarlar gereksiz yere kapatılmaz.

Regresyon:

- `service/discordbot/guild_regression_test.go::TestMissingOrDifferentGuildCannotRunGuildChatOrMedia`
- `web/src/features/system-settings/operations/__tests__/discord-bot-settings-section.test.tsx`
- `web/src/features/system-settings/operations/__tests__/discord-bot-settings-i18n.test.ts`

## 3. R6-11 — Busy kullanıcı ve owner-only sayfalı sihirbaz

### Busy geri bildirimi ve silme

Dosya: `service/discordbot/busy.go`

- `(*Bot).rejectBusyMedia`
- Yeni mesaj için genel “isteğiniz gerçekleştirilemiyor” hatası yerine `generation.busy` metni gösterilir.
- Uyarı gönderiminden sonra beş saniye beklenir.
- Silinen mesajlar yalnızca:
  - ikinci/yeni kullanıcı mesajı (`m.messageID`),
  - busy uyarısı (`warning.ID`)
- İlk üretim mesajı ve ilk iş korunur.
- Silme hatası `Discord busy cleanup failed ...` olarak loglanır; üretim iptal edilmez.
- Eşzamanlı kullanıcı işi için `generationQueue` (`service/discordbot`), kullanıcı/kanal/billing anahtarı bazında atomik rezervasyon ve bekleme uygular.

Regresyonlar:

- `TestBusyMessageHandlerWarnsThenDeletesOnlySecondMessageAndWarning`
- `TestBusyCleanupPermissionFailureIsLoggedWithoutCancellingGeneration`

### Medya ayar sihirbazı

Dosyalar:

- `service/discordbot/wizard.go`
- `service/discordbot/wizard_regression_test.go`

Kesin semboller:

- `mediaWizardTTL = 10 * time.Minute`
- `mediaWizard`
- `needsWizard`
- `wizardModels`
- `(*mediaWizard).steps`
- `(*mediaWizard).revalidate`
- `(*mediaWizard).panel`
- `(*Bot).openMediaWizard`
- `(*Bot).handleMediaWizard`

Davranış:

- Yalnız prompt verilmiş ve zorunlu model/süre/kalite/oran/boyut seçimleri eksikse sihirbaz açılır.
- Seçenekler gerçek site medya katalogundan (`operation_setting` medya model kuralları ve `service.FindMediaModel`) gelir.
- Sayfa başına en fazla 25 seçenek; geri/ileri sayfa düğmeleri vardır.
- Model değişince süre/kalite/oran/boyut seçenekleri ve koşullu kurallar yeniden doğrulanır; geçersiz eski seçim temizlenir.
- Custom ID içindeki kullanıcıya güvenilmez; `handleMediaWizard` backend’de owner, channel, guild, panel mesajı, oturum anahtarı ve revision doğrular.
- İptal ve 10 dakikalık timeout vardır; timeout sonrası panel düzenlenir, iş/ücret başlatılmaz.
- Confirm altında oturum tek kullanımlık tüketilir; çift onayda tek üretim başlar.
- Kaldırılmış/bilinmeyen model eski custom ID ile çalıştırılamaz. Katalog boşsa yalnız açık bot/legacy model adı korunur.
- Tüm zorunlu parametreleri açık komutlar sihirbaza girmeden çalışabilir.

Regresyonlar:

- `TestMediaWizardMessageWaitsForOwnerSelectionsAndConfirmation`
- `TestMediaWizardExplicitCompleteCommandBypassesSetup`
- `TestMediaWizardConcurrentConfirmationStartsExactlyOneJob`
- `TestMediaWizardConfirmRechecksCurrentRolePermission`
- `TestMediaWizardRejectsStaleRevisionAndRemovedModelBeforeSubmission`
- `TestMediaWizardRecomputesConditionalOptionsAndClearsChangedModel`
- `TestMediaWizardPaginationCancellationAndTimeoutThroughHandlers`
- `TestMediaSlashCommandsExposeModelAndSize`

## 4. R6-12 — Yeni mention, reply dalı ve embed düzeni

Dosyalar:

- `service/discordbot/conversation.go`
- `service/discordbot/embed.go`
- `service/discordbot/conversation_regression_test.go`

Kesin semboller:

- `chatBranch`
- `(*Bot).replyBranch`
- `(*Bot).rememberChatReply`

Davranış:

- Yeni mention’da `MessageReference` yoksa geçmiş boş başlar; önceki mention sohbeti sürdürülmez.
- Geçmiş dalı yalnızca gerçek bir bot mesajının ID’sine bağlanır.
- Reply edilen mesajın yazarı bot değilse, mesaj başka owner/channel/guild’e aitse veya referans uyuşmuyorsa dal açılmaz.
- Dal sahibi, kanal ve guild eşleşmesi ayrıca kontrol edilir.
- Dal ömrü 30 gün, process içi en fazla 4096 dal, dal başına en fazla 40 geçmiş girdisi ile sınırlıdır.
- `UserHistory` yalnız uyumluluk/son dal kaydıdır; yeni mention için örtük prompt kaynağı olarak kullanılmaz.
- Reset sırasında artan epoch, reset öncesi başlamış gecikmiş relay yanıtının eski dalı yeniden yazmasını engeller.

Embed:

- Reset ve dil düğmeleri aynı `secondaryButton` stilini kullanır.
- Dil düğmesinde `🌐` emoji (`languageButton`) vardır.
- `renderEmbed` içindeki chat, video generating/ready/failed ve image ready/failed panelleri alanları düzenler; anlamlı paragraf/kod blokları korunurken alan/embed sonu boşlukları temizlenir.
- İlerleme paneli prompt, model, kalite, süre, oran, boyut, durum ve ilerlemeyi ayrı alanlarda gösterir; sağlayıcı yüzde vermemişse `progress.waiting` açıklaması kullanılır.

Güçlendirilmiş regresyon:

`TestChatHandlerUsesCleanMentionsAndImmutableOwnedReplyBranches` artık fixture’dan dönen Discord mesaj ID’lerini sıralı/benzersiz yapar: ilk bot yanıtı `21`, ikincisi `22`. İlk yanıta reply ilk dalı, ikinci yanıta reply ikinci dalı sürdürür; başka kullanıcı ve bot dışı quoted author temiz geçmişe düşer.

Ayrıca:

- `TestChatHandlerDeliversMatchingButtonsAndTrimmedUnicodePanels`
- `TestMentioningBotInChatTriggersReplyWithoutMentionInHistory`

## 5. R6-13 — Anonim medya kaydı, admin kullanıcı adı ve 72 saatlik fiziksel temizlik

### 5.1 Üretim öncesi sahip kaydı ve claim

`service/discordbot/media.go`:

- Üretim/relay çağrısından önce `model.CreateDiscordMedia(m.media)` çağrılır.
- `DiscordMedia`; Discord kullanıcı ID/kullanıcı adı, site sahibi (`SiteUserID`), gerçek relay/billing sahibi (`BillingUserID`), token, guild/channel/message, prompt/model, task ID, claim hash, `ActiveUntil`, `ExpiresAt`, tombstone ve version alanlarını taşır.
- `relay.mediaClaim = claim` ile claim, yalnızca yerel relay isteğine eklenir.

`service/discordbot/client.go`:

- `X-Discord-Media-Claim` yalnızca `POST /v1/images/generations` ve `POST /v1/videos` isteklerine eklenir.

`controller/discord_media_claim.go`:

- `applyDiscordMediaClaim`
- Normal token kimliği (`token_id`, `id`) doğrulandıktan sonra claim tüketilir.
- `model.ClaimDiscordMedia` claim hash’ini, token’ı, billing user’ı, medya türünü, süreyi ve tek kullanımlık `claimed_at = 0` CAS’ını doğrular.
- Claim, sahibi/billing hesabı/token/kind/task ID’yi değiştiremez.

Çağrı yerleri:

- `controller/relay.go` image yolu: `RelayFormatOpenAIImage` sonrası image claim.
- `controller/relay.go` task/video yolu: `RelayTask` içinde video claim.
- Video claim, `relayInfo.TaskRelayInfo.PublicTaskID` değerini backend tarafından önceden ayrılmış `DiscordMedia.TaskID` ile değiştirir.
- Task oluşturulduktan sonra `task.PrivateData.DiscordMediaID = c.GetString("discord_media_id")` yazılır.

### 5.2 Anonim görüntü dosyası

`service/discord_media.go`:

- `StoreDiscordImage`
- Yalnız `Kind == image`, `SiteUserID == 0`, izinli uzantı (`.png/.jpg/.webp/.gif`) ve boş olmayan veri için çalışır.
- Dosya: `uploads/discord/<media.ID>/image<ext>`
- Yazım `O_CREATE|O_EXCL`, `0600`, `Sync` ve journal/fence altında yapılır.

Discord görüntüsü kullanıcıya Discord attachment olarak gönderilmeye devam eder; sunucu tarafındaki kopya yalnızca yaşam döngüsü ve denetim içindir, herkese açık URL değildir.

### 5.3 Video, parça ve watermark/cache yolları

`service/video_storage.go`:

- `downloadVideoAsset` şu yolları daha dosya açılmadan journal’lar:
  - final: `uploads/videos/<billingUserID>/<file>`
  - parça: `<final>.part`
  - watermark geçici: `<final>.part.wm.mp4`
- İndirme ve FFmpeg watermark işlemi uzun ağ/CPU işi olarak fence dışında çalışır; DB transaction içinde ağ çağrısı yapılmaz.
- Final rename kısa bir `model.FenceDiscordMediaFileWrite` altında yapılır.

`controller/video_proxy.go`:

- `service.JournalDiscordTaskCache` ile watermark proxy cache yolları journal’lanır:
  - `uploads/media_cache/wm_<config-hash>.mp4`
  - `.tmp`
  - `.tmp.wm.mp4`
- Cache rename’leri `model.FenceDiscordMediaFileWrite` altında yapılır.
- Watermark DB exemption okuması (`ShouldApplyVideoWatermark`) fence/transaction dışında kalır; tek bağlantılı SQLite’ta deadlock riski bu şekilde önlenir.

`model/video_asset.go`:

- `ClaimVideoStorage` ve `FinishVideoStorage`, `model.DiscordMediaStorageActive` ile expired/tombstoned Discord ledger’ını kontrol eder.
- Süresi dolmuş/tombstone’lanmış ledger için geç kalan worker yeni asset veya başarılı sonuç commit edemez.

### 5.4 Yol güvenliği

`model/discord_media.go`:

- `DiscordMediaFilePath`
- Yalnızca göreli, temiz, local path kabul edilir; `:` ve traversal reddedilir.
- Image yolu yalnızca `uploads/discord/<media.ID>/...` dizini ile sınırlıdır.
- Video yolu yalnızca `uploads/videos/<billingUserID>/...` dizini içindir.
- Cache yolu `uploads/media_cache/` altında ve media ID öneki veya bilinen `wm_<hash>.mp4` biçimiyle sınırlıdır.

`service/discord_media.go`:

- `checkDiscordMediaFilePath`
- Symlink olan ara bileşenleri reddeder.
- Silme işlemi `os.OpenRoot(".")` + `root.Remove(path)` ile çalışma kökü dışına çıkışı engeller.

### 5.5 72 saatlik temizlik ve referans koruması

Saklama kuralı:

- Yalnız `SiteUserID == 0` olan hesapsız/anonim Discord medyası için `ExpiresAt = CreatedAt + 72h`.
- Bağlı hesap medyasında `ExpiresAt = 0` kalır; mevcut kullanıcı/video saklama politikası değiştirilmez.
- `ActiveUntil`, üretim/poll/saklama işi sürerken erken temizliği engeller.

Temizlik sembolleri:

- `StartDiscordMediaExpirySweeper`
- `SweepDiscordMedia`
- `model.ExpiredDiscordMedia`
- `model.CleanupDiscordMedia`
- `model.discordMediaFileUnreferenced`

`CleanupDiscordMedia` iki aşamalıdır:

1. İlk transaction:
   - Ledger’ın süresi dolmuş, aktif işinin bitmiş ve temizlenmemiş olduğunu doğrular.
   - Task sahibi/billing/DiscordMediaID bağını kontrol eder.
   - Aktif `VideoStorageDue` varsa temizliği erteler.
   - Task içindeki sonuç/storage verisini temizler.
   - Ledger’a `DeletedAt` tombstone yazar.
2. İkinci transaction:
   - Aynı ledger satırında write fence/version artırımı yapar.
   - Journal’daki her fiziksel yol için referans kontrolü yapar.
   - Dosyayı güvenli root içinde siler.
   - İlgili `VideoAsset` satırını `deleted=true, deleted_reason=discord_expired` işaretler.
   - Başarılı olursa `CleanedAt` yazar.

Referans kontrolleri:

- Aynı fiziksel yol başka bir `DiscordMediaFile` satırında kullanılıyorsa silinmez.
- Başka bir aktif `VideoAsset` aynı dosya adını kullanıyorsa silinmez.
- `StudioItem.payload` içinde dosya adı geçiyorsa silinmez.
- Task `private_data`, `data`, result URL veya video storage job içinde dosya adı geçiyorsa ve task bu medyanın kendi exact task/private-ledger bağı değilse silinmez.
- Referans veya geçici silme hatasında `CleanedAt = 0` kalır; sonraki saatlik turda ve restart sonrası yeniden denenir.

Genel video sweeper, Discord ledger’ına ait asset’leri eski best-effort yolla silmez; Discord medyasının kendi journal/ref-check/tombstone akışı kullanılır.

### 5.6 Admin video tablosunda Discord kullanıcı adı

`controller/admin_videos.go`:

- `model.DiscordMediaUsernamesByTaskIDs` ile task ID’lerine göre anonim Discord ledger’ları toplu okunur.
- `AdminListVideos`, yalnız `site_user_id = 0` ledger’ları için paylaşılan billing site kullanıcı adını değil, gerçek `DiscordUsername` değerini satırın `Username` alanına yazar.
- Bağlı hesaplarda normal site kullanıcı adı akışı korunur.
- Admin endpoint’i mevcut `AdminAuth` altında kalmaya devam eder; yeni yetki gevşetmesi yoktur.

Regresyon:

- `controller/admin_discord_media_test.go::TestAdminListVideosShowsAnonymousDiscordUsername`

### 5.7 Discord DM/attachment erişimi

`service/discordbot/media.go`:

- Video bileşeni custom ID içindeki kullanıcı adına değil, kalıcı `DiscordMedia` owner/guild/channel/panel/message kaydına göre doğrulanır.
- DM gönderimi için dosya `service.OpenTaskVideo(task)` üzerinden açılır.
- `OpenTaskVideo` exact billing user, task, aktif asset, expiry, boyut ve result URL eşleşmesi ister.
- Paylaşılan billing hesabının normal task URL’si Discord kullanıcısına paylaşılmaz; başarısız/büyük/bağsız dosyada ephemeral “artık kullanılamıyor” yanıtı verilir.

Regresyonlar:

- `TestDiscordVideoComponentsRequireExactBackendBindingAndDeliverPrivateFile`
- `TestDiscordVideoComponentRejectsForgedCreatorAndUnboundPanel`
- `TestVideoComponentWithoutBackendBindingRejectsOwnerAndOthers`
- `TestAnonymousDiscordRelayDoesNotOwnBillingAccountsStudio`
- `TestAnonymousDiscordImageJournalsOwnerBeforeProviderAndPersistsFile`

### 5.8 Kullanıcıya üç günlük saklama bildirimi

`service/discordbot/embed.go` içinde anonim (`data["anonymous"] == "1"`) image ready, video generating ve video ready panellerinin altına:

```go
botText(lang, "media.retention")
```

eklenir. Sekiz dildeki metin `service/discordbot/i18n_media.go` içinde tanımlıdır; İngilizce kaynak:

> Unlinked media is stored on this server for 3 days (72 hours), then deleted.

## 6. Doğrulama komutları ve sonuçlar

Aşağıdaki sonuçlar bu çalışma oturumunda Windows + Go 1.27 + SQLite + yerel HTTP/Discord REST fixture’ları ile alınmıştır.

### Go — Discord bot paketi

Komut:

```powershell
go test ./service/discordbot -count=1 -timeout=120s
```

Sonuç:

```text
ok  github.com/QuantumNous/new-api/service/discordbot  0.441s
```

Bu paket; guild, busy, mention/reply, wizard (onay anında güncel rol iznini yeniden kontrol eden test dahil), medya sahipliği, panel bileşenleri, embed ve önceki Discord regresyonlarını içerir.

Ayrıca Windows `go test` unlink/antivirus kilidi görüldüğünde test binary’si derlenip doğrudan çalıştırıldı; benzersiz mesaj ID’li conversation değişikliğinden sonra tam binary koşumu exit 0 / `PASS` verdi.

### Go — Discord media lifecycle ve video storage

Komut:

```powershell
go test ./service -run 'TestDiscordMediaExpiry|TestVideoStorage' -count=1 -timeout=180s
```

Sonuç:

```text
ok  github.com/QuantumNous/new-api/service  1.210s
```

Özel lifecycle testleri:

- `TestDiscordMediaExpiryRemovesJournaledFilesAfterDatabaseReopen`
  - Image, video final, `.part`, `.part.wm.mp4`, media-cache ve media-cache `.tmp.wm.mp4` yollarını gerçek dosya olarak oluşturur.
  - DB bağlantısını kapatıp yeni bir SQLite bağlantısı açarak restart sonrası davranışı doğrular.
  - Süre dolunca tüm journal’lı dosyaların silindiğini, asset’in deleted olduğunu, task result URL’sinin temizlendiğini, ledger `DeletedAt/CleanedAt` aldığını ve geç kalan `FinishVideoStorage` çağrısının `won=false` olduğunu doğrular.
- `TestDiscordMediaExpiryPreservesActiveLinkedAndSharedFiles`
  - Aktif anonim image dosyasını, bağlı hesap videosunu ve başka `StudioItem` tarafından referanslanan paylaşılan dosyayı korur.
  - Paylaşılan referans kalktıktan sonra sonraki sweep turunda dosyanın silinebildiğini doğrular.

İlk kırmızı koşumda dosyaların kaldığı, `DeletedAt/CleanedAt` değerlerinin sıfır olduğu ve task result URL’sinin temizlenmediği gözlenmişti; uygulama sonrası testler yeşile döndü.

### Go — Router/controller/model

Router:

```powershell
go test ./router -run Discord -count=1 -timeout=180s
```

Sonuç:

```text
ok  github.com/QuantumNous/new-api/router  5.098s
```

Bu koşum aşağıdaki yeni claim regresyonlarını da içerir:

- `TestDiscordImageClaimIsConsumedBeforeProviderAndCannotReplay`
- `TestDiscordVideoClaimBindsPreallocatedTaskAndRejectsReplay`
- `TestDiscordClaimRejectsTokenOwnerMismatchBeforeProvider`

Controller:

```powershell
go test ./controller -run '^(TestAdminListVideosShowsAnonymousDiscordUsername|TestRelayTaskSelectedChannelPricing|TestRelayTaskRepricesReservationBeforeRetry|TestRecalcQuotaFromRatios)$' -count=1 -timeout=120s
```

Sonuç:

```text
ok  github.com/QuantumNous/new-api/controller  0.569s
```

Ek Discord controller alt kümesi:

```powershell
go test ./controller -run Discord -count=1 -timeout=120s
```

Sonuç:

```text
ok  github.com/QuantumNous/new-api/controller  0.604s
```

Admin kullanıcı adı regresyonu ilk koşumda şu beklentiyle kırmızıydı:

```text
expected: discord-fixture
actual:   shared-bot
```

Patch sonrası geçti.

Model:

```powershell
go test ./model -run Discord -count=1 -timeout=90s
```

Sonuç:

```text
ok  github.com/QuantumNous/new-api/model  0.119s
```

### Derleme, vet ve biçim

```powershell
go build ./...
```

Başarılı, çıkış kodu 0.

```powershell
go vet ./service/discordbot ./controller ./router ./model
go vet -tests=false ./service
```

Her ikisi de başarılı.

Değişen Go dosyalarında `gofmt -l` boş; ilgili tracked dosyalarda `git diff --check` temiz.

### Frontend testleri

Komut:

```powershell
bun run test src/features/system-settings/operations/__tests__/discord-bot-settings-section.test.tsx src/features/system-settings/operations/__tests__/discord-bot-settings-i18n.test.ts --maxWorkers=1 --testTimeout=20000
```

Sonuç:

```text
Test Files  2 passed (2)
Tests       16 passed (16)
Duration    51.48s
```

### Typecheck, lint ve format

```powershell
bun run typecheck
```

Sonuç: başarılı (hata çıktısı yok).

Hedefli lint:

```powershell
bunx --no-install oxlint -c .oxlintrc.json `
  src/features/system-settings/operations/discord-bot-settings-section.tsx `
  src/features/system-settings/operations/__tests__/discord-bot-settings-section.test.tsx `
  src/features/system-settings/operations/__tests__/discord-bot-settings-i18n.test.ts
```

Sonuç: hata yok.

Format:

```powershell
bunx --no-install oxfmt --check <aynı üç dosya>
```

Sonuç:

```text
All matched files use the correct format.
```

Son tekrarlar:

```powershell
bun run test src/features/system-settings/operations/__tests__/discord-bot-settings-section.test.tsx src/features/system-settings/operations/__tests__/discord-bot-settings-i18n.test.ts --maxWorkers=1 --testTimeout=20000
# 2 dosya / 16 test PASS, 12.08s

go test ./service/discordbot ./service ./model -run 'Discord|TestBusy|TestChatHandler|TestMediaWizard|TestVideoStorage' -count=1 -timeout=240s
# discordbot ok 2.022s, service ok 1.561s, model ok 0.135s
```

Eşzamanlı çalışan başka bir ajanın tamamlanmamış Deepgram dosyaları (`controller/deepgram_callback.go`, `controller/deepgram_native.go`; her ikisi de bu Discord çalışması sırasında untracked WIP olarak görüldü) son toplu controller/router derlemesinde şu hataları üretti:

```text
controller/deepgram_callback.go: bytes/context imported and not used
undefined: common.Sha256
undefined: contextWithDeepgramTimeout
undefined: serviceGetDeepgramHTTPClient
```

Bu hata Discord dosyalarından kaynaklanmaz; Discord controller/router testleri bu WIP dosyaları ağaca düşmeden önce yukarıdaki ayrı komutlarla geçmişti. Ana oturum genel build/test'i birleştirme sonrası tekrar çalıştırmalıdır.

## 7. Bu teslimdeki ilgili dosyalar

Yeni/önemli backend dosyaları:

- `model/discord_media.go`
- `service/discord_media.go`
- `service/discord_media_test.go`
- `controller/discord_media_claim.go`
- `controller/admin_discord_media_test.go`
- `router/discord_media_claim_test.go`

Düzenlenen mevcut backend dosyaları:

- `model/video_asset.go`
- `service/video_storage.go`
- `controller/relay.go`
- `controller/video_proxy.go`
- `controller/admin_videos.go`
- `router/discord_media_test.go`
- `service/discordbot/busy.go` (yeni dosya)
- `service/discordbot/conversation.go` (yeni dosya)
- `service/discordbot/wizard.go` (yeni dosya)
- `service/discordbot/i18n_media.go` (yeni dosya)
- `service/discordbot/media.go`
- `service/discordbot/client.go`
- `service/discordbot/embed.go`
- `service/discordbot/round5_test.go`
- `service/discordbot/relay_test.go`
- `service/discordbot/conversation_regression_test.go` (yeni dosya)
- ve önceki Discord regresyon/test dosyaları.

Frontend:

- `web/src/features/system-settings/operations/discord-bot-settings-section.tsx`
- `web/src/features/system-settings/operations/__tests__/discord-bot-settings-section.test.tsx`
- `web/src/features/system-settings/operations/__tests__/discord-bot-settings-i18n.test.ts`

Belgeler:

- `docs/round6-discord-integration.md`
- `docs/round6-discord-translations.json`

## 8. Canlı ortamda doğrulanmayanlar ve kalan kabul

Yerel doğrulama; Discord REST/gateway yerine sentetik HTTP/REST fixture, loopback provider, SQLite ve geçici dizinler kullanır. Aşağıdakiler bu çalışmayla canlı olarak kanıtlanmamıştır:

- Gerçek Discord gateway bağlantısı, slash command kaydı ve gerçek Discord istemcisiyle tıklama/ekran davranışı.
- Gerçek Discord kanal/rol/guild izinleri ve 403/429 davranışı.
- Gerçek Discord CDN/attachment ve DM dosya boyutu limitleri; büyük videonun DM yerine güvenli “erişilemez” yanıtı.
- Gerçek medya sağlayıcıları, gerçek video/image üretimi, ücretli çağrı ve gerçek provider retry/rate-limit davranışı.
- 72 saatin gerçek zamanlı beklenmesi; süre davranışı geçmiş timestamp ve yeniden açılan SQLite ile doğrulandı.
- MySQL/PostgreSQL üzerinde migration ve JSON/task alanı davranışı.
- Çoklu gateway/worker instance’ında süpürücü ve fence davranışı.
- Gerçek production uploads volume izinleri, disk doluluğu, symlink/ACL ve Windows/Linux dosya kilidi farkları.

Bu nedenle R6-10–13 için yerel regresyonlar ve derleme kanıtı `VERIFIED_LOCAL` niteliğindedir; canlı Discord + gerçek sağlayıcı + production depolama kabulü ayrıca yapılmalıdır.
