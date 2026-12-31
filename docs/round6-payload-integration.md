# Round 6 — Studio auth, archive, payload media and channel-test integration

> **31 Aralık 2026 merkezi entegrasyon notu:** Ortak router, normal/hızlı
> migration ve sekiz locale/static-key birleştirmesi ana çalışma ağacında
> tamamlandı. Aşağıdaki ajan teslimine ait “ekleyin”, “ana oturumda kaldı” ve
> geçici derleme/typecheck engeli kayıtları teslim anının tarihsel kaydıdır;
> güncel açık iş listesi değildir. Son doğrulama ve gerçek erişim sınırları için
> [Round 6 kabul kaydı](ROUND6-ACCEPTANCE-2026-12-30.md) esas alınır.
> Yerel fixture sonucu canlı sağlayıcı veya production kabulü sayılmaz.

**Merkezi sonuç:** `LogPayloadRecord` migration'ı, kullanıcıya özel medya route'u
ve gerçek Relay/RelayTask capture hook'ları bağlandı. 270 KiB agentic gövdede
beş sağlanan mesaj, Whisper WAV playback, PNG decode, SSE audio, opt-out,
iptal/Discord exclusion, public video task bağlantısı ve private cache kabulü
yapıldı. Kanal testi pending iptal ve uzun medya bütçeleri bağlıdır. Production
Studio 401'in deployed header/proxy nedeni, canlı WebSocket medya ve geçmişte
saklanmamış IP/payload bu kabulün dışında kalır.

Kapsam: **R6-19, R6-20, R6-21, R6-23**; görev `156` / alt görev `178`.

Bu belge, korunması istenen ortak dosyalarda ana oturumun yapacağı birleştirmeyi tarif eder. Bu ajan aşağıdaki korumalı dosyaları **düzenlemedi**:

- `controller/relay.go`
- `router/api-router.go`
- `model/main.go`
- `main.go`
- genel `web/src/i18n/locales/*.json` ve `static-keys.ts`
- `service/discordbot/**`
- Compose / privileged / host-network değişiklikleri

Çalışma ağacında bu ortak dosyaların başka ajanlar/ana oturum tarafından değiştirilmiş sürümleri olabilir. Aşağıdaki satır numaraları bu teslimin bakıldığı güncel ağaçtaki konumları gösterir; birleştirme sırasında bağlamı ve mevcut değişiklikleri koruyun.

---

## 1. R6-19 — Studio video gateway authentication

### 1.1 Üretilen davranış

Studio video isteği artık kalıcı/genel API anahtarı istemeden dashboard oturumuyla çalışır:

1. Tarayıcı, ortak Axios istemcisi üzerinden `Authorization: Bearer <dashboard access token>` ve `withCredentials: true` gönderir.
2. `POST /pg/videos/generations` rotası mevcut `middleware.UserAuth()`, `middleware.WalletTransferGuard()` ve `middleware.Distribute()` zincirini kullanır.
3. `PlaygroundVideo`, erken kimlik kontrolüyle:
   - oturum kimliği yoksa,
   - oturum kullanıcısı Gin `id` ile uyuşmuyorsa,
   - istek bir API/PAT token bağlamıyla geliyorsa (`use_access_token`),
   - forged/internal worker işareti dışarıdan geliyorsa

   sağlayıcıya gitmeden önce `401 {"error":"Authentication required","error_code":"unauthorized"}` döner.
4. Geçerli dashboard oturumunda, relay için geçici token bağlamı oluşturulur; bu token istemciye verilmez, yanıtta/DB'de reusable API token olarak saklanmaz.
5. Asenkron Studio isteği kabul edildikten sonra dashboard bağlantısı kapansa bile worker `context.WithoutCancel(...)` ile sınırlı bir submission bütçesinde çalışır; `studio_items` ve task sahibi `user_id` üzerinden geri bulunur.
6. Task ve medya okuma yolları sahibi kontrolü yapar:
   - sahibi olmayan kullanıcı başkasının task/history/content kaydını göremez;
   - sahibi kullanıcı bekleyen task için content endpoint'inde auth yerine pending-task hatası alır;
   - başka hesap aynı content ID için `404` alır.

### 1.2 Mevcut route ve kod konumları

Route zaten `router/relay-router.go` içinde:

```go
playgroundRouter := router.Group("/pg")
playgroundRouter.Use(middleware.RouteTag("relay"))
playgroundRouter.Use(middleware.SystemPerformanceCheck())
playgroundRouter.Use(middleware.UserAuth(), middleware.WalletTransferGuard(), middleware.Distribute())
{
    playgroundRouter.POST("/chat/completions", controller.Playground)
    playgroundRouter.POST("/images/generations", controller.PlaygroundImages)
    playgroundRouter.POST("/videos/generations", controller.PlaygroundVideo)
}
```

Video content route `router/video-router.go` içinde mevcuttur:

```go
videoProxyRouter := router.Group("/v1")
videoProxyRouter.Use(middleware.RouteTag("relay"))
videoProxyRouter.Use(middleware.TokenOrUserAuth())
{
    videoProxyRouter.GET("/videos/:task_id/content", controller.VideoProxy)
}
```

Studio history route'ları `router/api-router.go` içindedir:

```go
apiRouter.GET("/studio/items", middleware.UserAuth(), controller.GetStudioItems)
apiRouter.PUT("/studio/items", middleware.UserAuth(), controller.PutStudioItems)
apiRouter.DELETE("/studio/items/:id", middleware.UserAuth(), controller.DeleteStudioItem)
```

Kilit uygulama noktaları:

- `controller/playground.go:222` — `PlaygroundVideo` erken oturum/sahip/token kontrolü.
- `controller/playground.go:386-397` — geçici relay token'ı; `SetupContextForToken` hatası artık `500` yerine güvenli JSON ile döner.
- `controller/studio_generation.go:147-170` — detached worker: Gin keys kopyası, body'nin ayrı byte kopyası, `context.WithoutCancel`, worker işareti ve cleanup.
- `controller/video_proxy.go` — mevcut video content sahiplik/SSRF ve watermark akışı; bu dosya bu ajanın değildir, başka ajan değişiklikleri korunmuştur.

### 1.3 Sağlayıcı 401'i gateway 401'i değildir

Gateway kimlik reddi yalnızca `PlaygroundVideo` içindeki erken kontroldür ve sağlayıcıya istek gitmez. Geçerli oturum sağlayıcıya ulaştıktan sonra sağlayıcının kendi `401 invalid_api_key` yanıtı relay/task hata zarfı olarak iletilir. Yeni regresyon bu iki durumu ayırır:

- gateway oturum reddi: `error_code = "unauthorized"`;
- sağlayıcı reddi: sağlayıcı mesajı gövde içinde görünür, gateway'in `unauthorized` kodu eklenmez ve provider çağrısı sayılır.

### 1.4 Üretim olayı hakkında sınır

Yerel gerçek zincir (`CreateLoginSession → UserAuth → WalletTransferGuard → Distribute → PlaygroundVideo → RelayTask → loopback Aepi`) provider'a kadar ulaşmıştır. Buna rağmen üretimdeki `"Authentication required"` olayının kök nedeni bu çalışmada yeniden üretilemedi. Bu yüzden şu iddia edilmez:

- üretimdeki kesinti bu guard ile kesin olarak düzelmiştir;
- üretimde çerez/domain, reverse proxy `Authorization` başlığı, eski binary/route veya farklı bir middleware katmanı sorun çıkarmıyor.

Üretim doğrulamasında aynı request ID için şu alanlar toplanmalıdır: gelen `Authorization` başlığının varlığı (değer değil), cookie/session durumu, `use_access_token`, Gin `id/session_id/auth_version/session_version`, route'un yeni binary'de olup olmadığı, provider çağrısı ve upstream status.

---

## 2. R6-20 — Arşiv format seçici ve saklanmış IP

### 2.1 UI

`web/src/features/user-detail/components/user-archive-download.tsx` artık özel/yerel açılır liste kullanmaz. Ortak Base UI `@/components/ui/select` bileşeni kullanılır:

```tsx
<Select value={format} disabled={mutation.isPending} onValueChange={...}>
  <SelectTrigger id={formatId} className="w-full">
    <SelectValue>{format.toUpperCase()}</SelectValue>
  </SelectTrigger>
  <SelectContent>
    <SelectItem value="zip">ZIP</SelectItem>
    <SelectItem value="tar">TAR</SelectItem>
    <SelectItem value="tar.gz">TAR.GZ</SelectItem>
  </SelectContent>
</Select>
```

Bu; portal, klavye, odak yönetimi, modal/katman ve dar ekran davranışını sitenin geri kalanıyla aynı yapar. ZIP/TAR/TAR.GZ desteği ve `AbortController` ile indirme iptali korunur.

### 2.2 Yetki ve içerik

Arşiv endpoint'i `GET /api/user/:id/archive?format=zip|tar|tar.gz` ve `controller.DownloadUserArchive` şu kontrolleri uygular:

- `authz.UserRead`
- `authz.LogRead`
- çağrı rolünün hedef kullanıcı rolünden **kesin olarak yüksek** olması (`role <= user.Role` reddedilir)
- tek ve geçerli format parametresi; RAR/7Z veya çoklu format yok.

Arşiv içindeki usage TXT satırı (`service/user_archive.go`):

```go
ip := log.IP
if strings.TrimSpace(ip) == "" {
    ip = "Not retained"
}
// ...
fmt.Fprintf(..., "IP: %s\n", ip)
```

Kural:

- DB'de saklanan gerçek `logs.ip` değeri olduğu gibi yazılır;
- boşsa geçmiş başka kayıttan/tahminle IP üretilmez; `IP: Not retained` yazılır;
- `model.Log.Ip` / saklanan alan değiştirilmez.

Arşiv; sırları, kimlik bilgilerini, token'ları, özel gateway prompt/fallback verisini ve başka hesaba ait payload'ları hariç tutmaya devam eder. Payload'lar ayrı English TXT olarak yazılır; manifest eksik/redacted/truncated kapsamı açıklar.

---

## 3. R6-21 — Tam geçmiş ve güvenli multimedya payload deneyimi

### 3.1 Yakalama sınırları

`service/log_payload_capture.go` içindeki sabitler:

```go
LogPayloadRequestMaxBytes = 24 << 20 // ham istek
LogPayloadTextMaxBytes    = 8 << 20  // sanitize edilmiş metin
LogPayloadAssetMaxBytes   = 8 << 20  // tek asset
logPayloadMediaMaxBytes   = 16 << 20 // toplam asset
logPayloadMediaMaxCount   = 8
```

Response tee sınırı da 8 MiB'dir. Bu sınırlar aşılırsa:

- kısmi JSON/SSE belgeleri tam belge gibi gösterilmez;
- `response_size_limit`, `request_size_limit`, `request_text_limit`, `media_size_limit`, `media_count_limit` gibi ayrı notice üretilir;
- truncated JSON/SSE response persist edilmez;
- medya asset'i sınır aşımında yazılmaz veya temizlenir.

### 3.2 Geçmiş ve protokol kapsamı

Yakalayıcı; OpenAI Chat, Responses, Claude/Gemini dönüşümleri, tool call/result sıraları, multipart alanları ve mevcut alias'lar için sağlanan mesaj dizisini korur. Yeni istekte **sağlanmış** geçmiş saklanır/gösterilir; tarihsel olarak yakalanmamış veya kesilmiş geçmiş yeniden üretilmez.

UI:

- `log-payload-section.tsx` tam retained request JSON, system prompt, messages, reasoning, response/error ayrımı ve kopyalama/indirme gösterir;
- `log-payload-notices.tsx` eksik yakalama, redaction, truncation, medya sınırı ve tarihsel eksiklik bildirimlerini gösterir;
- capture version `< 2` kayıtlar için:
  > Historical capture may be incomplete. Missing history or live media cannot be reconstructed.

### 3.3 Multipart Whisper ve medya

`CaptureRelayLogRequest` içerik tipine göre:

- `multipart/*`: alanları ve dosya parçalarını bounded multipart reader ile okur; `file` parçası gerçek ses/video/resim olarak asset'e yazılır;
- `audio/*`, `video/*`, `image/*`: ham gövdeyi doğrudan medya asset'i olarak yakalar;
- JSON içindeki `data:` URL/base64 ve bilinen URL alanları:
  - base64/data içeriğini decode edip private asset olarak yazar;
  - uzak URL'yi yalnızca persistence worker içinde, SSRF/DNS-pin kontrolleriyle ve provider kimlik bilgisi olmadan snapshot'lamaya çalışır;
  - kullanıcı/şifre, özel IP, DNS rebinding, güvenli olmayan TLS ve izin verilmeyen portlar reddedilir.

Asset yolu:

```text
uploads/log_payloads/_media/<sha256(requestID)>/<32 hex assetID>.bin
```

Manifest payload JSON/DB içinde kalır. İstemciye dosya yolu veya key gönderilmez.

### 3.4 Yetkili medya endpoint'i

Yeni controller: `controller/log_payload_media.go`

```go
func GetLogPayloadMedia(c *gin.Context)
```

Akış:

1. `resolveAuthorizedLogForPayload(c)` logu bulur.
2. Pozitif kullanıcı kimliği gerekir.
3. Sahip değilse admin + `authz.LogRead` gerekir; aksi halde `403`.
4. Payload manifest yüklenir.
5. Yalnızca manifestteki ve `retained` durumundaki asset ID kullanılır.
6. `OpenLogPayloadMedia` asset ID regex, boyut, regular file, symlink ve manifest boyut eşleşmesi yapar.
7. Yanıt güvenli başlıklarla verilir:
   - `X-Content-Type-Options: nosniff`
   - `Content-Security-Policy: default-src 'none'; sandbox`
   - `Cross-Origin-Resource-Policy: same-origin`
   - `Referrer-Policy: no-referrer`
   - `Cache-Control: private, no-store`
   - dosya/indirme için `Content-Disposition: attachment`; medya için `inline`.

Eksik route entegrasyonu — `router/api-router.go` içinde mevcut payload route'larının yanına ekleyin:

```go
logRoute.GET("/:id/payload", middleware.UserAuth(), controller.GetLogPayload)
logRoute.GET("/:id/payload/download", middleware.UserAuth(), controller.DownloadLogPayload)
// YENİ:
logRoute.GET("/:id/payload/media/:asset_id", middleware.UserAuth(), controller.GetLogPayloadMedia)
logRoute.GET("/payloads/stats", middleware.RootAuth(), controller.GetLogPayloadStats)
logRoute.DELETE("/payloads", middleware.RootAuth(), controller.CleanupLogPayloads)
```

Frontend bu adresi şu şekilde çağırır:

```ts
api.get<Blob>(`/api/log/${logId}/payload/media/${encodeURIComponent(asset.id)}`, {
  params: requestId ? { request_id: requestId } : undefined,
  responseType: 'blob',
  signal,
  disableDuplicate: true,
  skipErrorHandler: true,
  timeout: 60_000,
})
```

### 3.5 Frontend medya davranışı

`log-payload-media.tsx`:

- medyayı otomatik indirmez; kullanıcı `Load media preview` ile ister;
- authenticated Blob çeker;
- object URL oluşturur ve cleanup'te `revokeObjectURL` yapar;
- fetch abort edildiğinde veya bileşen kapandığında state yazmaz;
- `disableDuplicate: true` ile aynı medya isteğinin GET dedup tarafından birleştirilmesini engeller;
- image/audio/video/file türlerini ayrı gösterir;
- video için ortak `VideoJsPlayer direct` kullanılır;
- oynatma hatasında indirilebilir Blob bağlantısı korunur;
- yetkisiz/eksik/bozuk medya için genel bir URL veya object URL oluşturulmaz.

### 3.6 SSE ses bütünlüğü

`service/log_payload_stream.go` yalnızca protokolün tamamlandığını gösteren işaretlerden sonra ses asset'i yayınlar:

- Chat: `data: [DONE]` veya `choices[].finish_reason == "stop"`;
- Responses: `response.audio.done` / `response.output_audio.done`;
- malformed SSE JSON: `response_capture_failed`, kısmi ses yayınlanmaz;
- bilinmeyen/canlı ses formatları veya tamamlanmamış akış reconstruct edilmez.

### 3.7 Persistence, migration ve startup

Payload DB modeli: `model.LogPayloadRecord` (`log_payloads` tablosu).

Güncel ağaçta normal migration yolu `model/main.go` içindeki `migrateNewColumns()` çağrısında şu satırı içerir:

```go
_ = DB.AutoMigrate(..., &LogPayloadRecord{})
```

Ancak `migrateDBFast()` içindeki MySQL/PostgreSQL migration listesi (`model/main.go:458-508`) bu modeli içermez. Hızlı migration kullanan MySQL/PostgreSQL kurulumları için listeye ekleyin:

```go
{&SystemTaskLock{}, "SystemTaskLock"},
{&LogPayloadRecord{}, "LogPayloadRecord"},
```

SQLite fast yolu `migrateNewColumns()` çağırdığı için ayrıca gerekmez; normal `migrateDB()` yolu da `migrateNewColumns()` ile modeli görür.

Retention/cleanup worker'ı `main.go` içinde şu çağrı ile başlatılır:

```go
service.StartLogPayloadRetentionWorker()
```

Güncel çalışma ağacında bu çağrı `main.go:190` konumundadır. Birleştirme sırasında kaybolmadığını doğrulayın. Worker varsayılan olarak 3 gün ve 4 GiB sınırı uygular; `LOG_PAYLOAD_RETENTION_DAYS` / `LOG_PAYLOAD_MAX_GB` ile değişir.

### 3.8 Relay yakalama hook'u — ana ajanın yapacağı değişiklik

`controller/relay.go` korunmaktadır. Güncel kod (`Relay` içinde) hâlâ:

- 256 KiB `BodyStorage` prefix'i okuyor;
- `EnqueueSaveRelayLogPayload(requestId, modelCopy, reqCopy, respCopy, statusCode)` ile legacy JSON-only yolu çağırıyor.

Tam multipart/geçmiş/medya yakalaması için aşağıdaki imza kullanılır:

```go
func EnqueueSaveCapturedRelayLogPayload(
    requestID string,
    modelName string,
    capture *RelayLogPayloadCapture,
    response []byte,
    responseContentType string,
    responseTruncated bool,
    status int,
) bool

func DiscardRelayLogPayloadCapture(capture *RelayLogPayloadCapture)
```

Önerilen birleştirme:

1. `Relay` içindeki değişken bloğuna ekleyin:

```go
var payloadRequestCapture *service.RelayLogPayloadCapture
```

2. Mevcut 256 KiB'lık prefix bloğunu koruyun (abuse observation buna bağımlı), ancak `BodyStorage`dan **ayrı bir reader** ile tam yakalamayı da oluşturun:

```go
if payloadCapture != nil {
    if bs, bsErr := common.GetBodyStorage(c); bsErr == nil && bs != nil {
        if captureReader, readerErr := bs.NewReader(); readerErr == nil {
            payloadRequestCapture = service.CaptureRelayLogRequest(
                requestId,
                c.GetInt("id"),
                c.Request.Header.Get("Content-Type"),
                captureReader,
            )
            _ = captureReader.Close()
        }

        // Mevcut 256 KiB prefix / abuse-observation kodu aynen kalsın:
        if _, seekErr := bs.Seek(0, io.SeekStart); seekErr == nil {
            if rawBytes, readErr := io.ReadAll(io.LimitReader(bs, 256*1024)); readErr == nil && len(rawBytes) > 0 {
                capturedReqBody = rawBytes
                // mevcut ObserveRelayConversationForAbuse çağrısı...
            }
            _, _ = bs.Seek(0, io.SeekStart)
        }
    }
}
```

`BodyStorage.NewReader()` imzası:

```go
type BodyStorage interface {
    io.ReadSeeker
    io.Closer
    NewReader() (io.ReadCloser, error)
}
```

Bu reader ayrı imleç taşır; relay'in kendi body okumasını, retry'leri veya cleanup'ı bozmaz.

3. `Relay` defer bloğundaki legacy enqueue yerine:

```go
if payloadCapture != nil && requestId != "" {
    respBytes := payloadCapture.CapturedBytes()
    respCopy := append([]byte(nil), respBytes...)
    statusCode := payloadCapture.Status()

    modelCopy := capturedModel
    if modelCopy == "" {
        modelCopy = c.GetString("client_requested_model")
    }

    if c.Request.Context().Err() == nil || len(respBytes) > 0 {
        queued := service.EnqueueSaveCapturedRelayLogPayload(
            requestId,
            modelCopy,
            payloadRequestCapture,
            respCopy,
            payloadCapture.Header().Get("Content-Type"),
            payloadCapture.Truncated(),
            statusCode,
        )
        // queued == false ise kuyruk/limit katmanı asset'leri zaten discard eder.
        _ = queued
    } else {
        service.DiscardRelayLogPayloadCapture(payloadRequestCapture)
    }
}
```

Notlar:

- `EnqueueSaveCapturedRelayLogPayload`, kuyruk dolu/büyük veya request ID uyuşmazsa capture'ı ve private asset'leri kendisi temizler; `false` dönüşte ikinci kez discard gerekmez.
- İstemci iptal olmuş ve hiç response byte yoksa asset yetim kalmasın diye açık discard gerekir.
- Response content type, SSE/audio/image ayrımı için `payloadCapture.Header().Get("Content-Type")` üzerinden verilmelidir.
- Eski `EnqueueSaveRelayLogPayload` geriye dönük testler için korunmuştur; yeni relay kodu onu kullanmak zorunda değildir.
- `RelayTask` / video task submit ayrı bir yoldur. Bu teslimdeki video içerik oynatma endpoint'i task/Studio storage sahipliğini kullanır; task submit gövdesinin payload medya arşivine girmesi istenirse aynı capture yardımcısı `RelayTask` içindeki body doğrulama/okuma noktasından sonra ve task response writer tee'si ile ayrıca bağlanmalıdır. Bu korumalı `controller/relay.go` dosyasında ayrı bir ana-entegrasyon kararıdır; mevcut chat/image relay hook'u video task sonucunu yakalamaz.

---

## 4. R6-23 — Uzun medya test bütçeleri ve satır iptali

### 4.1 Backend bütçeleri

`controller/channel-test.go`:

```go
func channelTestBudget(channel *model.Channel, modelName, endpoint string) time.Duration
```

Bütçeler:

| Tür | Süre |
| --- | ---: |
| Varsayılan metin/chat | 3 dk |
| Audio (`audio-*`, Whisper/TTS vb.) | 5 dk |
| Image | 8 dk |
| Video / Aepi video | 15 dk |

Aepi içinde ayrıca:

- upload: 1 dk;
- submit: 90 sn;
- poll isteği: 30 sn;
- toplam outer bütçe: 15 dk.

Kısa ömürlü alt context'ler outer bütçeyi kısaltmaz; her biri parent'tan türer.

`TestChannel` HTTP isteğinin context'i outer bütçe ile sarılır:

```go
requestCtx := c.Request.Context()
requestCtx, cancelTest := context.WithTimeout(requestCtx, channelTestBudget(...))
defer cancelTest()
result := testChannel(requestCtx, channel, ...)
```

İptal/timeout sonrası handler geç başarıyı yayınlamaz; `requestCtx.Err()` üzerinden:

- `context.Canceled` → `error_code = "test_canceled"`;
- deadline → `test_timeout`.

`relay/channel/api_request.go` içindeki test-only davranış, channel test context'i zaten bounded ise paylaşılan cached client'ın `Timeout` değerini `0` yapar ve outer context'in bütçesini kullanır. Bu değişiklik yalnızca `info.IsChannelTest` dalındadır; normal relay timeout davranışı değiştirilmez.

### 4.2 Frontend

`web/src/features/channels/api.ts`:

```ts
api.get(`/api/channel/test/${id}`, {
  params,
  signal: options?.signal,
  timeout: 16 * 60_000,
  disableDuplicate: true,
})
```

16 dk'lık Axios tavanı backend video bütçesinden biraz uzundur; asıl tür bazlı sınır backend'dedir. `disableDuplicate` aynı model testinin GET dedup tarafından birleştirilmesini engeller.

`channel-test-dialog.tsx`:

- her bekleyen satır için ayrı `AbortController`;
- satır stop yalnızca o modelin sinyalini abort eder;
- iptal edilen satır bir kez `Failed` + `Test canceled` sayılır;
- toplu test sonraki modele/batch'e devam eder;
- geç gelen başarı, abort/reset/unmount sonrası satırı başarıya çevirmez;
- whole-batch stop mevcut batch'in bitmesini bekler, sonraki batch'i başlatmaz;
- dialog kapanışı ve unmount tüm bekleyen istekleri abort eder.

Provider kabul ettikten sonra uzak sağlayıcıda işi durdurmak için bir remote cancel API yoksa, yerel iptal yalnızca gateway→provider HTTP isteğini ve dashboard test bekleyişini durdurur. Provider tarafındaki iş/üretim süreci devam edebilir; bu "remote job canceled" olarak sunulmamalıdır.

---

## 5. Çeviriler

Yeni anahtarlar: `docs/round6-studio-translations.json`.

Biçim:

```json
{
  "en": { "English key": "English value" },
  "tr": { ... },
  "zh": { ... },
  "zh-TW": { ... },
  "fr": { ... },
  "ru": { ... },
  "ja": { ... },
  "vi": { ... }
}
```

Ana ajan her dil nesnesini `web/src/i18n/locales/<dil>.json` içindeki `translation` nesnesine birleştirmelidir. Anahtarlar literal `t('...')` çağrılarıdır; genel locale dosyaları ve `static-keys.ts` bu ajan tarafından düzenlenmedi.

Bu teslimin son kontrolünde, güncel çalışma ağacındaki sekiz locale dosyasının tamamı bu 19 anahtarı zaten içeriyordu ve değerler `round6-studio-translations.json` ile birebir eşleşiyordu (kontrol: `en,tr,zh,zh-TW,fr,ru,ja,vi` için 19/19). Bu locale değişiklikleri başka bir eşzamanlı entegrasyon/ana oturum tarafından yapılmış olabilir; bu ajan locale dosyalarını düzenlemedi. Birleştirme sırasında üzerine yazmayın; son olarak `bun run i18n:sync` ile missing/extras/untranslated durumu doğrulanmalıdır.

---

## 6. Doğrulama kayıtları

### 6.1 Go

Bu teslimde derlenmiş test binary'leri kullanıldı (Windows'ta `go test` geçici binary unlink hatası verebildiği için):

```powershell
go test -c -o "$env:TEMP\opencode\round6-payload-controller-next.test.exe" ./controller
& "$env:TEMP\opencode\round6-payload-controller-next.test.exe" `
  '-test.run=^(TestStudioVideo|TestChannelMediaWaitsBeyondFiveMinutesWithSeparateSubmissionBudget|TestChannelCancellationReachesPendingProviderRequest|TestChannelHandlerDoesNotPublishSuccessAfterCancellation|TestChannelTestBudgetsAreModalitySpecific|TestOrdinaryOpenAIChannelTestCancelsPendingProviderRequest)$' `
  '-test.count=1' '-test.timeout=120s'
```

Sonuç: **PASS** (23:07 final binary; `gofmt` sonrası yeniden derlendi ve çıkış kodu 0). Bu koşum:

- gerçek session → middleware → provider ve async detached handoff;
- PAT/expired/missing/forged-worker reddi;
- sahip/task/history/content ayrımı;
- provider `401` ile gateway `401` ayrımı;
- ordinary OpenAI ve Aepi iptali;
- modalite bütçelerini kapsar.

Service/archive/payload:

```powershell
go test -c -o "$env:TEMP\opencode\round6-payload-service-next.test.exe" ./service
& "$env:TEMP\opencode\round6-payload-service-next.test.exe" `
  '-test.run=^(TestLogPayload|TestCleanupLogPayload|TestUserArchive)' `
  '-test.count=1' '-test.timeout=120s'
```

Sonuç: **PASS** (23:09 final binary; `gofmt` sonrası yeniden derlendi ve çıkış kodu 0). Bu regex; payload capture/history/media/security/queue/stream ve archive gerçek ZIP/TAR/TAR.GZ içerik testlerini kapsar.

Daha önce Linux symlink kaçışı ayrıca WSL `kali-linux` içinde çalıştırıldı:

```bash
./round6-payload-service-linux.test \
  -test.run='^TestLogPayloadRootRejectsSymlinkEscapeForReadAndCapture$' \
  -test.count=1 -test.v -test.timeout=30s
```

Sonuç: **PASS**, skip yok. Windows'ta symlink oluşturma ayrıcalığı yoktur; bu nedenle Windows symlink testi SKIP edilmiştir.

### 6.2 React / TypeScript

Odaklı React koşumu:

```powershell
cd web
bun run test `
  src/features/studio/__tests__/generation-auth.test.ts `
  src/features/studio/__tests__/generation-api.test.ts `
  src/features/channels/components/dialogs/__tests__/channel-test-cancellation.test.tsx `
  src/features/usage-logs/components/dialogs/__tests__/log-payload-media.test.tsx `
  src/features/usage-logs/components/dialogs/__tests__/log-payload-section.test.tsx `
  src/features/user-detail/__tests__/archive-download.test.tsx `
  --maxWorkers=1 --testTimeout=20000
```

Sonuç: **6 dosya / 48 test PASS** (60.26 s; 22:25 koşumu, biçim/lint düzeltmelerinden sonra).

Typecheck:

```powershell
cd web
bun run typecheck
```

Sonuç: **PASS** (`tsgo -b`, çıkış kodu 0; son TS/TSX düzeltmelerinden sonra tekrarlandı).

Daha geniş son koşum:

```powershell
bun run test src/features/channels src/features/usage-logs `
  src/features/user-detail/__tests__/archive-download.test.tsx `
  src/features/user-detail/__tests__/archive-locales.test.ts `
  --maxWorkers=1 --testTimeout=20000
```

Sonuç: **20 dosya / 111 test PASS** (121.51 s; 22:38). Bu koşum tüm kanal ve usage-log test dosyaları ile arşiv indirme/locale regresyonlarını kapsar.

### 6.3 Biçim / lint

Go tarafında sahip olunan dosyalar `gofmt -w` ile biçimlendirildi ve aşağıdaki komut boş çıktı verdi:

```powershell
gofmt -l controller/studio_video_auth_test.go controller/channel_test_cancellation_test.go controller/log_payload_media.go controller/log_payload_access_test.go controller/playground.go controller/channel-test.go service/log_payload.go service/log_payload_capture.go service/log_payload_stream.go service/log_payload_media.go service/log_payload_security_test.go service/log_payload_history_test.go service/log_payload_boundaries_test.go service/log_payload_queue_test.go service/user_archive.go service/user_archive_test.go
```

Web tarafında 11 sahip olunan TS/TSX dosyasında:

```powershell
bunx oxfmt --check <11 dosya>
bunx oxlint --no-ignore -c .oxlintrc.json <11 dosya>
```

Sonuç: **oxfmt PASS**, **oxlint sıfır hata**. Genel `bun run lint` / tam web build bu ajanın kapsamında değildir; ana ajan tam suite ve build kapısını çalıştırmalıdır.

---

## 7. Açık sınırlar ve üretim doğrulaması

- Üretim Studio `"Authentication required"` olayı yeniden üretilmedi; yerel gerçek session zinciri geçiyor. Production incident için request ID, gateway/access log, reverse-proxy header/cookie ve deployed binary doğrulanmalıdır.
- Geçmişte saklanmamış IP, mesaj, canlı ses veya kesilmiş medya reconstruct edilmez.
- Canlı/SSE ses yalnızca tamamlanma işareti ve desteklenen protokol alanları varsa saklanır; ham canlı akış kaydı yoksa oynatma vaadi verilmez.
- Uzak medya snapshot'ı SSRF korumalıdır; ancak tüm üçüncü taraf CDN/codec'lerin erişilebilirliği veya oynatılabilirliği garanti edilmez.
- Provider tarafından kabul edilen video işi, remote cancel API yoksa iptal sonrası provider tarafında sürebilir.
- MySQL/PostgreSQL fast migration listesine `LogPayloadRecord` eklenmezse hızlı başlatma yolunda tablo/alan eksik kalabilir.
- `RelayTask` video submit gövdelerinin payload arşivine dahil edilmesi ayrı bir ana-entegrasyon kararıdır; mevcut medya endpoint'i task/Studio storage ve payload manifest sahipliğini korur.
- Bu teslim commit/push yapmaz; çalışma ağacındaki başka ajanlara ait değişiklikler geri alınmamıştır.
