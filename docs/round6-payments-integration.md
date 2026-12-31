# R6-24 / R6-26 — ödeme ve model bağışı entegrasyon teslimi

> **Round 7 düzeltmesi:** Bu dosyadaki CryptoNow kimliği bulunamadı/kapalı
> bilgileri tarihsel durumdur. Doğru `cryptnow.io` v2 sözleşmesi araştırılıp
> invoice ve imzalı response/webhook uygulandı. Güncel kapsam, sandbox matrisi
> ve canlı merchant sınırı için [Round 7 raporuna](ROUND7-REPAIRS.md) bakın.

> **31 Aralık 2026 merkezi entegrasyon notu:** Ortak router, normal/hızlı
> migration ve sekiz locale/static-key birleştirmesi ana çalışma ağacında
> tamamlandı. Aşağıdaki ajan teslimine ait “ekleyin”, “ana oturumda kaldı” ve
> geçici derleme/typecheck engeli kayıtları teslim anının tarihsel kaydıdır;
> güncel açık iş listesi değildir. Son doğrulama ve gerçek erişim sınırları için
> [Round 6 kabul kaydı](ROUND6-ACCEPTANCE-2026-12-30.md) esas alınır.
> Yerel fixture sonucu canlı sağlayıcı veya production kabulü sayılmaz.

30–31 Aralık 2026. PayGate.to, NOWPayments ve ePayVista için backend, yönetim/cüzdan UI'si ve gerçek model bağışı formu/ayrıntısı bağlandı. CryptoNow doğrulanamadığı için kapalıdır. EPay, Stripe, admin onaylı kripto ve aşağıdaki dokuz hosted yöntem de amaç/model bağlı bağış akışına eklendi. Model formu save/load, banner/popup, minimum ve ödeme recovery akışları yerel fixture ile tarayıcıda doğrulandı; sekiz ortak locale birleştirildi. **Gerçek merchant/sandbox interoperability ve sağlayıcının imzaladığı olumlu callback kabulü yapılmadı.**

## 1. Resmi kaynaklar ve destek matrisi

| Sağlayıcı | Resmi kaynak / kimlik | Uygulanan yöntem | Sandbox / erişim sınırı |
| --- | --- | --- | --- |
| PayGate.to | [Gateway API](https://paygate.to/docs/payment-gateway-api/index.html), [callback public key](https://paygate.to/docs/paygate_callback_public.pem). Belgenin canonical adresi güncel withoutkyc.to markasına işaret eder. | Provision edilmiş dedicated API, merchant-owned checkout, RSA doğrulanan GET callback, Polygon USDC mutabakatı. | Resmi sandbox doğrulanmadı; UI toggle'ı yok, sunucu da sandbox'ı reddeder. Dedicated merchant API/checkout erişimi sağlanmadı. |
| NOWPayments | [Güncel resmi Postman](https://documenter.getpostman.com/view/7907941/2s93JusNJt), [resmi sandbox collection](https://documenter.getpostman.com/view/7907941/T1LSCRHC). | `x-api-key`, `/payment`, sitedeki kripto popup'ı, IPN HMAC-SHA512. | Ayrı root, API key ve IPN secret. Resmi sandbox uyarısı: 2025'ten beri aktif bakım/production senkronizasyonu yok. Merchant credentials yok. |
| ePayVista | [Resmi site bağlantı haritası](https://epayvista.com/llms.txt), [API sayfası](https://epayvista.com/api), [ayrıntılı API ve sandbox](https://pay.epayvista.com/sandbox). Legacy ePay ile aynı sağlayıcı değildir. | `API-Key`, decimal-string USD, referanslı checkout, raw-body HMAC-SHA256 callback. | `/sandbox` altında testnet, ayrı API key/callback secret; merchant portalında callback kaydı gerekir. Hesap açılmadı, anahtar alınmadı. |
| CryptoNow | İstenen merchant gateway kimliği ve resmi protokol doğrulanamadı. | Sağlayıcı kaydı yalnız kapalı bilgilendirme olarak gösterilir; ödeme oluşturulmaz. | Sandbox, merchant API/auth ve imza sözleşmesi eksik. Benzer isimli başka servis ikame edilmedi. |

### PayGate.to sözleşmesi

- Ortak emekliye ayrılmış `api.paygate.to`, `api.paygate.sbs`, `checkout.paygate.to` kullanılmaz. Yönetici provision edilmiş HTTPS dedicated API origin'ini, kendi checkout origin'ini, Polygon payout adresini ve provider ID'yi girer. Belgede olmayan Bearer/API-key şeması eklenmedi.
- `GET /control/provider-status/`: seçilen provider `active` ve minimum para birimi `USD` olmalıdır. Canlı minimum yerel sınırla birleştirilir; tek bir evrensel sağlayıcı minimumu varsayılmaz.
- `GET /control/wallet.php?address=…&callback=…`: callback'e yerel `order_id` eklenir; dönen `callback_url` birebir ve `polygon_address_in` EVM adresi olarak doğrulanır. Şifreli `address_in`, merchant checkout'un `/process-payment.php` adresine `address`, `amount`, `provider`, `email`, `currency=USD` ile taşınır. Payout adresi doğrudan checkout'a verilmez.
- `GET` callback: `X-PayGate-Key-Id: v1` ve `X-PayGate-Signature` (base64 RSA-2048/SHA-256, PKCS#1 v1.5). İmzalanan veri kayıtlı callback origin/path + **dokunulmamış** `RawQuery`'dir; request Host, yeniden sıralanmış query veya yeniden encoding kullanılmaz. Tekrarlı query anahtarları reddedilir.
- İmzadan sonra order/provider/environment, `coin=polygon_usdc`, immutable `address_in`, işlem hash'i ve pozitif `value_coin` eşleştirilir. Hash global receipt anahtarıdır; aynı işlem başka siparişte de kullanılamaz. Bilinmeyen signing-key ID fail-closed; key rotation kontrollü kod/public-key güncellemesi gerektirir.
- Bu sözleşmede doğrulanmış refund/cancel/expiry olayı veya callback timestamp penceresi bulunmadığından otomatik olay/timer uydurulmadı. Açık sipariş merchant reconciliation gerektirebilir.

### NOWPayments sözleşmesi

- Production root `https://api.nowpayments.io/v1`; sandbox root `https://api-sandbox.nowpayments.io/v1`. Kullanıcı tarafından değiştirilemez; profil bazlı `x-api-key` ve ayrı IPN secret kullanılır.
- `GET /currencies` ve `/merchant/coins`: seçilen `pay_currency` ikisinde de bulunmalıdır. `GET /min-amount` seçilen pay/outcome çifti, `fiat_equivalent=usd`, `is_fixed_rate=true`, `is_fee_paid_by_user=false` ile güncel USD minimumunu verir.
- `POST /payment`: exact `price_amount`, `price_currency=usd`, seçilen `pay_currency`, yerel `order_id`, purpose açıklaması ve `ipn_callback_url`. Dönüşte order, quote, fiyat/ödeme para birimleri, pozitif `pay_amount`, provider payment ID ve adres doğrulanıp kalıcılaştırılır. Sandbox'ta yalnız belgelenen `case`: `success`, `common`, `failed`, `partially_paid`.
- Hosted invoice yerine mevcut `CryptoPaymentDialog` kullanılır: immutable ödeme miktarı/adres/network ve gerekiyorsa `payin_extra_id` gösterilir. Manuel TxID gönderimi veya `CryptoDeposit` onayı bu moda dahil değildir.
- `x-nowpayments-sig`: resmi JavaScript `sortObject` + `JSON.stringify` sonucuna lowercase-hex HMAC-SHA512. İç içe objeler, integer-index/UTF-16 key sırası ve resmi algoritmanın array→object davranışı fixture'larla korunur. IEEE754 yalnız imza serialization uyumundadır; para muhasebesinde float kullanılmaz.
- Callback payment/order ID, quote, `pay_amount`, `price_currency`, `pay_currency`, `outcome_currency`, adres ve memo'yu eşleştirir; `parent_payment_id` taşıyan child/repeated deposit ayrı reconciliation gerektirdiği için reddedilir.
- `waiting`, `confirming`, `confirmed`, `sending`, `partially_paid` settlement değildir. **Yalnız `finished`** kesin fon sayılır; `actually_paid / pay_amount × quoted USD` sekiz ondalıkta aşağı kesilir. `failed`/`expired` kredi açmaz; `refunded` review durumuna geçirir.
- Resmi belge expiry sonrasında yeni IPN gönderilmediğini belirtir. İmzalı expiry bildirimi gelmezse yerel siparişin kendiliğinden kapandığı varsayılmaz; sağlayıcı panelinde/manual reconciliation gerekir. IPN yeniden gönderimleri ve replay kalıcı monoton muhasebeyle karşılanır; belgelenmeyen timestamp şartı eklenmedi.

### ePayVista sözleşmesi

- Production root `https://pay.epayvista.com`; sandbox root `https://pay.epayvista.com/sandbox`. `API-Key` header'ı kullanılır; API key ile `callback_secret` birbirinin yerine geçmez.
- `GET /api/rails`: seçilen `blockchainCode`/`currencyCode` için canlı `minOrderUsd` okunur. Belgelenen production rails Base/Polygon USDC, Polygon USDT, Ethereum USDC/PYUSD; belgede nominal minimum Base/Polygon $5, Ethereum $20 ve ek canlı gas-economics denetimidir. Bunlar sabit kod minimumu değil, API sorgusuyla denetlenir.
- `POST /api/v1/payment`: `customerID=yerel order UUID`, decimal-string `amountInUSD`, müşteri e-postası, rail ve return/cancel URL. Account-scoped `Idempotency-Key` yerel order UUID'sidir; resmi saklama süresi 24 saattir. Otomatik creation retry yine yapılmaz.
- Dönüşte UUID-v4 `reference_id`, yalnız HTTPS `pay.epayvista.com` checkout'u, referansın URL'de bulunması ve sandbox path ayrımı doğrulanır. Return/cancel URL yalnız navigasyondur; `/console/topup` dönüşü bağışı wallet top-up'a dönüştürmez.
- Merchant portalında her ortam için `https://<merchant-host>/api/payments/webhook/epayvista/<environment>` kaydedilmelidir. Host mağazaya ait, public HTTPS:443 olmalıdır; kod portal ayarını kendiliğinden değiştirmez.
- `X-EPV-Signature`: ham request byte'larına ayrı callback secret ile lowercase-hex HMAC-SHA256. Parse/reserialize edilmiş gövde imzalanmaz. Referans ve `amount_requested_usd` quote'a bağlanır; `CLOSED` için nominal `amount_in_usd` de eşleşir.
- `CLOSED` kesin, `UNDERPAID` bekleyen, `EXPIRED` kapanan durumdur. Hesaba yazılabilecek tutar `amount_received_usd + card_fee_absorbed_usd` üzerinden hesaplanır; istenen nominal tutar ödeme kanıtı değildir. Belgelenen buyer rail-switching desteklenir; bildirilen network/token/`blockchain_code` geçerli olmalıdır.
- Sandbox Base Sepolia, Polygon Amoy, Ethereum Sepolia USDC; Base/Ethereum `TUSDC` destekler, Polygon `TUSDC` desteklemez. API minimumu sıfır olsa da yerel pozitif minimum uygulanır; gerçek kredi/bağış muhasebesi oluşmaz.
- Opt-in `UNDERPAID_RELEASED` açılmadı ve reddedilir. Belgede webhook timestamp/replay penceresi veya refund event doğrulanmadı; otomatik reversal uydurulmadı. Replay/refund/excess reconciliation sınırları aşağıdadır.

### CryptoNow araştırması ve eksik bilgiler

`https://cryptonow.net` → `https://www.cryptonow.net/` ve consumer site incelendi: Cryptonow GmbH/Viyana kimliği, yatırım/hediye kartı ürünleri görüldü; istenen merchant gateway bağlantısı kanıtlanmadı. `https://cryptonow.com` TLS principal hatası verdi; TLS kontrolü kapatılmadı. `cryptonow.io` / `cryptonow.to` DNS çözülemedi. Websearch `CryptoNow merchant payment gateway API documentation webhook` araç hatası verdi.

Devam için yetkili resmi merchant URL/tüzel kimlik, API root, auth, create/invoice, minimum/currency, callback signature/key/canonicalization, order/reference, retry/idempotency ve sandbox belgeleri gerekir. Bu bilgiler olmadan etkinleştirme sunucuda da reddedilir.

### Mevcut cüzdan sağlayıcılarıyla bağış köprüsü

Yeni istekle birlikte mevcut cüzdan yöntemleri de bağışa bağlanmıştır. Yeni sağlayıcı sözleşmeleri değiştirilmeden, legacy sipariş tablolarına amaç/model bağlamı eklenir; bağışlar ayrı `PaymentOrder` muhasebe kaydıyla izlenir.

| Legacy yöntem | Bağış kimliği | Güvenlik / muhasebe |
| --- | --- | --- |
| EPay / mevcut EPay yöntemleri | `epay:<pay_method_type>` | Mevcut imzalı `GET/POST /api/user/epay/notify` callback'i doğrular. `TopUp.Purpose=model_donation` ise `RechargeEpayDonation` çalışır; callback tutarı siparişteki yerel fiat tutarıyla birebir eşleşir, cüzdan kotası eklenmez. |
| Stripe Checkout | `stripe` | Mevcut `Stripe-Signature` doğrulaması ve `/api/stripe/webhook` kullanılır. Bağış oturumu `price_data` ile exact USD cent tutarı oluşturur; `RechargeStripeDonation` event `amount_total`/currency değerini doğrular, kota eklemez. `sk_test` anahtarı sandbox ortamı sayılır; sandbox bağışının `accounted_usd` değeri sıfırdır. |
| Mevcut kripto cüzdanları | `crypto` | Yeni provider callback'i yoktur; mevcut adres/TxID popup UX'i korunur. Kullanıcı TxID gönderir, admin mevcut ekrandan onaylar. Bağış kaydı `CryptoDeposit.Purpose=model_donation` ile ayrılır; onayda `PaymentOrder` paid olur, **TopUp veya cüzdan kotası oluşturulmaz**. Bu, otomatik zincir doğrulaması değil, admin onaylı inceleme akışıdır. |

EPay bağış tutarı, kullanıcı grubu/indirimi uygulanmadan `amount_usd × operation_setting.Price` ile yerel fiat tutarına çevrilir. EPay protokolünde para birimi alanı olmadığından callback tutarı bu beklenen yerel tutarla karşılaştırılır; USD muhasebesi değişmez. EPay için ayrı sandbox profili yoktur; yapılandırılan mevcut gateway production kabul edilir.

Ana oturumun son entegrasyonunda dokuz hosted yöntem de bağlandı:

| Yöntem | Bağış yolu ve yerel muhasebe sınırı |
| --- | --- |
| Shopier | İmzalı checkout POST alanları hazırlanır. Mevcut callback imzası tahsil edilen tutarı kapsamadığından sipariş `review_required` kalır; otomatik bağış onayı verilmez. |
| PayTR | Alfanümerik `D6` referansı, merchant binding, kesin TRY kuruş tutarı ve imzalı callback doğrulanır. Yapılandırılmış test modu sandbox olarak ayrılır. |
| PayPal | Oluşturulan order kimliği bağlanır; sunucunun doğruladığı capture sonucu kesin tutar/para birimi ile eşleştirilir. Mevcut live/sandbox ayarı kullanılır. |
| iyzico | Checkout token bağı ve sunucudan alınan ödeme sonucu doğrulanır; TRY tutarı, ödeme kimliği ve currency eşleştirilir. Resmi sandbox API tabanı ayrı ortam sayılır. |
| Shopify | Merchant store bağlamı, sipariş referansı, doğrulanan callback ve exact USD tutarı bağış kaydına gider. Ayrı sandbox desteği varsayılmaz. |
| Creem | Yapılandırılmış USD ürünleri `creem:<ürün SHA-256 öneki>` kimliğiyle, sabit ve tam cent tutarında sunulur; ürün binding ve test modu korunur. |
| Waffo | Merchant/ref binding, yapılandırılmış para birimi ve doğrulanan olay tutarı eşleştirilir; USD dışı dönüşümde `WaffoUnitPrice`, mevcut sandbox ayarı kullanılır. |
| Waffo Pancake | Store/buyer binding ile checkout session oluşturulur. SDK'nın tek ve dolu `#token=...` fragment'i için dar URL istisnası vardır; ikinci/boş fragment reddedilir. Ayrı sandbox uydurulmaz. |
| Direct Link | Yapılandırılmış URL açılır; `direct_link` ve `direct:<slug>` birbirinden ve EPay'den ayrıdır. Tıklama/redirect ödeme kanıtı sayılmaz, sipariş `review_required` kalır. |

Hosted bağışlar `PaymentOrder` + `PaymentReceipt` kullanır; `TopUp` veya abonelik oluşturmaz. Referans `D6` + tireleri çıkarılmış UUID'dir. `ConfirmHostedDonation`, provider, ortam, currency, kesin tutar, receipt, `GatewayBinding` ve pending/paid durumunu eşleştirir; farklı owner/siparişte receipt tekrarına izin verilmez. Sandbox kayıtları gerçek bağış muhasebesi veya cüzdan kredisi oluşturmaz. Aynı owner + request UUID aynı siparişi geri getirir. Sağlayıcı oluşturmasının sonucu belirsizse `creation_unknown`/`review_required` kalır ve ödenebilir talimatlar gizlenir; aynı UUID ikinci invoice açmaz.

`redemption`/cüzdan bakiyesi harici ödeme sağlayıcısı olarak bağış kataloğuna eklenmedi. Direct Link ile Shopier için bağımsız merchant incelemesi gerekir; otomatik ödeme onayı iddiası yoktur.

Etkin minimum `service.PaymentMinimumUSD` üzerinden **site minimumu, yöntem minimumu ve sağlayıcı/dinamik minimumunun maksimumu** olarak hesaplanıp yukarı iki haneye yuvarlanır. Katalog ve oluşturma aynı tabanı uygular; taban maksimumu aşarsa sağlayıcı `Available=false` olur. Manuel kriptoda buna seçilen ağ/cüzdan minimumu da eklenir.

EPay imzalı `money` tutarının ISO para birimi belgelenmediği için yeni kayıt/katalog `PayCurrency` alanı boştur. UI eski `USD` etiketli kayıtta da tutarı “Payment amount (merchant currency)” altında gösterir; USD bağış muhasebesi ile merchant'a ödenecek tutar karıştırılmaz. EPay callback'i yalnız seçili merchant, `pid`, yöntem, binding, exact yerel tutar ve unique receipt ile kabul edilir. Stripe bağış olayları imzalı session ID, mode, livemode, exact cent, delayed-payment ve terminal durumu ile eşleştirilir; production müşteri kimliği sandbox'a taşınmaz.

Manuel kripto bildirimi aynı sahip, amaç, model, ağ, adres ve kesin USD tutarına bağlıdır; `Quota=0` kalır. `TxClaim` nullable unique hash ve eski `tx_hash` kayıt kontrolü aynı transferin tekrar kullanılmasını engeller. İlk bildirim değiştirilemez; birebir tekrar idempotenttir. Onay/ret transaction + row lock + ledger revision-CAS ile yapılır; ret claim'i aynı transaction'da serbest bırakır. Boş TxID ile onay yoktur. Cüzdan-credit yolları yalnız pozitif `wallet_topup` amacıyla çalışır.

Resmi belgeler yalnız okunarak alındı; araç websearch hatası sonrasında `curl.exe` kullanıldı. Yerel kopyalar `C:\Users\simse\AppData\Local\Temp\opencode\r6-*` altındadır (`r6-paygate-doc.html`, `r6-now-collection.json`, `r6-now-sandbox-api.json`, `r6-epv-sandbox.txt`, `r6-epv-reference.txt`). Merchant sırrı içermezler; dağıtım bağımlılığı değildirler.

## 2. Dağıtım ve yapılandırma önkoşulları

- Tüm instance/restart'larda **açıkça env'de tanımlı**, en az 32 karakterlik güçlü ve aynı `CRYPTO_SECRET`; yoksa aynı nitelikte `SESSION_SECRET`. Process'in rastgele varsayılan secret'ı kabul edilmez. Değeri rapora/loga yazmayın. Anahtarı değiştirmek mevcut gateway ve order snapshot'larını okunamaz yapar; veriyle birlikte güvenli yedek/anahtar geçişi planlanmalıdır.
- `operation_setting.IsPaymentComplianceConfirmed()` true olmadan provider listesi ödeme kabul edebilir gösterilmez ve yeni order oluşturulmaz.
- Config ayrı `PaymentGatewayConfig` satırında authenticated/row-bound encrypted envelope'dur. Production ve `test` profilleri ayrıdır. Boş secret alanı **yalnız aynı ortamın** eski sırrını korur; `clear_credentials` o profil için açık silmedir. GET config secret değerini değil `api_key_set`/`callback_secret_set` bayrağını döndürür; genel options/status cache'e secret yazılmaz.
- `callback_origin` path/query içermeyen public HTTPS origin'idir. NOWPayments/ePayVista API/checkout roots sabittir; PayGate dedicated API ve merchant-owned checkout origin'i ayrıca doğrulanır.
- Varsayılan yerel limit **$5.00–$5000.00**; yönetici pozitif yerel minimumu ve en fazla $5000 olan maksimumu belirler. Bu değer bütün sağlayıcıların gerçek minimumu değildir. Etkin minimum `max(site minimum, method minimum, local/provider minimum, live provider minimum)` olup `service.PaymentMinimumUSD` ile yukarı sente yuvarlanır; creation'da tekrar sorgulanır. Yerel maksimum $5000 üzeri kabul edilmez.
- Para girdisi pozitif exact USD string'idir; işaret, whitespace, exponent, leading-zero ve fractional-cent kabul edilmez. UI `bigint` cents, server bounded `decimal` kullanır. Kredi dönüşümü strict quota-capacity yolundadır.
- Outbound istemci: DNS-pinned public-IP SSRF kontrolü, HTTPS:443, TLS≥1.2, redirect yok, sekiz eşzamanlı çağrı, 15 s HTTP timeout, 512 KiB response sınırı; mevcut `DoProviderRequest` Retry-After davranışı korunur. Otomatik merchant-create tekrarına izin verilmez.

## 3. Ana oturumun bağlayacağı migration ve route'lar

### Migration

`model/main.go` içindeki mevcut migration listelerine dört modeli ekleyin; hızlı/normal migration yollarını birlikte denetleyin:

```go
&PaymentGatewayConfig{},
&PaymentOrder{},
&PaymentReceipt{},
&ModelDonation{},
```

Başka paketten çağrılıyorsa `model.` öneki kullanılır. `Model` alanı veya startup/background worker kaydı gerekmez. Ayrı donation metadata'sı silinen modelin eski ödeme geçmişini cascade-delete etmez. GORM `TEXT`, standart index/upsert, `lockForUpdate(tx)` ve revision-CAS kullanılır; SQLite fixture'ları çalıştı, bu ödeme değişikliğinin MySQL/PostgreSQL runtime migration'ı çalıştırılmadı.

Legacy bağış köprüsü yeni tablo veya yeni route eklemez; mevcut `top_ups`, `crypto_deposits` ve `payment_orders` tablolarına şu alanlar eklenir:

- `top_ups.purpose varchar(24) not null default 'wallet_topup'`, `top_ups.model_id integer default 0`.
- `crypto_deposits.purpose varchar(24) not null default 'wallet_topup'`, `crypto_deposits.model_id integer default 0`, `crypto_deposits.amount_usd varchar(40) not null default ''`.
- `payment_orders.provider` yeni `epay:<method>` kimliklerini taşıyabilmesi için `varchar(64)` olmalıdır; yeni kurulumda GORM bu boyutu oluşturur. Mevcut bir veritabanında kolon `varchar(32)` ise `ALTER TABLE payment_orders MODIFY provider VARCHAR(64)` (MySQL) veya eşdeğeri gerekir.
- `payment_orders.checkout_params_json text`; EPay form parametrelerinin owner-scoped sipariş kaydından recovery sırasında da yeniden gösterilebilmesi için eklenir.

Bu alanlar mevcut AutoMigrate edilen struct'lardadır; ana oturum ayrıca açık SQL migration kullanıyorsa yukarıdaki kolon/genişletme migration'ını da eklemelidir.

### Route tablosu

Tam prefix **`/api/payments`**; aşağıdakiler relatif yollardır. Ana router'ın mevcut session/origin/rate-limit ve permission desenlerini koruyun. Handler içi kontroller router authentication'ının yerine geçmez.

| Method / relatif yol | Handler | Yetki |
| --- | --- | --- |
| `GET /config` | `controller.GetPaymentGatewayConfigs` | Auth + `authz.SystemSettingRead` |
| `PUT /config/:provider` | `controller.SavePaymentGatewayConfig` | Auth + `authz.SystemSettingWrite` |
| `GET /providers` | `controller.GetPaymentProviders` | Auth |
| `POST /orders` | `controller.CreatePaymentOrder` | Auth; owner session'dan |
| `GET /orders/:id` | `controller.GetPaymentOrder` | Auth; yalnız owner |
| `GET /requests/:id` | `controller.GetPaymentOrderByRequest` | Auth; yalnız owner, salt-okuma recovery |
| `GET /models/:id` | `controller.GetModelDonationInfo` | Public, yalnız aktif model + güvenli metadata |
| `GET /models/:id/settings` | `controller.GetModelDonationSettings` | Auth + `authz.ModelRead` |
| `PUT /models/:id/settings` | `controller.SaveModelDonationSettings` | Auth + `authz.ModelWrite` |
| `POST /webhook/:provider/:environment` | `controller.PaymentGatewayWebhook` | Public provider auth; yalnız NOWPayments/ePayVista |
| `GET /webhook/:provider/:environment` | `controller.PaymentGatewayWebhook` | Public provider auth; yalnız PayGate production |

Provider ID: `paygate`, `nowpayments`, `epayvista`, `cryptonow`; legacy bağış kimlikleri `stripe`, `crypto` ve `epay:<method>` biçimindedir; environment: `production` / `sandbox`. Webhook route'larını session/CSRF grubuna koymayın; normal global/webhook rate-limit'i koruyun. Gövdeyi parse/yeniden yazan veya ham payload/query/checkout secret loglayan middleware kullanmayın. Handler POST için 64 KiB, PayGate raw query için 8192 byte, yönetim/order JSON için 32 KiB sınırlar. Proxy, PayGate query encoding/sırasını değiştirmemelidir. Başarılı muhasebe commit'i olmadan 2xx verilmez.

Legacy bağışlar için yeni route gerekmez: EPay/Stripe bağışları yukarıdaki `POST /api/payments/orders` üzerinden oluşturulur; EPay callback'i mevcut `POST/GET /api/user/epay/notify`, Stripe callback'i mevcut `POST /api/stripe/webhook` yolunu kullanır. Kripto bağış talebi mevcut `POST /api/user/crypto/deposit` yoluna `purpose:"model_donation"`, `model_id`, `amount_usd`, `wallet_id`, `network` ve idempotent `request_id` alanlarıyla gönderilir; TxID gönderimi ve admin onayı mevcut rotalarda kalır. `GET /api/payments/providers?purpose=model_donation` yalnız bağış seçicisi için legacy sağlayıcıları da döndürür; amaçsız cüzdan isteği yalnız üç yeni güvenli sağlayıcıyı görür.

## 4. Order, muhasebe ve recovery sözleşmesi

`POST /api/payments/orders` payload'ı (`PaymentOrderInput`):

```json
{
  "provider": "nowpayments",
  "purpose": "model_donation",
  "model_id": 42,
  "amount_usd": "20.00",
  "request_id": "11111111-2222-4333-8444-555555555555"
}
```

Bu örnek ağ isteği değildir. Gerçekte her **yeni kullanıcı niyeti** için `crypto.randomUUID()` üretilir; belirsiz isteğin explicit retry'ında aynı payload/UUID kullanılır. Wallet purpose `wallet_topup`, `model_id=0`; donation purpose `model_donation`, gerçek aktif numeric model ID ve modelde izinli provider gerektirir. Owner client girdisinden alınmaz. Aynı owner/request UUID'si farklı purpose/model/provider/amount ile yeniden kullanılamaz.

- Durable `creator_key` unique claim upstream çağrıdan **önce** yazılır; yarışan aynı istek var olan order'ı döndürür. Quote/owner/model/purpose/provider/environment/credential snapshot sabittir; sonraki config değişikliği eski ödemeyi başka ortama/credential'a taşımaz.
- Upstream timeout/şüpheli yanıt `202 success:true` ile durable `creation_unknown` + review dönebilir. DB completion başarısızsa payable instructions temizlenir. Oluşturma sonucu belirsizken yeni order/otomatik replay yok; operatör reconciliation gerekir.
- `GET /orders/:id` ve `GET /requests/:id` provider'ı çağırmaz, credit veya creation yapmaz. Başkasının order/request lookup'u 404; redirects hiçbir koşulda ödeme kanıtı değildir.
- `PaymentReceipt` PayGate tx hash'ini global unique kaydeder. Cumulative NOWPayments/ePayVista settlement aynı order içinde artan kesin fon farkını hesaplar. Receipt insert, order revision, kredi ve accounted USD aynı DB transaction'ındadır; kaybeden yarış rollback olur, provider retry edebilir.
- Non-final gözlenen yüksek tutar daha sonra daha düşük final receipt'i şişiremez. Production'da yalnız final fonlar, quote ile sınırlı ve aşağı sente kesilmiş olarak muhasebeleşir; excess ve final underpayment `review_required` yapar. Cumulative küçük artışlarda quota toplamdan hesaplanır; replay ikinci credit açmaz.
- Donation yalnız `PaymentOrder.AccountedUSD` muhasebesidir; user wallet/subscription'a yazılmaz. Wallet credit mevcut `creditTopUpQuota` + cache-sync yolunu kullanır. Legacy EPay/Stripe callback'leri donation siparişlerinde bu kredi yolunu atlar; manuel kripto onayı da donation-specific `PaymentOrder` mutabakatı yapar, eski `CryptoDeposit → TopUp → creditTopUpQuota` zincirini çalıştırmaz.
- `refunded` → kalıcı `refund_review`; otomatik negatif quota/reversal yoktur. Önceki credit geri alınmaz; chargeback/refund için operatör incelemesi gerekir. Paid sonrasında gecikmiş pending callback paid'i geri düşürmez. Sandbox callback'i status gösterebilir fakat `accounted_usd=0`, spendable quota ve gerçek donation yaratmaz.

### Browser recovery ve yaşam döngüsü

- `payment-request:<owner>:<purpose>:<modelId>` localStorage anahtarında yalnız opaque request UUID saklanır; amount, adres, checkout URL veya credential saklanmaz. Account/model/purpose değişince dialog state ve query scope ayrılır.
- Kaybolan response aynı mount'ta input'ları dondurur; yalnız **Retry same payment request** explicit ve aynı payload'ı gönderir. Remount/reload yalnız authenticated `GET /requests/:id` yapar; yeni POST otomatik yapılmaz. Recovery/storage hatası creation'ı bloklar ve destek/reference mesajı gösterir.
- LocalStorage lookup/write **atomik bir cross-tab lock değildir**. Aynı anda ilk defa ayrı UUID oluşturan iki sekme iki bağımsız order başlatabilir. Backend aynı UUID'nin idempotency'sini ve callback'te tek muhasebeyi garanti eder; tek açık order/account veya cross-tab tek creation garantisi iddia edilmez.
- Status yalnız dialog açıkken beş saniyede bir owner-scoped GET ile yenilenir; terminal/error/30 dakika sonunda interval durur, explicit refresh kalır. Kapatma upstream iptali değildir; otomatik provider cancel endpoint'i yoktur.
- `creating` poll edilebilir fakat ödeme talimatı göstermez. `creation_unknown`, `refund_review`, paid/failed/expired/cancelled durumları payable instructions göstermez. Yalnız paid/failed/expired/cancelled sonrasında **Start another payment** explicit işlemi yeni niyete izin verir; belirsiz/refund-review order yeni niyete açılmaz.
- Yalnız production `paid`, `onSuccess` çağırır; sandbox paid görünümü gerçek balance refresh callback'i çağırmaz. Cüzdan caller'ı mevcut kullanıcı/balance sorgularını yeniler.

## 5. Gerçek model formu ve ayrıntısı için kesin UI bağlantısı

### `ModelDonationSettings`

Import: `@/features/payments/components/model-donation-settings`; type: `@/features/payments/types` içindeki `ModelDonationValue`.

```tsx
<ModelDonationSettings
  value={donationDraft}
  onChange={setDonationDraft}
  disabled={loadingDonation || savingModel || savingDonation || !canWriteModel}
/>
```

Props: `value: { enabled: boolean; providers: PaymentProviderID[] }`, `onChange(value): void`, isteğe bağlı `disabled?: boolean`. Model oluşturma/düzenleme formunun **en altına** yerleştirin; Türkçe label **Bağış iste**. Birden çok aktif güvenli provider seçilir. Inactive historical seçim açıkça etiketlenir; korunabilir/kaldırılabilir, yeniden aktifmiş gibi veya yeni seçim olarak eklenemez.

Caller kayıt akışı:

1. Create başlangıcı `{ enabled: false, providers: [] }`. Edit'te `getModelDonationSettings(numericId)` ile yükleyin; yükleme hatasını boş başarılı ayar sanıp overwrite etmeyin. Mevcut formun error/loading davranışını koruyun.
2. Önce base model'i kaydedip gerçek numeric ID'yi elde edin. Ardından `saveModelDonationSettings(id, donationDraft)` çağırın; URL **`/api/payments/models/:id/settings`**'tir.
3. Donation save başarısızsa dialog/draft'ı koruyun ve hatayı görünür gösterin; bütün model+donation kaydını başarılı sayıp kapatmayın. Base model daha önce oluşturulduysa donation retry'ında aynı ID'yi kullanın, ikinci model yaratmayın. İki API çağrısı tek atomik model-save transaction'ı değildir.
4. Başarıda `['payments', 'model', id]` ve caller'ın metadata sorgularını invalidate edin; yeni edit açılışında persisted setting'i okuyun. Enabled iken en az bir provider gerekir; server sahte model/izin verilmeyen provider ve yeni inactive seçimi ayrıca reddeder. Creation her durumda canlı availability/minimum'u tekrar denetler.

### `ModelDonationBanner`

Import: `@/features/payments/components/model-donation-banner`.

```tsx
<ModelDonationBanner
  key={numericModelId}
  modelId={numericModelId}
  onRequireLogin={openExistingLoginFlow}
/>
```

Props: `modelId: number`, isteğe bağlı `onRequireLogin?: () => void`. Modelin string adı değil metadata numeric ID'sini verin. Gerçek ayrıntıda **Overview/Performance sekmelerinin hemen üstüne** takın. Türkçe başlık **Bu modeli aktif tutmamıza yardımcı olun**, sağ düğme **Bağış yap**. Anonim tıklama mevcut login akışını açar; callback sağlanmazsa anonim düğme disabled'dır. Aktif sağlayıcı kalmazsa banner açıklama ve disabled düğme gösterir.

Banner provider/amount modalını kendisi açar. PayGate/ePayVista doğrulanmış checkout link'ine; NOWPayments aynı sitenin `CryptoPaymentDialog` verified-order moduna gider. `verifiedOrder` modu manuel `topupInfo`/TxID modundan discriminated props ile ayrıdır. Hiçbir donation UI'si wallet top-up başarı metni/manuel onay endpoint'i kullanmaz.

**Destek sınırı:** Yeni güvenli adaptörlere ek olarak EPay yöntemleri, Stripe ve mevcut manuel onaylı kripto akışı bağış seçicisine eklenmiştir. Legacy direct-link; Shopier, PayTR, PayPal, iyzico, Shopify, Creem, Waffo/Waffo Pancake ve redemption/balance yöntemleri ise purpose-aware callback/muhasebe bağlamı olmadığı için donation seçicisine eklenmemiştir. Manuel kripto onayı bir provider callback'i değildir; admin incelemesi ve mevcut TxID süreci güven sınırındadır.

### Önceden bağlanan caller'lar ve çeviri

- `web/src/features/wallet/index.tsx`: `VerifiedWalletPayments` mevcut balance refresh callback'iyle takılı.
- `web/src/features/system-settings/integrations/payment-settings-section.tsx`: `VerifiedPaymentSettings` takılı; kendi provider'ını ayrı kaydeder ve disabled/read-only davranışını alır. Formatter bu mevcut dosyada geniş satır düzenlemesi de yaptı.
- Genel router/migration, gerçek model formu/ayrıntısı, ortak `static-keys.ts`/locale ve audit bu alt görevde değiştirilmedi; ana oturumun entegrasyon sorumluluğudur.
- `docs/round6-payments-translations.json`: **en, tr, zh, zh-TW, fr, ru, ja, vi → English key → translation**, 79 key × 8 = 632 entry. Her locale'in mevcut `translation` objesine birleştirin; dosyayı/diğer anahtarları değiştirmeyin. 11 production dosyadaki tüm literal `t()` key'leri, placeholder ve üç kesin Türkçe label eşleşmesi doğrulandı. Yeni key'ler literal olduğu için scanner tarafından bulunur; ortak i18n sync/üretim build ana oturumda yapılır.

## 6. Dosyalar, yerel doğrulama ve kalan kabul

### Değişiklik envanteri

- Backend: `common/payment_secret.go`; `setting/verified_payment.go`; `model/{payment_gateway_config,payment_order,model_donation,legacy_donation,topup,crypto_deposit}.go`; `service/verified_payment{,_signatures,_webhook}.go`; `controller/{verified_payment,legacy_donation,topup,topup_stripe,crypto_topup}.go`.
- Go testleri: `model/verified_payment_test.go`, `model/legacy_donation_test.go`, `controller/verified_payment_test.go`, `controller/crypto_donation_test.go`, `service/verified_payment_{creation,signatures,webhook}_test.go`.
- Synthetic fixtures: `service/testdata/verified_payment/{generate-fixtures.mjs,signatures.json}`.
- Frontend: `web/src/features/payments/{api.ts,types.ts,lib/,components/,__tests__/}`; mevcut wallet `api.ts` ve `components/dialogs/crypto-payment-dialog.tsx`; daha önce bağlanan wallet/settings caller'ları.
- Handoff: bu belge ve `docs/round6-payments-translations.json`.

### Son komutlar ve gözlenen sonuçlar

Repo kökü `Z:\better-new-api\source`, frontend çalışma dizini `web/`; Windows/Go 1.27.0, SQLite, React/Vitest/jsdom ve ağ sınırında yerel mock/fixture kullanıldı.

| Komut / denetim | Gözlenen sonuç |
| --- | --- |
| `go test ./controller ./model ./service -run '^(TestVerifiedPayment|TestEPayDonation|TestStripeDonation|TestCryptoDonation|TestManualCryptoDonation)' -count=1 -timeout=180s` | Son tekrar **PASS**: controller 1.699 s, model 3.857 s, service 2.088 s. Yeni legacy callback, crypto onay ve mevcut verified ödeme regresyonları birlikte geçti. |
| `go test ./controller -run 'Epay|CryptoDeposit|Stripe'` ve `go test ./model -run 'PaymentMethod|TopUp|Crypto'` | **PASS** (sırasıyla 0.597 s / 0.310 s); mevcut EPay/Stripe/crypto/topup guard yolları derlendi ve geçti. |
| `go vet ./controller ./model` | PASS, çıktı yok. |
| `bun run test src/features/payments src/features/wallet --maxWorkers=1 --testTimeout=20000` | **9 dosya / 44 test PASS**, 44.59 s. Buna legacy crypto wallet/minimum/idempotent retry, EPay/Stripe/Shopier checkout yardımcısı, provider seçimi ve önceki verified/cüzdan regresyonları dahildir. |
| `bun run typecheck` | **PASS** (`tsgo -b`, çıktı yok). |
| Değişen ödeme/legacy Go dosyalarında `gofmt -l` | 12 ilgili dosya, çıktı yok. |
| Payments + wallet API/crypto dialog dosyalarında `oxlint --no-ignore -c .oxlintrc.json` | **20 TS/TSX dosyası PASS**, çıktı/bulgu yok. |
| Aynı frontend dosyaları için `oxfmt --check` | **20 dosya PASS**, son denetimde 367 ms. |
| Translation JSON denetimi | Source key, sekiz dil, nonempty değer, İngilizce eşitliği, placeholders ve üç kesin Türkçe label PASS; güncel kapsam **79 key × 8 = 632 değer**. |
| Salt-okuma handoff/source denetimi | 11 verified route/handler/API path/yetki, dört migration type, iki donation props sözleşmesi, wallet/settings caller'ları, legacy reuse yolları ve yerel doküman yolları PASS. Bu denetim merkezi route/migration kaydı veya browser kabulü değildir. |
| Offline fixture generator interoperability | Temp kopyada generator çalıştı; NOWPayments/ePayVista çıktısı kayıtlı fixture ile aynı, kayıtlı/yeni RSA imzaları doğrulandı, değiştirilmiş URL reddedildi. Private key yazılmadı, repo fixture'ı değişmedi. |

### Başarısız tekrarlar ve güncel doğrulama engeli

- Önceki Go tekrarlarında aktif **başka alan** değişiklikleri `service/discordbot/media.go` unused import/undefined `truncate`/`StoreDiscordImage` ve `service/playground_sandbox.go` unused `net/url` nedeniyle build/vet geçici bozuldu. Bu dosyalar ödeme görevi tarafından değiştirilmedi; güncel odaklı Go/vet tekrarları geçti, ancak tüm repo `go test ./...` veya genel build bu alt görevde çalıştırılmadı.
- Bir Go tekrarında tüm paketler `ok` olsa da Windows test executable cleanup (`unlinkat ... being used by another process`) hatasıyla komut exit 1 oldu; PASS sayılmadı. Sonraki foreground komut 120 saniyelik shell sınırında kesildi. İzole service testi 45 saniyelik test deadline'ı ile geçti; bu, önceki shell timeout'un kesin nedenini kanıtlamaz. Güncel odaklı komutlarda cleanup hatası gözlenmedi.
- React/cüzdan ara tekrarı **36/37 PASS, 1 FAIL**, 242.90 s: donation settings ilk testindeki `findByRole('checkbox', { name: 'ePayVista' })` varsayılan bekleme sınırında doldu; DOM hâlâ sağlayıcı yükleme durumundaydı. Aynı dosya izole **4/4 PASS**, 20.42 s; sonraki tam ödeme/cüzdan tekrarları önce **37/37**, legacy genişlemesinden sonra **40/40 PASS** oldu. Bu, eski flake'in kalıcı olarak onarıldığını kanıtlamaz; yalnızca güncel komutun yeşil olduğu kaydedilir.
- Legacy crypto testinin ilk tekrarında bağış sonrası başlıkta eski “cüzdanınıza yüklenecek” metninin görünmesi nedeniyle 1 test FAIL oldu; bağış modunda aynı alanın bağış inceleme mesajını kullanması sağlandı. `Promise.withResolvers` kullanan test tipi de hedef kütüphaneyle uyumlu deferred promise ile değiştirildi; davranış değiştirilmedi.

Testler: yanlış signature/body, exact URL encoding, yanlış quote/currency/outcome/provider/order/environment/address/memo, child payment reddi, fractional-cent quote, minimum/disabled provider, aynı creation request yarışı, owner-only recovery, partial/excess/refund/pending, donation-wallet ayrımı, sandbox no-credit ve kalıcı replay kapsamını korur. Legacy testler EPay callback tutar/bağ hatası + replay, Stripe exact cent/currency doğrulaması, kripto donation oluşturma/request-id replay/admin onayı ve wallet kotası oluşmamasını kapsar. Model testleri iki ayrı gerçek SQLite bağlantısında cumulative replay, farklı receipt ve aynı receipt'in iki order yarışı için deterministic bariyer kullanır. React testleri provider seçimi/minimum/cancel, inactive geçmiş, anonim login, ayar/sandbox/secret ayrımı, hata/same-request retry, remount GET recovery, storage failure, account/model scope, crypto no-TxID, legacy kripto cüzdan/min/request-id/history ayrımı, terminal talimat gizleme ve explicit yeni niyeti kapsar.

### Signature kanıtının açık sınırı

`signatures.json` **synthetic yerel protokol fixture'ıdır**, gerçek sağlayıcının imzaladığı callback kaydı değildir. Generator Node/Bun standart crypto kullanır; NOWPayments resmi JS canonicalization'ını, ePayVista raw-body HMAC'ini ve geçici oluşturulmuş RSA test anahtarıyla PayGate şemasını üretir. RSA private key diske yazılmaz. PayGate local imzasının gömülü resmi public key ile **reddedildiği** de test edilir; gerçek PayGate anahtarıyla pozitif uçtan uca imza kabulü iddia edilmez. Generator yalnız explicit `bun service/testdata/verified_payment/generate-fixtures.mjs` komutuyla offline yeniden üretilebilir; testler merchant'a bağlanmaz.

### Açık kalanlar / ana oturum checklist'i

1. Merkezi migration/router, model formu save/load, ayrıntı banner caller'ı ve sekiz shared locale merge tamamlandı. Normal/hızlı SQLite startup ve gerçek `SetRouter` yetki/owner/recovery kabulü yapıldı. Harici SQL migration kullanan dağıtımlar yeni kolonlar/tablolar ve `provider varchar(64)` genişletmesini kendi migration sürecine almalıdır.
2. Yetkili merchant credentials/dedicated PayGate API/checkout ve kayıtlı callback URL'leriyle izinli **ücretsiz sandbox** interoperability; sağlayıcıdan gerçek imzalı olumlu callback kanıtı. Gerçek ödeme/charge veya hesap oluşturma bu kabulte **yapılmadı**.
3. CryptoNow için doğru resmi merchant sözleşmesi; PayGate için belgelenmiş sandbox yok. Bu eksikler aktifmiş gibi raporlanmamalı.
4. MySQL/PostgreSQL ödeme migration/concurrency runtime halen doğrulanmadı. Yerel tarayıcı caller kabulü, frontend build ve birleşik testlerin güncel sonuçları ana kabul kaydındadır; yukarıdaki geçici Go/vet/typecheck hataları tarihsel ara koşumlara aittir.
5. Provider'da belirsiz creation, belgesiz refund/expiry ve excess/underpayment review için merchant reconciliation/operasyon süreci. Automatic reversal, child-deposit reconciliation veya atomik cross-tab tek order garantisi yoktur.

Subagent açılmadı; commit/push, `docker-compose.yml`, privileged veya host-network değişikliği yapılmadı. Paylaşılan ağacın ilgisiz kullanıcı/ajan değişiklikleri korunmuştur.
