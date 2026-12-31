# Round 6 — model/pricing/ranking entegrasyonu (ajan 150)

> **31 Aralık 2026 merkezi entegrasyon notu:** Ortak router, normal/hızlı
> migration ve sekiz locale/static-key birleştirmesi ana çalışma ağacında
> tamamlandı. Aşağıdaki ajan teslimine ait “ekleyin”, “ana oturumda kaldı” ve
> geçici derleme/typecheck engeli kayıtları teslim anının tarihsel kaydıdır;
> güncel açık iş listesi değildir. Son doğrulama ve gerçek erişim sınırları için
> [Round 6 kabul kaydı](ROUND6-ACCEPTANCE-2026-12-30.md) esas alınır.
> Yerel fixture sonucu canlı sağlayıcı veya production kabulü sayılmaz.

**Merkezi sonuç:** AA üst fiyat/speed/TTFT kartları Resmi API ile yerel site
ölçümünü ayırır; yalnız seçili comparison satırı site değeri ve Pxx bilgisi alır.
Status/component ve modalities alanları, bağış formu/banner, koşullu Try hedefi,
tam/küçük ekran, availability boşlukları ve ranking arama/pay/metodoloji/sayfalama
ana oturumda birleştirildi. OpenRouter araştırması ve yerel kabul görüntüleri
alındı. AA canlı credentials ve production ölçüm doğruluğu iddiası yoktur;
aşağıdaki geçici typecheck/donation entegrasyon notları tarihsel kayıttır.

Bu dosya ajan 150'nin güncel teslim notudur. Paylaşılan çalışma ağacında başka ajanların değişiklikleri korunmuştur; commit/push, yeni alt ajan, `docker-compose.yml` değişikliği veya genel web build yapılmamıştır.

## 1. Kapsam ve sınırlar

- `model/main.go`, `router/api-router.go`, `web/src/i18n/locales/*.json` ve `web/src/i18n/static-keys.ts` ana oturum sorumluluğundadır. Bu ajan locale/static-keys dosyalarını değiştirmedi.
- Go router dosyası bu çalışma sırasında ana oturum tarafından güncellenmiş ve aşağıdaki route'lar zaten kayıtlı görünmektedir; ayrıca router değişikliği yapılmadı.
- Donation ayar/banner entegrasyonu ana oturuma bırakıldı; bu ajan donation alanı veya banner eklemedi.
- `model/pricing.go` kanal cache-fiyat çarpanı işi başka ajandadır. Bu ajan yalnızca model metadata/telemetry/ranking tarafındaki alanları kullandı.
- Çalışma ağacında eşzamanlı başka ajan değişiklikleri vardır. Doğrulama sonuçları yalnızca aşağıda listelenen odaklı paket/dosyalar içindir; tam suite veya üretim build'i bu turda amaçlanmadı.

## 2. Veri modeli ve migration

`model.Model` içindeki Round 6 alanları:

```go
ArtificialAnalysisDisabled bool     `json:"artificial_analysis_disabled"`
InputModalities            []string `json:"input_modalities" gorm:"type:text;serializer:json"`
OutputModalities           []string `json:"output_modalities" gorm:"type:text;serializer:json"`
OfficialStatusProvider     string   `json:"official_status_provider" gorm:"type:varchar(32)"`
OfficialStatusComponent    string   `json:"official_status_component" gorm:"type:varchar(128)"`
```

- Modaliteler normalize edilir: trim, lowercase, dedup; izinli değerler `text`, `image`, `audio`, `video`, `file`. Boş liste “bilinmiyor” demektir.
- AA kapatma ve status alanları `Model.Update()` seçili alan listesine dahildir; false/boş değerler kaydedilir.
- `model/main.go` içinde `&Model{}` AutoMigrate listesinde ve `EnsureModelAndVendorColumns` akışında yer alır. Yeni manuel SQL migration gerekmez.

Telemetry tablosu `model.PerfTelemetry`:

```go
type PerfTelemetry struct {
    ID           string             `gorm:"size:40;primaryKey"`
    Model        string             `gorm:"size:128;index:idx_telemetry_model_ts,priority:1"`
    Group        string             `gorm:"size:64"`
    Channel      int
    BucketTs     int64              `gorm:"index:idx_telemetry_model_ts,priority:2;index"`
    Counters     TelemetryCounters  `gorm:"type:text;serializer:json"`
    HasOmissions bool
}
```

- `TelemetryCounters` içinde istek/hata/kullanım tokenları, cache-read tokenları ve dört adet 128-bin log-histogram (`ttft`, `latency`, `end_to_end`, `throughput`) bulunur.
- Histogram üst sınır oranı 1.2'dir; yüzdelikler yaklaşık üst-bin değeridir ve metod adı `histogram_upper_bound_20pct` olarak döner.
- Her process tamamlanmış saat için UUID'li immutable satır yazar. Primary key UUID olduğu için retry conflict'i `DoNothing` ile idempotenttir; DB'ye özel JSON update kullanılmaz.
- Kapasite aşımında yeni anahtarlar yerine saat başına omission marker yazılır. Sorgu `incomplete=true` döner; marker hiçbir zaman istek sayısı gibi gösterilmez.
- Bellek anahtar tavanı 8192'dir; eski saatler ve omission marker'lar 720 saat sonra budanır.

## 3. HTTP API sözleşmeleri

Aşağıdaki route'lar `router/api-router.go` içinde ana oturum tarafından kayıtlıdır (bu çalışma sırasında doğrulandı):

```go
apiRouter.GET("/model/telemetry",
    middleware.HeaderNavModulePublicOrUserAuth("pricing"),
    controller.GetModelTelemetry)

apiRouter.GET("/model/status",
    middleware.HeaderNavModulePublicOrUserAuth("pricing"),
    controller.GetModelOfficialStatus)

statusEditor := apiRouter.Group("/model/status",
    middleware.AdminAuth(),
    middleware.RequirePermission(authz.ModelRead))
statusEditor.GET("/providers", controller.GetOfficialStatusProviders)
statusEditor.GET("/components", controller.GetOfficialStatusComponents)
```

### 3.1 `GET /api/model/telemetry`

Query:

- `model` (zorunlu, 1–128 karakter)
- `group` (opsiyonel; `all` veya boş ise tüm bilinen group ratio'ları + `auto`)
- `hours` (opsiyonel; varsayılan 24, sunucu 1–720 aralığına sıkıştırır)

Başarılı yanıt:

```json
{
  "success": true,
  "data": {
    "model": "chat-a",
    "percentile_method": "histogram_upper_bound_20pct",
    "collection_scope": "persisted_completed_hours_plus_current_process",
    "total": { "...TelemetryStats": "..." },
    "series": [{ "ts": 1798632000, "...": "..." }],
    "providers": [{ "channel_id": 11, "group": "premium", "...": "..." }],
    "incomplete": false
  }
}
```

Saat penceresi: `hours=1` yalnızca içinde bulunulan saati döner. Genel formül:

```go
start := currentHour - (hours - 1) * 3600
```

Frontend her zaman 24 saat ister ve 24 saatlik slot çizer; eksik saatler `null`/boşluk olarak kalır, sıfıra dönüştürülmez.

### 3.2 Resmi status API

`GET /api/model/status/providers` → statik katalog:

- `deepseek` — `https://status.deepseek.com` — Flashduty/Next.js RSC
- `claude` — `https://status.claude.com` — Statuspage
- `openai` — `https://status.openai.com` — Statuspage

`GET /api/model/status/components?provider=claude`

- Yalnızca katalogdaki provider ID kabul edilir.
- Bileşenler canlı provider yanıtından çekilir.
- Statuspage: `/api/v2/summary.json`.
- DeepSeek: `/` HTML içindeki `self.__next_f.push([1,"..."])` RSC chunk'ları decode edilerek `initialPageConfig.components`, `initialData.component_impacts` ve `component_uptimes` ayrıştırılır.

`GET /api/model/status?provider=claude&component=k8w3r06qmzrp&hours=24`

Dönüş:

```json
{
  "success": true,
  "data": {
    "provider_id": "claude",
    "provider_name": "Anthropic / Claude Status",
    "component_id": "k8w3r06qmzrp",
    "component_name": "Claude API (api.anthropic.com)",
    "current_status": "operational",
    "published_uptime": null,
    "metric_type": "incident_free_time",
    "availability_basis": "Percentage of each hour without a published incident affecting this component. It is not a request-success rate.",
    "series": [{ "ts": 1798632000, "availability": 100, "status": "operational" }]
  }
}
```

Önemli ayrım:

- Resmi seri, yayınlanan olay aralıklarından türetilen **saatlik olay-süresiz zaman** oranıdır.
- Yerel seri, gerçek başarılı istek / gözlemlenen istek oranıdır.
- Bunlar aynı 0–100 eksende çizilebilir ama aynı metrik diye etiketlenmez.
- DeepSeek `component_uptimes.uptime` değeri yalnızca yayınlanmış toplam uptime'dır; saatlik başarı yüzdesi değildir.
- Statuspage summary bileşeninde uptime alanı yoksa `published_uptime=null` kalır; uydurulmaz.

Güvenlik:

- Kullanıcıdan arbitrary URL alınmaz; provider base URL'leri kod kataloğundadır.
- Yalnızca HTTPS, 10 sn toplam istek süresi, 5 sn dial/TLS, 2 MiB gövde sınırı, aynı host'a redirect sınırı.
- Dial sırasında DNS IP'leri `common.SSRFProtection.ValidateResolvedIP` ile private/loopback/link-local vb. adreslere karşı doğrulanır.
- Provider payload cache'i 5 dakikadır; en fazla 32 URL anahtarı tutulur.
- Component ID `^[A-Za-z0-9_-]{1,128}$` ile sınırlıdır.

## 4. Telemetry çağrı akışı ve zamanlama

`service/text_quota.go` ve `service/quota.go`:

- Post-quota akışında response tamamlanma zamanı fonksiyon girişinde `completedAt := time.Now()` olarak yakalanır.
- Orijinal `usage` pointer'ı billing normalization'dan önce `perfmetrics.NewRelayUsageSample(...)` ile kopyalanır.
- Asenkron `gopool.Go` yalnızca hazır `Sample` değerini `perfmetrics.Record(sample)` ile kaydeder. Böylece kuyrukta bekleme, billing, log yazımı veya goroutine scheduling gecikmesi serving/end-to-end latency'ye dahil edilmez.
- Başarısız relay denemesi için `controller/relay.go` hata anında `NewRelayFailureSample(..., time.Now())` oluşturur ve sample'ı asenkron kaydeder.
- Başarılı isteklerde latency/TTFT/throughput histogramları yalnızca başarılı yanıtlardan beslenir. Hatalar request/failure sayısında kalır; hız dağılımlarına karışmaz.
- Throughput yalnızca stream TTFT'si, output token ve pozitif generation süresi varsa hesaplanır. Non-stream süre token hızı olarak etiketlenmez.

## 5. Frontend bağlantıları

### Ana model detayı

`web/src/features/pricing/components/model-details.tsx`:

- `useQuery(['model-telemetry', model_name, selectedGroup || 'all'])` ile tek 24 saatlik telemetry isteği yapar.
- `percentile` state'i varsayılan `50`; P50/P75/P90/P95/P99 düğmeleri aynı state'i Overview, provider tablosu, Performance grafikleri ve AA local metriklerine uygular.
- `ModelAvailabilitySection` AA bölümünün üzerinde resmi + yerel availability grafiğini gösterir.
- `ModelDetailsActivity` token/request modları, prompt/reasoning/completion tokenları, request error rate ve cache-read token grafiği gösterir.
- `ModelDetailsPerformance` throughput, TTFT, serving latency ve end-to-end latency grafiklerini seçili percentile ile gösterir.
- `ModelProvidersTable` provider satırını `channel_id + group` ile eşleştirir; kanal/genel ortalığı modele mal etmez.
- Modaliteler ikonlu ve etiketli gösterilir.

### Grafik erişilebilirliği

`model-metric-chart.tsx`:

- Eksik değerlerde `invalidType: 'break'` kullanılır; çizgi sıfıra çekilmez.
- Yüzde grafiklerinde sol eksen `min:0,max:100` olur.
- Canvas gizlenir; aynı veriler native `<details><table>` içinde klavye/ekran okuyucu erişimine sunulur.

### Admin formu

`model-mutate-drawer.tsx`:

- AA disable switch, input/output modality checkbox'ları ve yeni `ModelStatusFields` seçicileri eklendi.
- `ModelStatusFields` provider listesini `/api/model/status/providers`; bileşenleri `/api/model/status/components?provider=...` üzerinden yükler.
- Provider değişince eski component seçimi temizlenir; canlı component listesinde olmayan kayıtlı component de temizlenir.

### Try This Model ve navigasyon

Yeni yardımcı: `web/src/features/pricing/lib/model-navigation.ts`.

- Çıktı modalitelerinde `image` veya `video` olan modeller Studio hedefidir.
- Text/boş modaliteli sohbet modelleri Playground hedefidir.
- Audio-only için doğrulanmış bir hedef yoksa düğme üretilmez; varsayılan olarak Playground'a zorlanmaz.
- `isSidebarModuleEnabled('chat','playground'|'studio')` kapalıysa ilgili düğme hiç render edilmez.
- Playground route search: `/playground?model=<model_name>`; `Playground` başlangıçta model listesi yüklendikten sonra bu modeli seçer.
- Studio route search: `/studio?model=<model_name>`; Studio image/video model listesinde eşleşen model varsa ilgili moda geçer.

Drawer ↔ tam sayfa:

- Pricing drawer içindeki “Full page” düğmesi `/pricing/$modelId` route'una mevcut filtre search parametreleriyle gider.
- Tam sayfadaki “Open in drawer” / Back düğmesi `/pricing?model=<modelId>&...filtreler` ile listeye döner; Pricing sayfası `search.model` değerini drawer'a başlangıç seçimi yapar.
- Drawer kapanınca URL'deki `model` parametresi kaldırılır.

### Ranking sayfası

Backend `service/rankings.go` ve `model/usedata_rankings.go`:

- `quota_data` üzerinden `sum(token_used)`, `sum(count)` ve `sum(quota)` birlikte alınır.
- `RankedModel` alanları: `total_tokens`, `requests`, `total_quota`, `avg_tokens`, `share`, `growth_pct`.
- Frontend `ModelLeaderboard`, token satırının altında gerçek istek sayısı, `avg/request`, token share ve pay çubuğu gösterir.
- Eşzamanlı ağaçta eklenen `ModelExplorer`, `total_tokens` / `requests` / `avg_tokens` metric anahtarları, model/vendor araması ve sayfalama kullanır; bu alanlar backend'deki aynı gerçek istatistiklerden beslenir.
- OpenRouter'dan kopyalanmış model/sayı yerel ranking verisi gibi gösterilmez.

## 6. OpenRouter araştırması

Araştırma notu: `docs/round6-openrouter-rankings-research.md`.

Ekran görüntüleri:

- `docs/screenshots/round6-openrouter/01-top-models.png`
- `docs/screenshots/round6-openrouter/02-leaderboard.png`
- `docs/screenshots/round6-openrouter/03-market-share.png`
- `docs/screenshots/round6-openrouter/04-fastest-models.png`

Not: Uygulama içi browser DOM verisi başarıyla alındı; ancak MCP screenshot görünür masaüstü sekmesi istedi. Ekran görüntüleri aynı canlı URL'den izole yerel Playwright/Chromium ile alındı. Bu, canlı sayfa araştırmasıdır; fixture testinin yerine geçmez.

## 7. Çeviriler

Yeni metinler: `docs/round6-models-translations.json`.

Biçim:

```json
{
  "en": { "English key": "English value" },
  "tr": { "English key": "Türkçe değer" },
  "zh": { "...": "..." },
  "zh-TW": { "...": "..." },
  "fr": { "...": "..." },
  "ru": { "...": "..." },
  "ja": { "...": "..." },
  "vi": { "...": "..." }
}
```

- 54 anahtar × 8 dil vardır.
- Anahtarlar bileşenlerdeki `t('English source')` çağrılarıyla birebir aynıdır.
- `{{provider}}`, `{{requests}}`, `{{covered}}`, `{{total}}` placeholder'ları korunmuştur.
- Ana oturum bu dosyadaki değerleri gerçek locale JSON'larına merge edip `static-keys.ts` taramasını çalıştırmalıdır.

## 8. Doğrulama kaydı

Bu turda çalıştırılan ve geçen odaklı komutlar:

```text
bun run test src/features/pricing src/features/models/components/__tests__/model-status-fields.test.tsx --maxWorkers=1
→ 14 dosya / 71 test PASS (88.07s)

go test ./pkg/perf_metrics ./service ./controller ./model -run '^(TestTelemetry|TestPersistentReset|TestOfficialStatus|TestStatuspage|TestFlashduty|TestRelayTelemetry|TestBuildRankedModels|TestGetModelTelemetryFiltersModelAndPublishedGroups|TestModelPresentation|TestPricingPublishesModelPresentation)' -count=1 -timeout=120s
→ pkg/perf_metrics 0.417s, service 1.172s, controller 0.135s, model 0.182s PASS
```

Daha önceki ayrı ayrı çalıştırılan ilgili komutlar:

```text
bun run test src/features/pricing --maxWorkers=1
→ 13 dosya / 69 test PASS (134.35s)

bun run test src/features/models/components/__tests__/model-status-fields.test.tsx --maxWorkers=1
→ 1 test PASS

bun run test src/features/pricing/lib/__tests__/model-navigation.test.ts --maxWorkers=1
→ 6 test PASS (hedef modül seçimi + drawer/filtre round-trip helper'ı)

bun run typecheck
→ tsgo -b, exit 0 (status selector testi eklendikten sonra tekrar PASS)

bunx --no-install oxfmt --check <değişen TS/TSX dosyaları>
→ model-leaderboard import sırası düzeltildikten sonra PASS

bunx --no-install oxlint -c .oxlintrc.json <değişen TS/TSX dosyaları>
→ error yok; yalnızca model-details/studio'daki mevcut warning'ler ve import sırası uyarısı düzeltildi.

go test ./pkg/perf_metrics -count=1 -timeout=60s
→ ok github.com/QuantumNous/new-api/pkg/perf_metrics (0.128s)

go test ./model -run 'TestModelPresentation|TestPricingPublishesModelPresentation' -count=1 -timeout=90s
→ ok (0.460s)

go test ./service -run '^(TestOfficialStatus|TestStatuspage|TestFlashduty|TestRelayTelemetry|TestBuildRankedModels)' -count=1 -timeout=60s
→ ok (0.227s)

go test ./controller -run '^TestGetModelTelemetryFiltersModelAndPublishedGroups$' -count=1 -timeout=90s
→ ok (0.136s)

go test ./router -run '^$' -count=1 -timeout=90s
→ ok router [no tests to run] (0.100s)

Geçici canlı artifact doğrulaması (test dosyası iş sonunda silindi):
→ Daha önce kaydedilmiş gerçek DeepSeek HTML/RSC yanıtı parse edilerek bilinen
  `01KY4MVS8BM3F9JSYWACGQVG7A` bileşeni, uptime değeri ve impact aralıkları doğrulandı.
```

Daha önceki telemetry pencere hatası (`hours=1` iki saat döndürüyordu) `start := currentHour - (hours-1)*3600` ile düzeltildi ve `TestTelemetryWindowContainsExactlyTheRequestedHourlySlots` geçti. Frontend telemetry testlerindeki iki hatalı varsayım düzeltildi: aynı metrik overview + provider'da iki kez bulunabilir; native `<details>` açıkken tekrar “View chart data”ya tıklamak yerine açık tablo doğrudan doğrulanır.

### Geçici ortam/başka ajan etkisi

- İlk service test derlemesinde başka bir ajanın `service/playground_resource_governor_test.go` dosyası eksik semboller nedeniyle paketi derlemedi. Dosya içeriği değiştirilmeden geçici olarak taşınıp test çalıştırıldı ve sonra geri taşındı.
- Ardından başka bir ajanın `service/playground_sandbox.go` dosyası kısa süreli olarak kullanılmayan/eksik `path` import durumu gösterdi; dosya bu ajan tarafından kalıcı olarak değiştirilmedi; gözlem anlık eşzamanlı düzenlemeyle ilgiliydi.
- Controller/router derlemesi sırasında başka bir ajanın Deepgram testi `common.Sha256` bekliyordu. Eksik yardımcı, `common/hash.go` içinde mevcut `Sha256Raw` üzerine ince bir hex wrapper olarak eklendi:

```go
func Sha256(data []byte) string {
    return hex.EncodeToString(Sha256Raw(data))
}
```

Bu ekleme olmadan controller test binary'si derlenemiyordu; ekleme sonrası controller ve router derlemesi geçti. Ana oturum Deepgram ajanının da aynı yardımcıyı ekleyip eklemediğini merge sırasında kontrol etmelidir.

## 9. Kalan gerçek sınırlar

- Canlı Artificial Analysis credential kabulü yapılmadı; AA ayrımı fixture/React/Go regression ile doğrulandı.
- DeepSeek Flashduty geçmişi yalnızca sayfadaki `component_impacts` ve yayınlanmış `component_uptimes` ile sınırlıdır. Uzun süreli saatlik uptime geçmişi için resmi bir public API belgelenmemiştir; bu nedenle saatlik seri olay aralıklarından üretilir ve “request success” diye etiketlenmez.
- Claude/OpenAI incident listeleri bileşen geçmişinin tamamı değildir; çekilen pencere dışındaki olaylar için iddia yapılmaz.
- Uygulama içi browser screenshot alınamadı; bunun yerine yerel Playwright screenshot'ları üretildi. Browser DOM araştırması ayrıca başarılıdır.
- Tam Go suite, tam frontend suite, production build ve sekiz dilin gerçek locale dosyalarına merge edilmiş hali bu ajan tarafından doğrulanmadı.
- Son filtreli typecheck kontrolünde model/pricing/ranking dosyalarında hata görünmedi; ancak eşzamanlı çalışan ödeme ajanının dosyaları tüm proje typecheck'ini blokladı. En son gözlenen hata `web/src/features/payments/__tests__/payment-dialog.test.tsx:92` içindeki `Promise.withResolvers` TS2550 idi; daha önce ödeme kaynak dosyalarında da geçici tip hataları görüldü. Bu hatalar model/pricing/ranking değişikliklerinden kaynaklanmıyordu.
- Donation banner/form bağlama ana oturumda kalmaya devam eder.
