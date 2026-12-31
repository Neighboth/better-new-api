# Round 6 — hesaplar: zorunlu merkezi bağlantılar

> **31 Aralık 2026 merkezi entegrasyon notu:** Ortak router, normal/hızlı
> migration ve sekiz locale/static-key birleştirmesi ana çalışma ağacında
> tamamlandı. Aşağıdaki ajan teslimine ait “ekleyin”, “ana oturumda kaldı” ve
> geçici derleme/typecheck engeli kayıtları teslim anının tarihsel kaydıdır;
> güncel açık iş listesi değildir. Son doğrulama ve gerçek erişim sınırları için
> [Round 6 kabul kaydı](ROUND6-ACCEPTANCE-2026-12-30.md) esas alınır.
> Yerel fixture sonucu canlı sağlayıcı veya production kabulü sayılmaz.

**Merkezi sonuç:** Hesap/redemption/referral şemaları normal ve hızlı startup'a,
`migrateStoredAccountAndModelData()` üç başarılı çıkışa, iki referral route'u
mevcut self grubuna bağlandı. SQLite restart/idempotency ve bozuk ledger'da
başlangıcı durdurma kabulü yapıldı. Hedefli mail, redemption 1/5/0 ve referral
sayfalama yerel arayüz kabulü tamamlandı; SMTP gönderimi ve MySQL/PostgreSQL
runtime kabulü yapılmadı.

Kapsam: **R6-17, R6-27, R6-30, R6-31, R6-32, R6-33**; görev 155.
Bu belge ana ajanın uygulayacağı bağlantıları tarif eder. Bu çalışma içinde
`model/main.go`, `router/api-router.go`, genel locale/statik anahtar dosyaları ve
merkezi audit **düzenlenmedi**. Kod/test sonuçları ve sahip olunan dosyalar:
[round6-accounts-verification.md](round6-accounts-verification.md).

## 1. Migration: üç başarılı çıkış yolunu da bağlayın

`model/main.go` içindeki normal `migrateDB()` ile `migrateDBFast()` fonksiyonunun
SQLite ve MySQL/PostgreSQL kolları ayrı başarılı çıkışlara sahiptir. Sadece
`migrateNewColumns()` içine eklemek yeterli değildir: bu yardımcı hataları
yutuyor ve fast MySQL/PostgreSQL kolu şu anda onu çağırmıyor.

### Şema kayıtları

Normal `migrateDB()` içindeki `DB.AutoMigrate(...)` listesine:

```go
// &Redemption{} satırının hemen ardından:
&RedemptionUsage{},
// Aynı hata kontrolü yapılan AutoMigrate listesinde:
&SuspiciousClusterAction{},
```

`migrateDBFast()` içindeki `migrations` listesine:

```go
{&RedemptionUsage{}, "RedemptionUsage"},
{&SuspiciousClusterAction{}, "SuspiciousClusterAction"},
{&MailCampaign{}, "MailCampaign"},
{&UserBalancePackage{}, "UserBalancePackage"},
```

`User`, `Redemption` zaten iki listede; `MailCampaign` ve `UserBalancePackage`
normal listede zaten var. Son ikisinin fast listesine alınması, doğrudan mailin
mevcut kalıcı kampanya tablosunu ve kısıtlı kodun mevcut bakiye paketini fast
başlangıçta da hazır tutar. Bunlar için ayrı/yeni bir gönderim veya bakiye
sistemi kurulmaz.

Fast SQLite döngüsünde `DB.AutoMigrate(m.model)` hatasını yalnız loglayıp devam
etmeyin. Mevcut hata dalı şu şekilde hata döndürmeli:

```go
if err := DB.AutoMigrate(m.model); err != nil {
    return fmt.Errorf("failed to migrate %s: %w", m.name, err)
}
```

### Veri geçişleri ve kesin çağrı yerleri

`model/main.go` içine, mevcut model paketinde aşağıdaki yardımcı eklenebilir:

```go
func migrateAccountManagementData() error {
    if err := MigrateArchivedUsernames(DB); err != nil {
        return fmt.Errorf("migrate archived usernames: %w", err)
    }
    if err := MigrateRedemptionUsages(DB); err != nil {
        return fmt.Errorf("migrate redemption usages: %w", err)
    }
    return nil
}
```

Çağrı sırası **ilgili bütün AutoMigrate işlemleri tamamlandıktan sonra, istek
kabulünden önce** olmalı:

1. `migrateDB()`: sondaki `migrateNewColumns()` sonrasında `return nil` yerine
   `return migrateAccountManagementData()`.
2. `migrateDBFast()` SQLite kolu: sıralı migration döngüsü ve
   `migrateNewColumns()` sonrasında `return nil` yerine
   `return migrateAccountManagementData()`.
3. `migrateDBFast()` MySQL/PostgreSQL kolu: `wg.Wait()` ve `errChan` kontrolü,
   auth-version/external-identity ve subscription migration'ları sonrasında;
   `common.SysLog("database migrated")` öncesinde:

   ```go
   if err := migrateAccountManagementData(); err != nil {
       return err
   }
   ```

Bu iki fonksiyonun hata döndürmesi startup'a yayılmalı; hata varken uygulama
servis vermemeli. Veritabanı yedeği ve tek migrator/maintenance penceresi kullanın;
eski ve yeni sürümü migration sırasında aynı DB'ye eşzamanlı yazdırmayın.

### Şema ve tarihsel veri sözleşmesi

- `User.ArchivedUsername` (`archived_username`, TEXT) eklenir. Unique aktif giriş
  sütunu `username` **NULL kabul etmeli**; modelde `not null` yoktur. Standart
  şemadaki nullable/unique sözleşmesini koruyun. SQLite'a kör `ALTER COLUMN`
  eklemeyin. Elle özelleştirilmiş NOT NULL şema varsa önce desteklenen kontrollü
  şema geçişi gerekir; NULL yazma hatası bastırılmamalı.
- `MigrateArchivedUsernames(DB)` yalnız soft-deleted ve `username IS NOT NULL`
  kayıtları işler: bilinen adı `archived_username` içinde saklar, aktif giriş
  adını NULL yapar. Var olan arşiv adını ezmez; iki kez çalıştırılabilir.
  Eski `_del_...` adı özgün ad diye tahmin edilip kesilmez; yalnız gerçekten
  saklanan tarihsel değer korunur. Yeni self-delete hiçbir suffix üretmez.
  `User.AfterFind` admin okumalarında arşiv adını mevcut `username` API alanına
  yansıtır; `archived_username` JSON'da yayımlanmaz.
- `Redemption.MaxUses` (`max_uses`, varsayılan 1) ve `UsedCount`
  (`used_count`, kalıcı int64 sayaç, varsayılan 0) eklenir. Açık `0` sınırsızdır;
  `nil`/eski istemci varsayılan 1'dir. `used_user_id` son kullanan olarak kalır.
- `redemption_usages` üzerinde kalıcı unique `idx_redemption_user`
  **(redemption_id, user_id)** zorunludur. Kullanım geçmişini temizlerken bu
  ledger'ı silmeyin; hesap/kodun soft-delete edilmesi hakkı geri açmaz.
- `MigrateRedemptionUsages(DB)` iki redemption tablosundan sonra çalışır. NULL
  limitleri 1 yapar; kullanılmış kodun bilinen eski redeemer'ını unique ledger'a
  idempotent taşır ve sayacı en az 1'e getirir. Redeemer bilinmiyorsa kod kapalı
  tutulur; kişi/ad/kullanım geçmişi uydurulmaz. Genişletilen limite rağmen eski
  bilinen kullanıcının ikinci kullanımı açılmaz.
- `SuspiciousClusterAction`: `allowed_user_id`, `restricted_user_ids` ve
  `restricted_activity` sütunları eklenir. Son ikisi TEXT'tir; snapshot hem
  zaman hem `seen_count` içerir. Mevcut karar kayıtları silinmez. Hızlı İşlem'de
  izin verilen hesabın olağan etkinliği yeni askı ihlali sayılmaz; restricted
  hesap, yeni bağlı hesap ve bağımsız açık risk sinyalleri görünür kalır.

## 2. Referral rotaları: yalnız oturum sahibinin verisi

`router/api-router.go` içinde `middleware.UserAuth()` kullanan mevcut
`selfRoute` bloğuna ekleyin. Dikkat: `selfRoute := userRoute.Group("/")`
olduğundan grubun kökü `/api/user`'dır, `/api/user/self` değildir; aşağıdaki
rota dizelerinde `/self` öneki gereklidir:

```go
selfRoute.GET("/self/referrals", middleware.DisableCache(), controller.GetReferralSummary)
selfRoute.GET("/self/referrals/invitees", middleware.DisableCache(), controller.GetReferralInvitees)
```

Tam adresler:

- `GET /api/user/self/referrals`
- `GET /api/user/self/referrals/invitees?p=1&page_size=20`

İstemciden owner ID alınmaz. Controller yalnız doğrulanmış `c.GetInt("id")`
değerini kullanır; `user_id`/`id` sorguları sahipliği değiştirmez. Sayfa 1..1000000,
boyut 1..100; gerçek SQL COUNT/LIMIT/OFFSET ve `id ASC` kullanılır. Summary en
fazla 20 isim taşır. İki yanıtta da yalnız etkin ve soft-delete edilmemiş hesap
adları vardır; restricted/deleted isimler bu self-service API'lerine taşınmaz.

Örnek veri alanları:

```json
{
  "inviter_username": "inviter-name-or-null",
  "inviter_reward": 1000000,
  "invitee_reward": 500000,
  "invitees_preview": ["first-name", "second-name"],
  "invitees_total": 2
}
```

Bu örnekteki sayılar birim gösterim örneğidir, sabit ödül değildir. Gerçek tutar
mevcut referral ayarlarından gelir: boost açıkken gösterim ödülleri, kapalıyken
gerçek ödüller; ödeme uyumluluğu onaylanmamışsa sıfır. UI mevcut `formatQuota`
para/birim gösterimini kullanır. Liste yanıtı `{items: string[], total, page,
page_size}` biçimindedir ve her iki yanıt mevcut `success/data` zarfındadır.

## 3. Hedefli mail: yeni rota yok

Mevcut `POST /api/user/mail/send` ve `authz.UserWrite` middleware'i korunur.
Mevcut composer, şablon/username değişkeni, görsel ve kalıcı kampanya pipeline'ı
kullanılır. Kullanıcı detayının gönderimi şu alanları kullanır:

```json
{
  "subject": "Account notice",
  "content": "Hello {{username}}",
  "is_html": false,
  "promotional": false,
  "all_users": false,
  "user_ids": [],
  "direct_user_id": 42,
  "test": false
}
```

`direct_user_id` yalnız sabit hedefi seçer; herhangi bir alıcı yetkisi vermez.
Controller ve queued worker güncel etkin operatör, `UserWrite` ve kesin üst rol
kontrolünü uygular. Hedef deleted/disabled/suspended/banned olabilir; adresi ve
promotional onayı yine gerekir. Worker SMTP bağlantısını ancak bu kontrollerden
sonra açar. `all_users`, normal `user_ids`, arama ve audience sayımları restricted
ve deleted hesapları **hariç tutmaya devam eder**. Direct alanıyla bulk/test
alanlarının karışımı reddedilir. `MailCampaign.Audience="direct"` mevcut VARCHAR
alanını kullanır; yeni DB enum'u veya yeni gönderim tablosu gerekmez.

## 4. Sekiz dil ve merkezi hata anahtarları

[round6-accounts-translations.json](round6-accounts-translations.json),
`en/tr/zh/zh-TW/fr/ru/ja/vi → anahtar → çeviri` biçimindedir. Her dildeki nesneyi
ilgili `web/src/i18n/locales/<dil>.json` dosyasının **translation** nesnesine
birleştirin; nesnenin tamamını veya başka ajan çevirilerini ezmeyin. Ortak mevcut
anahtarlar (`Retry`, `Unlimited` gibi) varsa merkezi tutarlı karşılığı koruyun.

`web/src/lib/server-error-message.ts` zaten şu stable kodları çözümler:

| Kod                        | İngilizce çeviri anahtarı                                            |
| -------------------------- | -------------------------------------------------------------------- |
| `REDEEM_LIMIT_REACHED`     | `Redemption code usage limit reached`                                |
| `REDEEM_ALREADY_USED`      | `You have already used this redemption code`                         |
| `REDEMPTION_INVALID_LIMIT` | `Distinct-account limit must be an integer between 0 and 2147483647` |

Bu üç anahtarı `web/src/i18n/static-keys.ts` içindeki mevcut statik kayıt
biçimine de ekleyin/varsa koruyun; stable kod eşleme tabloları literal `t()`
taramasında kaybolmamalı. Diğer yeni UI anahtarları literal `t('...')` çağrısıdır.
Birleştirme sonrası sekiz dil sync/missing/placeholder kontrolü ve affected
testleri yeniden çalıştırın.

## 5. Merkezi kabul / gerçek ortam sınırları

- Bu belgeyi yazmak migration/route/locale entegrasyonunun yapıldığı anlamına
  gelmez. Bu üç merkezi bağlantı uygulanmadan deploy etmeyin.
- SQLite yerel testleri ve WAL yarışları geçer. MySQL/PostgreSQL runtime,
  üretim migration süresi/locking, çok instance ve gerçek browser/screenshot
  kabulü bu ajan tarafından doğrulanmadı; ana ajan ayrıca yürütmeli.
- Gerçek SMTP gönderimi yapılmadı; testte dispatch sınırı taklit edilip gerçek
  recipient çözümü ve `BuildMessage` doğrulandı. Kabul için gerçek kullanıcıya
  mail atmayın; yetkili test transport'u veya onaylı test alıcısı kullanın.
- Genel build/full-suite/commit/push ana ajanda. Bu çalışma commit/push yapmaz,
  compose/privileged/host-network/root değişikliği içermez. Arşiv popup'ı başka
  ajana ait; user-detail alanındaki mail/divider dışı değişiklikleri koruyun.
