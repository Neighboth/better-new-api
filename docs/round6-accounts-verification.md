# Round 6 — hesaplar: uygulama ve doğrulama teslimi

Tarih: 30 Aralık 2026. Kapsam: **R6-17,27,30,31,32,33 / görev 155**.
Ortam: Windows, SQLite (dosya/WAL yarışları dahil), Bun/Vitest + React/jsdom.

İstenen kod ve odaklı regresyonlar hazır; aşağıdaki yerel kontroller geçti.
**Merkezi migration, referral rota kayıtları ve locale birleştirmesi henüz bu
çalışma tarafından yapılmadı.** Bunlar uygulanmadan dağıtıma hazır sayılmamalı.
Tam bağlantılar: [round6-accounts-integration.md](round6-accounts-integration.md).
Çeviriler: [round6-accounts-translations.json](round6-accounts-translations.json).

## 1. İsteklerin sonucu

### R6-17 — Hızlı İşlem sonrası izin verilen hesabın normal kullanımı

- Hızlı İşlem'in açık bıraktığı hesap ile kısıtladığı hesaplar ayrı kaydedilir.
  Kısıtlı hesapların etkinlik snapshot'ı hem zamanı hem `seen_count` değerini
  içerir. Böylece aynı saniyedeki gerçek yeni etkinlik de kaybolmaz.
- İzin verilen hesabın sıradan kullanımı `restricted_peer_on_ip` kaçınma olayı
  oluşturmaz ve işlenmiş kümeyi yeniden açmaz. Kısıtlı hesabın yeni etkinliği,
  yeni bağlı hesap ve bağımsız credential-stuffing gibi riskler engellenmez.
- Üretim yolları: `controller/user_governance.go`,
  `model/suspicious_event.go`, `model/suspicious_event_deep.go`.
- Tam kullanıcı sırası `controller/suspicious_quick_action_regression_test.go`
  içinde gerçek `SuspiciousClusterQuickAction` çağrısıyla korunur:
  `TestQuickActionRemainingAccountDoesNotBecomeRestrictedPeerEvasion`,
  `TestQuickActionDoesNotHideNewLinkedAccounts`,
  `TestQuickActionDoesNotHideIndependentRiskOnAllowedAccount`.

### R6-27 — self-delete ve özgün hesap kimliği

- Soft-delete korunur. Bilinen ad `ArchivedUsername` alanında saklanır; unique
  aktif giriş alanı NULL yapılarak aynı adla tekrar kayıt mümkün kalır. Yeni
  self-delete `_del_<rastgele>` veya ID/zaman içeren başka bir ad üretmez.
- Admin okumaları `User.AfterFind` ile arşiv adını mevcut `username` alanında
  görür; özel arşiv alanı JSON'a eklenmez. Admin araması, mail logu, mail şablonu
  ve deep-risk okumaları bu kimliği korur.
- Migration idempotenttir. Geçmişte yalnız sonekli ad saklanmışsa aynen korunur;
  kesilmiş veya kaybolmuş özgün ad tahmin edilmez. NULL kabul etmeyen özel bir
  şema varsa operatör kontrollü geçiş yapmalıdır; hata gizlenmez.
- Üretim: `model/user.go`, `model/user_archive_identity.go`,
  `model/mail_campaign.go`, `model/mail_log.go`, `model/suspicious_event_deep.go`.
- `model/user_delete_archive_test.go`: özgün ad/tekrar kayıt, bilinen eski adın
  serbest bırakılması, idempotent migration ve mail/deep-risk projeksiyonları.

### R6-30 — detaydan yalnız bir kullanıcıya mail

- Detaydaki Mail Gönder aynı composer'ı açar; sabit alıcı görünür ve
  değiştirilemez. Alıcı seçimi, bulk arama ve test-to-me bu kipte yoktur.
- Mevcut `POST /api/user/mail/send`, şablonlar/username değişkeni/görsel ve
  kalıcı `MailCampaign` pipeline'ı kullanılır: `direct_user_id`,
  `Audience="direct"`. Yeni gönderim sistemi veya rota oluşturulmadı.
- Backend güncel etkin operatörü, `UserWrite` iznini ve kesin üst rolü denetler.
  Client hedef ID'sini değiştirerek eşit/yüksek role gönderemez. Kuyruktaki iş
  gönderimden önce operatör izni/durumu, hedef rolü ve promotional onayı yeniden
  kontrol eder; SMTP ancak bundan sonra başlatılır.
- Hedef disabled/suspended/banned/deleted olabilir. Bu istisna normal bulk,
  `user_ids` seçimi ve alıcı aramasına uygulanmaz; onlar bu hesapları dışlar.
  Direct ile bulk/test parametrelerinin karışımı reddedilir.
- Üretim: `controller/mail.go`, `model/mail_campaign.go`,
  `service/mail/mail.go`, `web/src/features/users/api.ts`,
  `web/src/features/users/components/mail-dialog.tsx`,
  `web/src/features/user-detail/index.tsx`.
- `controller/mail_test.go`: direct/bulk ayrımı, rol ve izin kontrolü, queued
  revocation/consent. Dispatch sınırı taklittir; gerçek DB alıcı çözümü ve
  `BuildMessage` çalışır. İzin iptali testi global authz durumunu ayrı süreçte
  izole eder. Gerçek alıcıya veya harici SMTP'ye mail gönderilmedi.
- React: `web/src/features/users/components/__tests__/mail-dialog-campaign.test.tsx`
  sabit payload'ı; `web/src/features/user-detail/__tests__/hard-delete.test.tsx`
  eksik write iznini, eşit/yüksek rolleri ve restricted/deleted hedefi korur.

### R6-31 — farklı hesap limiti ve kalıcı tek kullanım

- Oluşturma/düzenleme `max_uses` kabul eder: atlanırsa **1**, **5** ise beş
  farklı hesap, açık **0** ise sınırsız hesap. Her hesap aynı kodu yaşam boyu
  yalnız bir kez kullanabilir. Negatif/kesirli/int32 üstü limitler reddedilir.
- `RedemptionUsage` kalıcı unique `(redemption_id,user_id)` ledger'ıdır.
  `UsedCount`, claim CAS'i, ledger, bakiye/paket kredisi aynı transaction'dadır.
  Düzenleme/status değişimi ortak `lockForUpdate` yolunu kullanır; stale edit
  kullanım sayısını silmez veya dolmuş kodu yanlışlıkla tekrar açmaz.
- Silinen kod yeni kullanım kabul etmez. Son hak/aynı hesap/silme yarışları ve
  başarısız kredi rollback'i test edilir. SQLite WAL fixture'ı dosya DB'sinde
  dört bağlantı kullanır; kaybeden çağrı `SQLITE_BUSY` kaynaklı genel
  `ErrRedeemFailed` döndürebilir, fakat ikinci claim/kredi oluşmaz.
- Cüzdan/token/istek türleri, model-kısıtlı paketler ve mevcut audit yolları
  korunur. Mevcut reseller `UsedUserId != 0` iade bariyeri ilk kullanımdan sonra
  iadeyi kapalı tutar; reseller üretim koduna ek değişiklik gerekmedi.
- Migration eski bilinen redeemer'ı idempotent ledger'a taşır; bilinmeyen
  tarihsel kullanıcılar için kod kapalı kalır. Ledger'ı geçmiş temizliğiyle
  silmeyin. Tam sıralama entegrasyon belgesindedir.
- Üretim: `model/redemption.go`, `model/redemption_usage.go`, `model/errors.go`,
  `controller/redemption.go`, redemption-codes form/usage/list bileşenleri ve
  `web/src/lib/server-error-message.ts`.
- Backend: `model/redemption_distinct_test.go`, `model/redemption_test.go`,
  `controller/redemption_limits_test.go` ve mevcut reseller testleri.
- React: redemption form/drawer/usage testleri ile
  `web/src/lib/__tests__/redemption-errors.test.ts`; üç stable hata kodu çevrilen
  anahtara eşlenir. Limit hatası ham Zod/server metni olarak gösterilmez.

### R6-32 — referans ödülleri, isimler ve gerçek sayfalama

- Kart iki güncel ödülü, varsa davet edenin adını ve virgülle ayrılmış davetli
  adlarını gösterir. Ödüller boost açıkken display, kapalıyken real ayarlarından
  gelir; ödeme uyumluluğu onaysızsa sıfırdır. Mevcut `formatQuota` kullanılır.
- Önizleme iki satırdır. `ResizeObserver` gerçek taşmayı ölçer; kısa liste için
  gereksiz popup/istek yoktur. Sunucu önizlemeyi 20 adda kesmişse metin sığsa da
  kesilme işareti ve Daha fazla gör korunur; eksik isimler varmış gibi tam liste
  sunulmaz.
- Popup adları madde madde, 20'şer gerçek sunucu sayfasıyla gösterir. Loading,
  error/retry, boş liste/sayfa, önceki/sonraki, Escape/odak dönüşü ve hesap
  değişiminde eski listenin kapanması/cache ayrımı test edilir.
- Backend sahibi yalnız authenticated `c.GetInt("id")` değerinden alır;
  `id/user_id` sorgusu başka kullanıcının listesini açmaz. Etkin/erişilebilir
  hesaplar, SQL COUNT/LIMIT/OFFSET, `id ASC`, bounded preview kullanılır.
  Deleted/restricted adlar self-service yanıtlara taşınmaz.
- Backend: `controller/referral.go`, `model/referral.go`,
  `controller/referral_test.go`. UI: wallet API/types,
  `web/src/features/wallet/components/affiliate-rewards-card.tsx`,
  `web/src/features/wallet/components/referral-details.tsx`,
  `web/src/features/wallet/components/referral-invitees-dialog.tsx` ve
  `web/src/features/wallet/components/__tests__/referral-details.test.tsx`.
- Rotaların merkezi kaydı hâlâ gerekir. Mevcut `selfRoute` kökü `/api/user`
  olduğu için doğru kayıtlar **`/self/referrals` ve `/self/referrals/invitees`**
  içerir; frontend tam `/api/user/self/referrals*` adreslerini kullanır.

### R6-33 — referral bakiye satırındaki tek ayırıcı

- `web/src/features/user-detail/index.tsx` içindeki fazladan `Separator`
  kaldırıldı; komşu satırlarla ortak `divide-y` kaldı.
- `uses only the balance list divider above referral balance` regresyonu
  gerçek detay bileşeninde fazladan separator bulunmadığını doğrular.
- Detay işlevsel değişikliği yalnız mail/divider'dır. Başka ajanın arşiv popup'ı
  korunur; arşiv indirme işlevi bu teslimin sahipliği olarak sunulmaz.

## 2. Önce FAIL → sonra PASS kanıtı

Oturumdaki ilk başarısız sonuçlar son başarılı koşumla örtülmedi:

| Kapsam     | İlk gözlenen FAIL                                                                                                                                                       | Çözüm sonrası kanıt                                                                             |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| R6-17      | `TestQuickActionRemainingAccountDoesNotBecomeRestrictedPeerEvasion`: yalnız açık hesabın normal kullanımında `restricted_peer_on_ip` olayı oluştu (kayıt 2977073).      | Aynı tam sıra, aynı saniye kısıtlı etkinlik ve diğer iki risk regresyonu son Go koşusunda PASS. |
| R6-27      | İki ad-koruma testinde beklenen özgün ad yerine `_del_...` geldi (2976730).                                                                                             | Aynı testler, tekrar kayıt, migration ve projeksiyon testleri PASS.                             |
| R6-30      | Restricted/deleted direct gönderim “Select at least one user.” ile reddedildi; direct+bulk karışımı kabul edildi (2979920–21).                                          | Hedefli gönderim/karma audience/rol/izin/queued recheck testleri PASS.                          |
| R6-31      | Limit 5 ve 0 alt senaryolarında ikinci farklı hesap `redeem.code_used` aldı (2982378).                                                                                  | 1/5/0, duplicate, exhaustion, deleted, migration ve WAL yarışları PASS.                         |
| R6-31 i18n | Üç limit doğrulaması ham Zod metni, `REDEMPTION_INVALID_LIMIT` ise `null` verdi: 4 FAIL / 5 PASS (2993521–22).                                                          | Aynı iki dosya 9/9 PASS (2994529); son birleşik koşuda da PASS.                                 |
| R6-32      | Yeni controller testleri henüz olmayan `GetReferralSummary/GetReferralInvitees` sembolleri yüzünden derlenmedi (2986717). Bu, yeni özellik için başlangıç kırmızısıdır. | Gerçek backend sahiplik/ödül/sayfalama testleri ve 9 React referral testi PASS.                 |
| R6-33      | Minimal `-t 'uses only the balance'` koşusunda ek `role=separator` nedeniyle 1 FAIL (2981584).                                                                          | Aynı davranış son detay ve birleşik React koşusunda PASS.                                       |

Ek test/araç düzeltmeleri: referral testinin `$2.00` beklentisi mevcut gerçek
formatter'ın `$2` çıktısına göre düzeltildi; üretim para formatı değiştirilmedi.
Frontend format sonrası iki test-only tek satırlık dönüşün braces/lint hatası
giderildi; ardından test/typecheck/lint tekrar geçti. Belge kontrolünde yanlış
route parent varsayımı bulundu ve yalnız handoff'taki `/self` öneki düzeltildi.
Formatter ilk `..` içeren doc yolunu reddetti; mutlak yollarla tekrarlandı.
Bu araç/fixture kusurları üretim hatası onarımı veya canlı kabul gibi sunulmaz.

## 3. Son doğrulama komutları ve çıktıları

### Backend — `Z:\better-new-api\source`

```powershell
go test ./model ./controller ./service/mail -run '^Test.*(Redemp|Redeem|UserBalancePackage|Archived|SoftDeletedUsername|Mail|Referral|Reseller|Cluster|DeepRisk)|^TestDeleteUserPreserves|^TestQuickAction|^TestUnsubscribe|^TestMultiFactorRisk|^TestWave5Suspicious|^TestDeletedUserDetail|^TestAdminCan.*(DeletedUser|Archived)' -count=1 -timeout=120s
```

Sonuç: **PASS** — model **12.315 s**, controller **1.011 s**, service/mail
**0.172 s** (kayıt 3001862). Bu filtreli koşumdur, bütün Go deposunun testi değildir.

Mevcut SMTP/message/template testlerinin tamamı ayrıca çalıştırıldı:

```powershell
go test ./service/mail -count=1 -timeout=90s
```

Sonuç: **PASS, 0.102 s**. Bu paket sahte yerel SMTP/DNS fixture'ları kullanır;
gerçek harici alıcıya gönderim kanıtı değildir.

### React ve TypeScript — `Z:\better-new-api\source\web`

```powershell
bun run test src/features/redemption-codes src/features/users/components/__tests__/mail-dialog-campaign.test.tsx src/features/user-detail/__tests__/hard-delete.test.tsx src/features/wallet/components/__tests__/referral-details.test.tsx src/lib/__tests__/redemption-errors.test.ts src/lib/server-error-message.test.ts --maxWorkers=1 --testTimeout=20000
bun run typecheck
```

Sonuç: **8 dosya / 41 test PASS, 34.14 s** (3002308).
`typecheck` (`tsgo -b`) **PASS**.
Mevcut server-error/hard-delete davranışları da bu karma koşumda korunur.

Kapanış tekrarındaki bir ara sonuç da korunur: Go/typecheck/format kontrolleriyle
paralel React koşusunda **40/41 PASS, 1 FAIL; 111.42 s** (3001871). Mevcut bulk
campaign-resume testi `The message is being sent.` metnini bulamadı; yeni direct
test ve diğer 39 test geçti. Kaynak diff'i bu eski testin ilk 100 satırının
değişmediğini doğruladı. Hiçbir kod, fixture veya timeout değiştirmeden aşağıdaki
izole komut **2/2 PASS, 5.05 s** (3001983), ardından yukarıdaki birleşik komut
**41/41 PASS** verdi. Kesin kök neden kanıtlanmadı; yük/timing olasılığı kalıcı
onarım diye sunulmaz ve başarılı tekrar ara FAIL'i silmez.

```powershell
bun run test src/features/users/components/__tests__/mail-dialog-campaign.test.tsx --maxWorkers=1 --testTimeout=20000
```

### Değişen dosya kalite kapıları

Yerel yardımcılar yalnız `C:\Users\simse\AppData\Local\Temp\opencode`
dizinindedir; depoya veya ürünün runtime'ına eklenmedi. İncelenen kesin dosya
listeleri aşağıdadır. Başka makinede aynı listelere repo araçları uygulanabilir.

```powershell
# web/ içinden: yalnız aşağıdaki 23 frontend dosyası
bun "$env:LOCALAPPDATA\Temp\opencode\round6-accounts-format.mjs" --check
bun "$env:LOCALAPPDATA\Temp\opencode\round6-accounts-format.mjs" --lint
# source/ içinden: çeviri, belgeler ve sahip olunan dosyalar
bun "$env:LOCALAPPDATA\Temp\opencode\round6-accounts-keys.mjs" --verify
bun "$env:LOCALAPPDATA\Temp\opencode\round6-accounts-doc-check.mjs"
bun "$env:LOCALAPPDATA\Temp\opencode\round6-accounts-quality.mjs"
```

Üç handoff dosyasına `web/` içinden ayrıca doğrudan belge format kontrolü:

```powershell
bun x --no-install oxfmt -c .oxfmtrc.json --check Z:/better-new-api/source/docs/round6-accounts-integration.md Z:/better-new-api/source/docs/round6-accounts-translations.json Z:/better-new-api/source/docs/round6-accounts-verification.md
```

- 23 frontend dosyasında format: **0 fark**; korunan copyright başlıkları
  muhafaza edildi. Formatter yalnız bu manifestte çalıştı.
- Aynı dosyalarda oxlint: **0 error**, mevcut HTML mail preview'sinde tek
  `react(no-danger)` warning (`mail-dialog.tsx`); bu uyarı gizlenmedi.
- Çeviri doğrulaması: **8 dil × 23 anahtar**, JSON parse, dil/anahtar kümeleri,
  boş olmayan değerler, English source ve interpolation parity PASS.
- Belge kontrolü: **PASS** — iki Markdown, dört yerel bağlantı ve 48 kaynak
  referansı mevcut; fence/newline/whitespace/conflict ve JSON parse temiz.
  İki referral endpoint'i mevcut router parent'larıyla frontend adreslerine
  statik olarak eşleşir. Reseller kaynak referansındaki yazım hatası düzeltildi.
- Son manifest kontrolü: **24 Go + 23 frontend + 3 belge PASS** — `gofmt`
  farkı yok; sahip olunan dosyalarda working/index `git diff --check`, izlenmeyen
  dosyalar dahil newline/whitespace/conflict ve mevcut korunan başlıklar temiz.
- Üç handoff dosyasında doğrudan `oxfmt --check`: **PASS**.
- Bu kontroller merkezi bağlantıyı **uygulamazlar**; yalnız belgedeki yolları
  ve teslim dosyalarını kontrol ederler.

## 4. Kesin dosya kapsamı

Aşağıdakiler bu işin değişen dosya doğrulama manifestidir. Paylaşılan dosyalarda
başka ajanların eşzamanlı katkıları geri alınmadı. İzlenmeyen yeni dosyalar da
whitespace/format ve test kapsamına dahildir.

### Go — 24 dosya

```text
controller/mail.go
controller/mail_test.go
controller/redemption.go
controller/redemption_limits_test.go
controller/referral.go
controller/referral_test.go
controller/suspicious_quick_action_regression_test.go
controller/user_governance.go
model/errors.go
model/mail_campaign.go
model/mail_log.go
model/redemption.go
model/redemption_test.go
model/redemption_distinct_test.go
model/redemption_usage.go
model/referral.go
model/suspicious_event.go
model/suspicious_event_deep.go
model/user.go
model/user_archive_identity.go
model/user_delete_archive_test.go
model/reseller_balance_test.go
model/reseller_database_integration_test.go
service/mail/mail.go
```

Reseller testlerindeki değişiklik mevcut fixture'lara yeni ledger tablosunu
ekler; `model/reseller_balance.go` üretim mantığı değiştirilmedi.

### Frontend — 23 dosya

```text
web/src/features/redemption-codes/types.ts
web/src/features/redemption-codes/lib/index.ts
web/src/features/redemption-codes/lib/redemption-form.ts
web/src/features/redemption-codes/lib/__tests__/redemption-form.test.ts
web/src/features/redemption-codes/components/redemption-usage.tsx
web/src/features/redemption-codes/components/redemptions-columns.tsx
web/src/features/redemption-codes/components/redemptions-mobile-list.tsx
web/src/features/redemption-codes/components/redemptions-mutate-drawer.tsx
web/src/features/redemption-codes/components/__tests__/redemption-usage.test.tsx
web/src/features/redemption-codes/components/__tests__/redemptions-mutate-drawer.test.tsx
web/src/features/users/api.ts
web/src/features/users/components/mail-dialog.tsx
web/src/features/users/components/__tests__/mail-dialog-campaign.test.tsx
web/src/features/user-detail/index.tsx
web/src/features/user-detail/__tests__/hard-delete.test.tsx
web/src/features/wallet/api.ts
web/src/features/wallet/types.ts
web/src/features/wallet/components/affiliate-rewards-card.tsx
web/src/features/wallet/components/referral-details.tsx
web/src/features/wallet/components/referral-invitees-dialog.tsx
web/src/features/wallet/components/__tests__/referral-details.test.tsx
web/src/lib/server-error-message.ts
web/src/lib/__tests__/redemption-errors.test.ts
```

### Handoff — 3 dosya

- `docs/round6-accounts-integration.md`
- `docs/round6-accounts-translations.json`
- `docs/round6-accounts-verification.md`

`web/src/features/wallet/index.tsx` ve ödeme dosyaları başka ajanın kapsamıdır;
bu manifestte formatlanmadı veya kendi işlevimiz olarak sahiplenilmedi.
User-detail arşiv indirme/popup dosyaları da diğer ajana aittir.

## 5. Ana ajan için kalan entegrasyon ve gerçek ortam sınırları

1. Entegrasyon belgesindeki normal/fast SQLite/fast MySQL-PostgreSQL **üç başarılı
   migration çıkışına** şema ve iki data migration'ını bağlayın. Hatalar startup'a
   yayılmalı; unique ledger index'i ve nullable username doğrulanmalı. Yedek/tek
   migrator kullanın, eski ve yeni sürümü geçiş sırasında birlikte yazdırmayın.
2. Mevcut authenticated `selfRoute` içinde iki **`/self/referrals*`** kaydını
   ekleyin; yeni public veya admin owner-ID rotası açmayın.
3. JSON paketini sekiz dilin `translation` nesnesine dar merge edin; diğer
   çevirileri ezmeyin. Üç stable redemption hata anahtarını `static-keys.ts`
   içine kaydedin; locale sync/missing/placeholder kontrolünü yeniden yapın.
4. Birleştirmeden sonra genel build/full-suite ve uçtan uca kabul ana ajandadır.

Bu ajan `model/main.go`, `router/api-router.go`, genel locale JSON,
`web/src/i18n/static-keys.ts` veya merkezi audit dosyalarını düzenlemedi.
Commit/push, ek subagent, compose/privileged/host-network/root değişikliği yok.

**Doğrulanmayanlar:** bu değişikliğin MySQL/PostgreSQL runtime migration ve
yarışları, en eski desteklenen DB sürümleri, çok instance/production yükü,
gerçek browser/screenshot, canlı deployment ve gerçek SMTP teslimi. SQL/GORM
yollarının ortak dialect/`lockForUpdate` sözleşmesini kullanması bu çalışma
zamanı kanıtlarının yerine geçmez. Tarihsel kayıp isim veya bilinmeyen redeemer
uydurulmadı. Odaklı PASS sonuçları tüm Round 6 kabulü diye sunulmaz.
