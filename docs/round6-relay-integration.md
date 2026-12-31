# Round 6 — relay, multi-key, combined models, prompt storage and Deepgram native integration

> **31 Aralık 2026 merkezi entegrasyon notu:** Ortak router, normal/hızlı
> migration ve sekiz locale/static-key birleştirmesi ana çalışma ağacında
> tamamlandı. Aşağıdaki ajan teslimine ait “ekleyin”, “ana oturumda kaldı” ve
> geçici derleme/typecheck engeli kayıtları teslim anının tarihsel kaydıdır;
> güncel açık iş listesi değildir. Son doğrulama ve gerçek erişim sınırları için
> [Round 6 kabul kaydı](ROUND6-ACCEPTANCE-2026-12-30.md) esas alınır.
> Yerel fixture sonucu canlı sağlayıcı veya production kabulü sayılmaz.

Bu belge alt görev 152'nin teslim notudur. Çalışma ağacı `Z:\better-new-api\source`
içindedir; commit/push yapılmamıştır. `docker-compose.yml`, host-network,
privileged ve host üzerinde ayrıcalıklı çalıştırma değiştirilmemiştir.

> Ortak `router/relay-router.go`, `model/main.go`, locale ve `static-keys.ts`
> değişiklikleri ana oturumun birleştirme alanıdır. Bu devam oturumunda ortak
> router/model/locale dosyaları düzenlenmedi; ancak güncel çalışma ağacında
> aşağıdaki kancaların ana oturum tarafından eklenmiş olduğu görüldü. Belge,
> ana oturumun kancaları doğrulayıp son birleştirmesini kolaylaştırmak için
> kesin imzaları ve örnekleri verir.

## 1. Kapsam ve değiştirilen dosyalar

### Relay akışı, iptal ve çoklu anahtar

- `controller/relay.go`
  - gerçek istemci iptali ile deneme/attempt iptalinin ayrımı;
  - PING-only akışta fallback;
  - içerik/tool/reasoning sonrası yanıt birleştirme veya ikinci yanıt yasağı;
  - native Deepgram formatının ayrı taşıma dalı;
  - native WebSocket için payload-capture ve SSE varsayımlarının devre dışı bırakılması.
- `relay/channel/api_request.go`, `relay/helper/common.go`,
  `relay/helper/stream_scanner.go`,
  `relay/channel/openai/relay-openai.go`
  - first-token bütçesi, attempt context ve scanner kalan bütçesi.
- `controller/relay_multikey.go` (yeni)
- `controller/relay_multikey_regression_test.go` (yeni)
- `controller/relay_stream_regression_test.go` (yeni)
- `model/channel.go`, `relay/relay_task.go`
  - istek başına model+kanal çoklu anahtar çalışma zamanı;
  - task/remix kilitli origin davranışı.

### Combined / üç public alias

- `controller/combined_model.go`
- `controller/combined_model_test.go`
- `controller/combined_model_protocol_test.go` (yeni)
- `model/channel.go`
- `model/channel_combined_models_test.go`
- `middleware/distributor.go`
- `relay/embedding_handler.go`
- `relay/channel/openai/relay_responses.go`

### Prompt model seçici ve uzun prompt

- `web/src/components/ui/combobox-input.tsx`
- `web/src/components/ui/__tests__/combobox-input.test.tsx`
- `web/src/features/models/components/drawers/model-mutate-drawer.tsx`
- `web/src/features/models/components/__tests__/prompt-model-form.test.tsx`
- `web/src/features/models/components/__tests__/presentation-form.test.tsx`
- `controller/model_meta.go`
- `controller/prompt_model_meta_test.go`
- `model/model_meta.go`
- `model/prompt_model_storage.go` (yeni)
- `model/prompt_model_storage_test.go` (yeni)

### Deepgram native

- `dto/deepgram_native.go` (yeni host DTO)
- `relay/common/deepgram_native.go` (yeni format sabiti)
- `relay/constant/deepgram_native.go` (yeni yol/endpoint sabitleri)
- `relay/helper/deepgram_native.go` (yeni doğrulama/sınır/query yardımcıları)
- `relay/helper/deepgram_agent.go` (Voice Agent mesaj/politika doğrulaması)
- `relay/helper/valid_request.go`
- `relay/common/relay_info.go`
- `middleware/distributor.go`
- `controller/deepgram_native.go` (yeni HTTP/WebSocket/Voice Agent taşıyıcı)
- `controller/deepgram_callback.go` (gateway kontrollü async iş/callback)
- `controller/deepgram_native_test.go` (yeni gerçek route/loopback testleri)
- `model/deepgram_async_job.go` (callback iş kaydı ve hash doğrulaması)
- `controller/model_window.go`
- `controller/relay.go`

Deepgram için `relaykit/` modülü değiştirilmedi; native DTO ve yaşam döngüsü
host modülünde tutulur. Bu yüzden `relaykit` için ayrı `GOWORK=off go build`
gerektiren bir API değişikliği yoktur.

---

## 2. Yanlış 499, PING-only fallback ve gerçek iptal

### Uygulanan sözleşme

1. Ana `c.Request.Context()` gerçek istemci bağlantısını temsil eder.
2. Her relay denemesi için:
   - `context.WithoutCancel(requestCtx)` üzerinde attempt context kurulur;
   - `context.AfterFunc(requestCtx, cancelAttempt)` gerçek istemci koparsa attempt context'i iptal eder;
   - attempt-local timeout veya transport iptali ana context'i bozmaz.
3. First-token zamanlayıcısı `RelayInfo.AttemptStartTime` üzerinden çalışır:
   - header öncesi süre child transport context'ine uygulanır;
   - header sonrası SSE scanner kalan bütçeyi kullanır.
4. Yalnız `: PING` / heartbeat yazılmışsa yanıt commit edilmiş sayılmaz;
   sessiz/başarısız akışta kullanım veya `[DONE]` üretilmez, fallback denenebilir.
5. Gerçek model içeriği, tool call veya reasoning parçası çıktıktan sonra:
   - ikinci sağlayıcı yanıtı istemciye birleştirilmez;
   - commit edilmiş SSE gövdesinin arkasına ham JSON hata eklenmez;
   - fallback başlatılmaz.
6. Gerçek istemci koparsa:
   - upstream denemesi iptal edilir;
   - yanlışlıkla attempt iptali istemci iptali gibi raporlanmaz;
   - sonuç `499 client request canceled` olur ve retry/fallback yapılmaz.
7. Sıradan pinned kanal 502 politikası değiştirilmedi; bu davranışa ait
   regresyon testleri korunur.

### Kanıt

- İlk FAIL→düzeltme→PASS kanıtı oturum kaydı `2980199`:
  `controller`, `relay/helper`, `relay/channel/openai` ve stream scanner
  paketlerinde odaklı relay/fallback/first-token/scanner/moderation testleri.
- Bu devam oturumunda ilgili regresyonlar şu komutla tekrar geçti:

```powershell
go test -vet=off ./controller -run 'TestRelaySilentStream|TestRelayPartialStream|TestRelayClientDisconnect|TestAdvanceFallback|TestClassifyRelayAttempt' -count=1 -timeout=240s
```

Sonuç: `ok github.com/QuantumNous/new-api/controller`.

---

## 3. Çoklu anahtar random/polling ve sonlu yeni tur

İstek içi çalışma zamanı model+kanal kimliğine göre anahtar turlarını yönetir.

- Random modda ilk turda uygun ve etkin anahtarlar rastgele sırayla seçilir.
- Polling modunda mevcut polling sırası korunur; her seçimden sonra index ilerler.
- Boş, devre dışı veya kayıtlı index dışı anahtarlar aday olmaz.
- İlk turda her uygun anahtar en fazla bir kez denenir. Global retry sayısı
  sıfır olsa bile turdaki tüm anahtarlar tüketilir.
- Bir anahtarın 429/Retry-After veya sağlayıcı durumu varsa mevcut retry/status
  politikası uygulanır; yeni cooldown sistemi eklenmez.
- Tüm anahtarlar tükendikten sonra ikinci bir tam tur yalnız yapılandırılmış
  retry politikası izin veriyorsa başlar. Sonsuz döngü yoktur.
- Task/remix akışında kilitli origin kanal/anahtar turu bittiğinde başka origin
  denenmez; normal task retry ve iptal sözleşmesi korunur.
- Sır anahtarı loglara yazılmaz; mevcut güvenlik/limit kontrolleri kaldırılmaz.

### Kanıt

- Oturum kaydı `2985493`: gerçek `RelayTask` uygun anahtar turu, iptalde tek
  dispatch/499 ve remix locked exhaustion dahil üç pakette PASS.
- Bu devam oturumunda:

```powershell
go test -vet=off ./controller -run 'TestRelayMultiKey|TestRelayTaskMultiKey' -count=1 -timeout=240s
```

Sonuç: `ok github.com/QuantumNous/new-api/controller`.

---

## 4. Üç public DeepSeek alias ve combined mapping

### Public kimlik

Aşağıdaki üç public model ID aynı combined varyant şemasını kullanır:

- `deepseek-v4.1-flash`
- `deepseek-v4.1-flash:free`
- `deepseek-v4.1-flash-1214`

İsteğe, faturalamaya, log model adına, token/model erişimine ve istemci yanıtındaki
model alanına public alias kalır. Seçilen gerçek varyant ve upstream model
yalnız kanal/mapping/upstream tarafında kullanılır.

### Tam kanal ayarı örneği

Kanal ayarları (`channels.setting` JSON):

```json
{
  "combined_models": {
    "deepseek-v4.1-flash": {
      "variants": [
        { "model": "small",  "max_context_tokens": 1 },
        { "model": "fast",   "max_context_tokens": 64000 },
        { "model": "stable", "max_context_tokens": 128000 }
      ]
    },
    "deepseek-v4.1-flash:free": {
      "variants": [
        { "model": "small",  "max_context_tokens": 1 },
        { "model": "fast",   "max_context_tokens": 64000 },
        { "model": "stable", "max_context_tokens": 128000 }
      ]
    },
    "deepseek-v4.1-flash-1214": {
      "variants": [
        { "model": "small",  "max_context_tokens": 1 },
        { "model": "fast",   "max_context_tokens": 64000 },
        { "model": "stable", "max_context_tokens": 128000 }
      ]
    }
  }
}
```

Kanal model mapping örneği:

```json
{
  "deepseek-v4.1-flash": "wrong-legacy-target",
  "deepseek-v4.1-flash:free": "wrong-legacy-target",
  "deepseek-v4.1-flash-1214": "wrong-legacy-target",
  "fast": "fast-upstream",
  "stable": "stable-upstream"
}
```

Bu örnek kasıtlı olarak eski alias mapping'lerini hatalı hedefler. Combined
akış önce varyantı seçer, sonra mapping'i varyant adına uygular; bu yüzden
`fast → fast-upstream`, `stable → stable-upstream` olur. Eski alias mapping'i
seçilen varyant için kullanılmaz.

### Seçim sırası

1. Public alias üzerinden erişim, token model limiti, grup ve model-window
   kuralları çalışır.
2. İstek bağlamı + ayrılmış çıktı bütçesi hesaplanır.
3. `small` (`max_context_tokens=1`) normal istek için uygun değilse atlanır.
4. `fast` (64k) uygunsa önce denenir.
5. `fast` üzerindeki uygun ve etkin anahtarlar ilk turda birer kez denenir.
6. Retryable sağlayıcı hatası ve politika izin veriyorsa `stable` (128k)
   denenir; onun anahtar turu da aynı kuralla çalışır.
7. Combined varyantlar bitince aynı public ID'yi sunan diğer kanallar, sonra
   genel relay fallback politikası çalışır.
8. Kişisel engelli modeller, membership kısıtları, blocked kanallar ve model
   window limitleri varyant atlamasında da geçerlidir.
9. Nested/self alias ve combined mapping döngüleri reddedilir.

### Protokol replay ve public model rewrite

Test edilen protokoller:

- OpenAI Chat Completions;
- OpenAI Responses;
- Responses SSE;
- Anthropic Messages;
- Gemini `:generateContent`;
- Embeddings.

JSON gövdede model alanı raw `sjson` ile public alias'a yazılır; embedding
replay'i değiştirilemez mapped gövdeyi yeniden oluşturur; Gemini model/action
ayrımı son `:` üzerinden yapılır. Multipart alanlar, dosya byte'ları, alan
sırası ve tekrarları korunur.

### Kanıt

- Oturum kaydı `2992435`: üç alias × altı protokol, mapped fallback/replay/public
  kimlik PASS.
- Bu devam oturumunda:

```powershell
go test -vet=off ./controller -run 'TestCombinedModel' -count=1 -timeout=240s
go test -vet=off ./model -run 'TestCombined' -count=1 -timeout=120s
```

Her iki komut da PASS (`controller` için toplu relay/prompt komutu içinde
`ok ... 5.710s`; model için `ok ... 0.128s`).

---

## 5. Aranabilir prompt model seçici ve MySQL 1406 onarımı

### UI davranışı

- Arka model alanı artık `ComboboxInput` kullanır.
- Arama hem görünen adı (`display_name`) hem de model ID'sini eşleştirir.
- `allowCustomValue=false` olduğundan katalogda olmayan serbest model ID'si
  yazılarak seçilemez.
- Esc, dışarı tıklama, boş sonuç veya katalog yükleme hatası mevcut seçimi
  silmez; kullanıcı aramadan önceki değere döner.
- Klavye ile aşağı/yukarı, Enter, Esc ve aria-* alanları test edilmiştir.
- Prompt metninin başındaki/sonundaki boşluklar ve Unicode karakterler
  korunur; kayıt sırasında `TrimSpace` ile metin yok edilmez. Yalnız boş
  mu? kontrolü `strings.TrimSpace` üzerinden yapılır.

### Uzun prompt sınırı ve migration

- Sınır: **2 MiB UTF-8 byte** (`model.MaxPromptModelSystemPromptBytes`).
- Sınır, prompt model etkin veya devre dışı olsa bile uygulanır.
- Aşımda:
  - create/update veritabanına yazmaz;
  - HTTP `400` döner;
  - hata kodu/mesajı:
    `Prompt model system prompt exceeds the 2 MiB UTF-8 limit.`
- Tam sınır, sınır+1 byte, Unicode ve yalnız whitespace senaryoları test
  edilmiştir.

Şema:

- Açık `type:text` kaldırıldı; GORM artık MySQL için `longtext`,
  SQLite/PostgreSQL için `text` seçer.
- Mevcut MySQL sütunları için dışa aktarılan idempotent migration:

```go
func MigratePromptModelStorage(db *gorm.DB) error
```

Beklenen startup çağrısı:

```go
if err := model.MigratePromptModelStorage(DB); err != nil {
    return fmt.Errorf("migrate prompt model storage: %w", err)
}
```

Güncel çalışma ağacında bu çağrı `model/main.go` içinde görüldü. Ana oturum
startup sırasını ve tam migration sırasını son kez doğrulamalıdır.

### Kanıt

- Oturum kaydı `2998219`: prompt Unicode/boşluk/cache, aşım create/update,
  exact byte boundary ve migration SQLite/idempotency PASS.
- Bu devam oturumunda:

```powershell
go test -vet=off ./controller -run 'TestPromptModel' -count=1 -timeout=240s
go test -vet=off ./model -run 'TestPromptModelStorage' -count=1 -timeout=120s
```

PASS.

Frontend:

```powershell
bun run test src/features/models/components/__tests__/prompt-model-form.test.tsx `
  src/components/ui/__tests__/combobox-input.test.tsx `
  --maxWorkers=1 --testTimeout=20000
```

Sonuç: **2 dosya / 7 test PASS**.

`bunx oxfmt --check` ve `bunx oxlint` ilgili iki dosyada PASS.

---

## 6. Deepgram native ürün desteği

### 6.1 Resmi kaynaklar

- Pre-recorded STT REST:
  `POST https://api.deepgram.com/v1/listen`
  https://developers.deepgram.com/reference/speech-to-text/listen-pre-recorded
- Live STT WebSocket v1:
  `GET /v1/listen`
  https://developers.deepgram.com/reference/speech-to-text/listen-streaming
- Flux STT WebSocket v2:
  `GET /v2/listen`
  https://developers.deepgram.com/reference/speech-to-text/listen-flux
- Read / text intelligence:
  `POST /v1/read`
  https://developers.deepgram.com/reference/text-intelligence/analyze-text
- REST TTS:
  `POST /v1/speak`
  https://developers.deepgram.com/reference/text-to-speech/speak-request
- Streaming TTS WebSocket v1:
  `GET /v1/speak`
  https://developers.deepgram.com/reference/text-to-speech/speak-streaming
- Flux TTS WebSocket v2:
  `GET /v2/speak`
  https://developers.deepgram.com/reference/text-to-speech/speak-flux
- Voice Agent:
  `GET /v1/agent/converse`
  https://developers.deepgram.com/reference/voice-agent/voice-agent
- Callback davranışı:
  https://developers.deepgram.com/docs/callback

### 6.2 Gateway route'ları

Gateway prefix'i `/deepgram` olarak seçildi. Böylece mevcut OpenAI uyumlu
`/v1/audio/*` ve `/v1/speech` yollarıyla çakışmaz. Deepgram SDK/istemcisi için
base URL `https://<gateway>/deepgram` olmalıdır; SDK kendi `/v1/...` yolunu
ekler.

| İstemci yolu | Metot | Deepgram yolu | Ürün |
| --- | --- | --- | --- |
| `/deepgram/v1/listen` | POST | `/v1/listen` | Pre-recorded STT; binary audio veya JSON `{url}` |
| `/deepgram/v1/read` | POST | `/v1/read` | Read text intelligence |
| `/deepgram/v1/speak` | POST | `/v1/speak` | REST TTS |
| `/deepgram/v1/listen` | GET | `/v1/listen` | Live STT WebSocket |
| `/deepgram/v2/listen` | GET | `/v2/listen` | Flux STT WebSocket |
| `/deepgram/v1/speak` | GET | `/v1/speak` | Streaming TTS WebSocket |
| `/deepgram/v2/speak` | GET | `/v2/speak` | Flux TTS WebSocket |
| `/deepgram/v1/agent/converse` | GET | `/v1/agent/converse` | Voice Agent WebSocket |
| `/deepgram/v1/listen?async=true` | POST | `/v1/listen?callback=...` | Gateway kontrollü async STT işi |
| `/deepgram/v1/jobs/:job_id` | GET | — | Kullanıcıya ait async iş sonucu |
| `/deepgram/v1/callbacks/:callback_token` | POST | Deepgram → gateway | Rastgele path token + Basic Auth sağlayıcı callback'i |

Gerekli router kancası:

```go
deepgram := router.Group(
    relayconstant.DeepgramNativePrefix,
    middleware.RouteTag("relay"),
    middleware.SystemPerformanceCheck(),
    middleware.TokenAuth(),
    middleware.ModelRequestRateLimit(),
    middleware.Distribute(),
)
deepgramRelay := func(c *gin.Context) {
    controller.Relay(c, relaycommon.RelayFormatDeepgramNative)
}
deepgram.POST(relayconstant.DeepgramNativeReadV1, deepgramRelay)
deepgram.POST(relayconstant.DeepgramNativeListenV1, deepgramRelay)
deepgram.POST(relayconstant.DeepgramNativeSpeakV1, deepgramRelay)
deepgram.GET(relayconstant.DeepgramNativeListenV1, deepgramRelay)
deepgram.GET(relayconstant.DeepgramNativeListenV2, deepgramRelay)
deepgram.GET(relayconstant.DeepgramNativeSpeakV1, deepgramRelay)
deepgram.GET(relayconstant.DeepgramNativeSpeakV2, deepgramRelay)
deepgram.GET(relayconstant.DeepgramNativeAgentV1, deepgramRelay)

// Kullanıcı iş durumu: TokenAuth gerekir, Distribute/Relay gerekmez.
deepgramJobs := router.Group("/deepgram/v1/jobs", middleware.TokenAuth())
deepgramJobs.GET("/:job_id", controller.GetDeepgramAsyncJob)

// Deepgram sunucudan sunucuya çağırır; gateway kullanıcı tokeni taşımaz.
// Yetki, rastgele path token + Basic Auth secret hash'i ile yapılır.
deepgramCallbacks := router.Group("/deepgram/v1/callbacks")
deepgramCallbacks.POST("/:callback_token", controller.DeepgramNativeCallback)
```

Async işler için yeni tablo migration kancası:

```go
if err := DB.AutoMigrate(&model.DeepgramAsyncJob{}); err != nil {
    return fmt.Errorf("migrate deepgram async jobs: %w", err)
}
```

Ayrıca async callback'lerin dışarıdan erişilebilir HTTPS origin'i için:

```text
DEEPGRAM_CALLBACK_BASE_URL=https://api.example.com
```

31 Aralık merkezi entegrasyonunda sekiz native yolun tamamı
`router/relay-router.go` içinde `TokenAuth`, model rate limit ve `Distribute`
ile bağlandı. Callback dağıtım grubunun dışındadır; job GET ayrı `TokenAuth`
kullanır. `DeepgramAsyncJob`, normal ve hızlı migration listelerinde yer alır.
Gerçek `SetRouter` ile callback/job, startup/restart ve erişim testleri de
çalıştırıldı; yukarıdaki ekleme örnekleri artık entegrasyon talimatı değil,
uygulanan sözleşmenin tarihsel açıklamasıdır.

### 6.3 Model, auth ve query kuralları

- Gateway istemci auth'u mevcut `TokenAuth` + token/model erişim zinciridir.
- Deepgram upstream auth'u kanal anahtarıyla şu şekilde kurulur:

```http
Authorization: Token <channel key>
```

- Gateway routing modeli her istekte query `model` parametresinden alınır.
  Binary audio gövdede JSON model alanı yoktur; bu yüzden query zorunludur.
- `middleware/getModelRequest`, Deepgram native yollar için gövdeyi parse
  etmeden önce query modelini okur. Binary audio bu sayede bozuk JSON olarak
  yorumlanmaz.
- Model mapping normal kanal mapping zinciriyle yapılır:
  - `window-chat → nova-3`;
  - Flux testinde `window-chat → flux-general-en`;
  - TTS testinde `window-chat → aura-2-thalia-en`.
- Read endpoint'inde sağlayıcının model query parametresi yoktur; gateway
  routing modeli upstream query'den kaldırılır.
- Listen/Speak için gateway `model` parametresi kaldırılıp yerine map'lenmiş
  upstream modeli yazılır.
- Diğer tüm bilinen/bilinmeyen query parametreleri (tag, punctuate, encoding,
  sample_rate, sentiment vb.) çoklu değerleriyle korunur.
- İstemcinin kendi callback URL'sini verdiği `callback` / `callback_method`
  parametreleri **400 ile reddedilir**. Gateway yalnızca `async=true`
  parametresini kabul eder; bu parametre Deepgram query'sinden silinir ve
  sağlayıcı callback URL'si gateway tarafından üretilir.

### 6.4 İstek/yanıt sınırları

| Sınır | Değer |
| --- | --- |
| JSON/text gövde | 2 MiB |
| Binary audio/video gövde | 32 MiB |
| HTTP upstream yanıtı | 32 MiB |
| Query string | 8 KiB |
| Query parametre sayısı | 64 |
| Tek query değeri | 2 KiB |
| REST Speak metni | 2.000 Unicode rune |
| HTTP upstream timeout | 5 dakika |
| URL snapshot timeout | 30 saniye |
| WebSocket oturum üst sınırı | 1 saat |
| WebSocket frame üst sınırı | 32 MiB |
| WebSocket write deadline | 10 saniye |

Aşımda sağlayıcıya istek gönderilmeden önce 400/413 sınıfı hata üretilir.

### 6.5 URL audio/text ingestion

Deepgram'ın JSON `{ "url": "..." }` isteği doğrudan sağlayıcıya URL olarak
bırakılmaz. Gateway önce URL'yi korumalı fetch istemcisiyle snapshot alır:

- Yalnız `http`/`https`;
- SSRF koruması ve DNS/dial doğrulaması mevcut site ayarlarına göre;
- redirect doğrulaması aynı korumalı istemci üzerinden;
- URL'ye gateway/kanal kimlik bilgisi gönderilmez;
- Read URL içeriği 2 MiB ile sınırlanır ve `{ "text": "..." }` olarak yeniden
  paketlenir;
- Listen URL içeriği 32 MiB ile sınırlanır ve binary audio olarak upstream'e
  gönderilir;
- alınan içerik türü korunmaya çalışılır; yoksa audio için `audio/mpeg`
  varsayılanı kullanılır.

### 6.6 HTTP taşıma

- İstek gövdesi `BodyStorage` üzerinden byte-for-byte okunur.
- Binary Listen isteğinde `Content-Type` korunur.
- JSON Read/Speak istekleri olduğu gibi iletilir.
- Upstream 2xx dışı yanıtta gövde sınırlı okunur ve mevcut retry/status
  politikasının kullanabilmesi için `NewAPIError` üretilir.
- Başarılı yanıtın `Content-Type`'ı korunur; gövde 32 MiB ile sınırlı okunur.
- Başarılı HTTP yanıtından sonra flat ücret settle edilir ve consume logu
  yazılır.

### 6.7 WebSocket yaşam döngüsü

- Upstream dial context-aware'dır; proxy yapılandırması fail-closed alınır.
- HTTP/HTTPS proxy için `http.ProxyURL`; SOCKS4/5 için context dialer
  kullanılır.
- Managed proxy/key lease normal `AcquireRelayProxy` zincirinden alınır;
  desteklenmeyen worker proxy taşıması native WebSocket için sessizce bypass
  edilmez, hata döner.
- Upstream handshake başarılı olduktan sonra istemci WebSocket'i upgrade edilir.
- İki yönlü pump aynı frame tipini ve byte'ları iletir; içerik dönüştürülmez.
- Her iki pump da bitince context iptal edilir, her iki bağlantı kapatılır ve
  goroutine'ler `WaitGroup` ile beklenir.
- İstemci ayrılırsa client read pump biter, upstream kapatılır; test upstream
  handler'ın da kapandığını doğrular.
- Upgrade sonrası replay yoktur; WebSocket isteği ikinci kez sağlayıcıya
  gönderilmez.
- 1 saatlik oturum deadline ve frame limitleri uygulanır.

### 6.8 Faturalama ve model window

Native ürünler token bazlı değildir. Bu yüzden:

- Model için açık `ModelPrice` (USD/istek veya USD/WebSocket oturumu)
  gereklidir.
- Fiyat yoksa native istek upstream'e gönderilmeden 400 döner.
- Ücret formülü:

```text
quota = checked_quota_from_float(
  ModelPrice × QuotaPerUnit × GroupRatio × OtherRatios()
)
```

`OtherRatios` içinde kanal fiyat çarpanı dahil tüm mevcut oranlar vardır.
Dönüşüm `common.QuotaFromFloatChecked` ile yapılır; taşma/NaN denetimi
`RelayInfo.QuotaClamp` üzerinden loglanır.

- Sahte prompt/completion/audio token üretilmez; consume logundaki token
  alanları sıfırdır.
- HTTP'de başarılı yanıt sonrası settle edilir.
- Listen/Speak WebSocket'lerinde upstream handshake kabul edilir edilmez flat
  oturum ücreti settle edilir. Voice Agent'ta ise ücret, ilk `Settings`
  mesajı doğrulanıp upstream'e iletildikten sonra settle edilir; geçersiz
  Settings veya Settings iletim hatası ön provizyonu iade eder.
- İstemci daha sonra bağlantıyı kapatırsa kabul edilmiş oturum ücretlendirilir.
- Upstream handshake öncesi hata olursa ön provizyon genel refund zinciriyle
  iade edilir. Test, başarısız handshake ve geçersiz Voice Agent Settings
  sonrası kullanıcı kotasının `1.000.000` seviyesinde kaldığını doğrular.
- Model window kuralları için native istek token boyutu bildirmez; bu nedenle
  `ReserveTaskWindows` benzeri muhafazakâr rezervasyon kullanılır: kuralın
  izin verdiği kalan istek/giriş/çıkış/toplam boyutları rezerve edilir. Başarılı
  native oturum bilinmeyen kullanımı geri iade etmez.

### 6.9 Voice Agent güvenlik sınırı

`GET /deepgram/v1/agent/converse` şu anda şu sözleşmeyle çalışır:

- Upstream adresi resmi `wss://agent.deepgram.com/v1/agent/converse`
  üzerinden kurulur. Kanal tabanı `api.deepgram.com` ise host otomatik olarak
  `agent.deepgram.com` yapılır; operator tarafından tanımlı loopback/self-host
  tabanı test/uyumluluk için korunur. İstemciden upstream host, endpoint,
  header veya credential alınmaz.
- Gateway routing/faturalama modeli yine query `model` üzerindendir; bu query
  Voice Agent upstream'ine iletilmez. Asıl ajan model seçimi resmi `Settings`
  mesajının `agent.listen/think/speak` alanlarındadır.
- İlk istemci mesajı JSON `type=Settings`, `audio` ve `agent` içermek
  zorundadır. İlk mesaj 15 saniye içinde gelmez, binary/bozuk JSON gelirse
  veya politika ihlali varsa oturum kapatılır; flat ücret settle edilmez ve
  ön provizyon iade edilir.
- `Settings` ve sonraki tüm text istemci mesajları için izinli mesaj tipleri
  denetlenir. `endpoint`, `headers`, `credentials`, `api_key`,
  `secret_access_key`, `session_token`, `access_key_id` alanları recursive
  olarak reddedilir. Bu; kullanıcının kendi LLM/webhook endpoint'ini veya
  özel header/credential'ını gateway kanal anahtarıyla başka bir domaine
  göndermesini engeller.
- `experimental:true` bu gateway'de kapalıdır. Resmi olarak belgelenmemiş
  deneysel davranış etkinleştirilmez.
- Geçerli `Settings` upstream'e iletildikten sonra flat Voice Agent oturum
  ücreti settle edilir. Sonraki kesinti, istemci ayrılması veya sağlayıcı
  hatası kabul edilmiş oturumu geri ücretlendirmez.
- İstemci ve upstream pump'ları 32 MiB frame sınırı, 1 saatlik oturum
  deadline, 10 saniyelik write deadline ve `WaitGroup` ile kapatılır.

Bu uygulama Deepgram'in yönettiği STT/Think/TTS sağlayıcılarını şeffaf
olarak iletir. İkincil sağlayıcıların kendi anahtarları, özel Think endpoint'i,
sunucu tarafı function-call endpoint'i veya kullanıcı tarafından sağlanan
AWS/LLM credential'ı desteklenmez; resmi şema bu alanları tanımlasa bile
gateway güvenlik/sahiplik/faturalama sözleşmesi kurulmadan bu alanlar reddedilir.

### 6.10 Gateway kontrollü async callback

Kullanıcının rastgele bir callback URL'si vermesine izin verilmez. Async akış:

1. İstemci, binary audio veya JSON gövdesiyle
   `POST /deepgram/v1/listen?model=...&async=true` çağırır.
2. Gateway `deepgram_async_jobs` tablosunda kullanıcıya ait pending iş
   oluşturur.
3. Gateway rastgele `job_id`, callback path token ve Basic secret üretir.
   Callback path token ve secret yalnız SHA-256 digest olarak saklanır;
   `job_id` iş kimliğidir. Ham callback kimlik bilgileri log'a yazılmaz.
4. Gateway Deepgram'a şu biçimde bir callback URL'si verir:

```text
https://<DEEPGRAM_CALLBACK_BASE_URL>/deepgram/v1/callbacks/<callback_token>
```

URL'nin kullanıcı bilgisinde `job_id:<callback_secret>` Basic kimliği vardır.
Deepgram resmi callback dokümanındaki Basic Auth önerisi kullanılır.
5. Upstream 2xx gövdesindeki geçerli string `request_id` doğrulanıp pending
   işe kalıcı olarak bağlandıktan sonra gateway flat ücreti bir kez settle
   eder; istemciye `202` + `job_id` döner. Sayısal/bozuk/kimlik bilgisi yansıtan
   yanıt kabul sayılmaz. Belirsiz transport/bozuk submit yanıtı otomatik
   yeniden gönderilmez; sağlayıcı reconciliation gerektirebilir.
6. Deepgram callback'i `POST /deepgram/v1/callbacks/:callback_token`
   adresine yapar. Gateway path token hash'i ile işi bulur, Basic Auth
   kullanıcı adının `job_id` ve secret hash'inin eşleştiğini doğrular.
7. Callback gövdesi en fazla 32 MiB ve geçerli JSON olmalıdır. İş zaten
   terminalse Deepgram yeniden denemesi için `200` döner; sonuç tekrar
   yazılmaz/ücretlendirilmez.
8. İstemci `GET /deepgram/v1/jobs/:job_id` ile aynı kullanıcı ve aynı API
   token'ına bağlı işini okur. Yanıt `private, no-store` olur; iç DB kimlikleri
   ve callback digest'leri gösterilmez. `DeepgramAsyncRetention=72h` sorguda
   uygulanır; saatlik auth-artifact cleanup süresi dolan satırları fiziksel siler.

Callback güvenlik sınırları:

- `DEEPGRAM_CALLBACK_BASE_URL` üretimde HTTPS olmalıdır; test/loopback için
  HTTP kullanılabilir.
- Callback endpoint'i TokenAuth taşımaz; yetki rastgele path token + Basic
  secret kombinasyonundadır. Bu değerler Deepgram dışındaki istemciye
  dönülmez.
- Callback sonucu için ek ücret veya ikinci provizyon yoktur.
- Deepgram'in 10 kez/30 saniye arayla yeniden denemesi idempotent karşılanır.
- Callback gövdesindeki `err_code`/`err_msg` işi `failed` yapar; sağlayıcı
  tarafından kabul edilmiş iş için gateway otomatik iade yapmaz. İade/itiraz
  ayrı bir operasyonel politika gerektirir.
- Kullanıcının kendi callback URL'sine kör yönlendirme, kimlik doğrulamasız
  webhook veya genel callback proxy'si yoktur. Bu protokolün doğrulaması path
  token + HTTP Basic Auth'tur; ayrıca sağlayıcı dijital imzası varmış gibi
  raporlanmaz.
- `DEEPGRAM_CALLBACK_BASE_URL` yalnız HTTPS veya HTTP loopback olabilir;
  userinfo/query/fragment/raw path reddedilir. Upstream redirect takip edilmez.
  Reverse proxy ve erişim günlükleri callback path token'ını ve query'leri
  saklamamalıdır; uygulama logger'ı bunları maskeler/kaldırır.

### 6.11 Diğer belge sınırları

- **Translation / `instructions` / `stream_format`:** İndirilen resmi
  OpenAPI anahtar aramasında ve ilgili sayfalarda bu alanlar için doğrulanmış
  genel sözleşme bulunamadı. Gateway bunlar için sahte UI/destek iddiası
  üretmez. Ham gövde/query geçirgenliği nedeniyle sağlayıcının güncel olarak
  kabul ettiği alanlar iletilebilir; ancak bu alanlar için ayrı test,
  doğrulama veya destek garantisi verilmez.
- **Canlı Deepgram entitlement:** Bu ortamda gerçek Deepgram/ NVIDIA
  kimlik bilgisi yoktur. Tüm Deepgram doğrulamaları loopback HTTP/WebSocket
  sağlayıcı fixture'ları iledir; canlı kota, model erişimi, ses kalitesi,
  gerçek kesinti ve provider faturalaması doğrulanmamıştır.

### 6.12 Deepgram testleri

`controller/deepgram_native_test.go` içindeki 15 test:

1. Read seçeneklerini, mükerrer tag'leri, `sentiment=false` değerini ve Token
   auth'u korur; 100 quota ücretler, token yazmaz.
2. Binary Listen gövdesini ve `audio/wav` Content-Type'ını korur;
   `window-chat → nova-3` mapping'ini doğrular.
3. v2 Listen WebSocket frame iletir, istemci kapanınca upstream'i kapatır.
4. REST Speak metin/audio aktarımını ve mapping'i doğrular.
5. v1 Speak WebSocket metin→binary frame aktarımını ve kapanışı doğrular.
6. Kullanıcı callback parametresini upstream çağrısı olmadan reddeder.
7. 32 MiB üstü audio gövdesini upstream çağrısı olmadan reddeder.
8. Açık ModelPrice yoksa isteği reddeder.
9. Listen JSON URL'sini korumalı snapshot üzerinden binary olarak iletir.
10. WebSocket handshake hatasında ön provizyonu iade eder.
11. Voice Agent Settings/KeepAlive/audio frame akışını ve upstream
    kapanışını doğrular.
12. Voice Agent özel `think.endpoint` + header içeren Settings'i iletmeden
    reddeder ve ön provizyonu iade eder.
13. Voice Agent oturum ortasında gelen özel endpoint'li `UpdateThink`
    mesajını politika doğrulayıcısının reddettiğini doğrular.
14. Gateway kontrollü async callback işini `202 → callback → job success`
    yaşam döngüsüyle ve tek 100 quota ücretiyle doğrular.
15. Callback endpoint'inde yanlış Basic secret'ı 401 ile reddeder; doğru
    secret ile callback'in işi terminal yaptığını doğrular.

Komut:

```powershell
go test -vet=off ./controller -run '^TestDeepgramNative' -count=1 -timeout=120s
```

Sonuç (15 test, son tekrar):

```text
ok github.com/QuantumNous/new-api/controller 1.050s
```

Ayrıca `go test -vet=off ./model -run 'TestPromptModelStorage|TestCombined'`
ve `go test -vet=off ./relay/helper ./relay/common` PASS; `go vet` ilgili
paketlerde PASS. `go build ./...`, eşzamanlı ödeme çalışmasının
`model.GetUserCryptoDeposits` imzasıyla çağrısını geçici olarak uyumlu
hale getiren yerel bir doğrulama sırasında PASS aldı; ilgili olmayan
`controller/crypto_topup.go` değişikliği geri alındı. Teslim anında ağaçtaki
ilgili olmayan güncel uyumsuzluk:

```text
controller/crypto_topup.go:255: not enough arguments in call to
model.GetUserCryptoDeposits; have (int,int,int), want (int,int,int,string)
```

Bu hata Deepgram dosyalarından değil, başka bir ajanın ödeme/crypto
değişikliğinden kaynaklanır; ana oturumun birleştirme sırasında çağrı/imza
uyumunu tamamlaması gerekir.

İlk başarısız çalıştırmada üç route testi `Model name not specified` /
`bad handshake` ile FAIL idi. Kök neden, `getModelRequest` özel native yolu
tanımadan önce query modelini okumamasıydı. Düzeltme sonrası test altyapısında
eksik token satırı ve WebSocket pump kapanış kilidi de FAIL→fix→PASS
döngüsünde ayrıca doğrulandı.

---

## 7. Doğrulama özeti

Bu devam oturumunda çalıştırılan komutlar:

```powershell
go test -vet=off ./controller -run '^TestDeepgramNative' -count=1 -timeout=120s
# ok (15 test; 1.050s)

go test -vet=off ./relay/helper ./relay/common ./middleware -count=1 -timeout=120s
# ok

go test -vet=off ./controller `
  -run 'TestDeepgramNative|TestDeepgram|TestModelWindow|TestRelayBootstrapChannelPricesCacheReadAndWrite|TestRelayNeutralRetryDoesNotInheritPreviousChannelDiscount|TestRelayPendingAttemptRefreshesChannelPrice|TestRelayPromptChannelDiscountUsesVisibleBillingModel' `
  -count=1 -timeout=180s
# ok

go test -vet=off ./controller `
  -run 'TestCombinedModel|TestPromptModel|TestRelaySilentStream|TestRelayPartialStream|TestRelayClientDisconnect|TestRelayMultiKey|TestRelayTaskMultiKey|TestAdvanceFallback|TestClassifyRelayAttempt' `
  -count=1 -timeout=240s
# ok 5.710s

go test -vet=off ./model -run 'TestPromptModelStorage|TestCombined' -count=1 -timeout=120s
# ok

go build ./...
# PASS

go vet ./controller ./middleware ./relay/helper ./relay/common ./relay/constant ./dto
# PASS

git diff --check
# PASS (yalnız satır sonu uyarıları)
```

Frontend:

```powershell
bun run test src/features/models/components/__tests__/prompt-model-form.test.tsx `
  src/components/ui/__tests__/combobox-input.test.tsx `
  --maxWorkers=1 --testTimeout=20000
# 2 dosya / 7 test PASS

bunx oxfmt --check src/features/models/components/drawers/model-mutate-drawer.tsx `
  src/components/ui/combobox-input.tsx
# PASS

bunx oxlint --no-ignore -c .oxlintrc.json `
  src/features/models/components/drawers/model-mutate-drawer.tsx `
  src/components/ui/combobox-input.tsx
# PASS / yeni hata yok
```

Genel `bun run typecheck` bu devam oturumunda şu dosyalardaki eşzamanlı
fiyatlandırma çalışması hataları nedeniyle tam yeşil değildir:

- `src/features/pricing/components/model-details.tsx:1505,1509` — `model`
  null olabilir;
- `src/features/pricing/index.tsx:99,105` — `vendor` alanı `string | string[]`
  iken router arama şeması `string` bekliyor.

Bu hatalar bu görevin prompt/combobox dosyalarında değildir; ana oturumun
fiyatlandırma/frontend birleştirmesi sırasında ele alınmalıdır. Prompt ve
combobox dosyaları typecheck çıktısında hata üretmemiştir.

MySQL ve PostgreSQL migration çalıştırması için bu ortamda
`TEST_MYSQL_DSN` / `TEST_POSTGRES_DSN` yoktur; migration yalnız SQLite,
dialect şeması ve idempotency testleriyle doğrulandı.

---

## 8. Çeviriler

Yeni/ilgili sekiz dil metni:

`docs/round6-relay-translations.json`

Diller: `en`, `tr`, `zh`, `zh-TW`, `fr`, `ru`, `ja`, `vi`.

Dosya prompt seçici, sistem promptu doğrulaması ve 2 MiB aşım mesajını
içerir. Ana oturum bunları `web/src/i18n/locales/*.json` ve gerekirse
`static-keys.ts` ile birleştirmelidir. Güncel çalışma ağacında prompt
anahtarlarının çoğunun locale dosyalarında zaten bulunduğu görüldü; 2 MiB
aşım mesajının dinamik çeviri anahtarı olarak ayrıca eklenmesi gerekir.

---

## 9. Ana oturuma devir notları

- Ortak router, migration, locale ve static-key dosyalarındaki eşzamanlı
  değişiklikler korunmalıdır.
- Fiyatlandırma ile ilgili `types/price_data.go`, `relay/helper/price.go`,
  `relay/relay_task.go` ve `controller/relay.go` içindeki task-loop
  `channel_discount` sıfırlama değişiklikleri bu görev tarafından
  geri alınmadı.
- Native Deepgram fiyatlandırması bilinçli olarak `ModelPrice` + oran
  çarpanı kullanır; token bazlı fiyatlandırma veya sahte usage eklenmedi.
- Merkezi route/migration/locale, native callback/job ve 72 saat retention
  entegrasyonu tamamlandı. Geçici ortak derleme/typecheck hataları tarihsel
  koşumlardır; güncel Go/frontend doğrulaması ve Git teslimi ana kabul kaydında
  izlenir.
- Canlı Deepgram/NVIDIA erişimi ve gerçek MySQL/PostgreSQL migration runtime
  kabulü halen yoktur. Accepted upstream ID sonrasındaki terminal callback
  hatası otomatik ücret iadesi yapmaz; belirsiz submit ve itirazlar ayrı
  reconciliation/operasyon süreci gerektirir.
