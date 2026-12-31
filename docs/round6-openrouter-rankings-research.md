# Round 6 — OpenRouter rankings araştırması

Tarih: 30 Aralık 2026 / 31 Aralık 2026 (yerel çalışma saati).

Canlı sayfa: <https://openrouter.ai/rankings>

## Erişim ve ekran görüntüleri

- Uygulama içi browser sekmesi `https://openrouter.ai/rankings` adresini açtı. İlk yüklemede `ERR_PROXY_CONNECTION_FAILED` göründü; aynı sekmede yeniden navigate edilince sayfa başlığı `LLM Rankings | OpenRouter` ve gerçek DOM/erişilebilirlik verisi alındı.
- Uygulama içi browser ekran görüntüsü, masaüstü sekmesi görünür olmadığı için `browser.screenshot` tarafından reddedildi: `Screenshot needs a visible tab`. Bu nedenle izole yerel Playwright/Chromium ile aynı canlı URL'den ekran görüntüleri alındı.
- Ekran görüntüleri:
  - `docs/screenshots/round6-openrouter/01-top-models.png` — üst başlık, haftalık yığın grafik ve leaderboard'un ilk satırları.
  - `docs/screenshots/round6-openrouter/02-leaderboard.png` — `LLM Leaderboard`, `All models` / `This Week` seçicileri, iki sütunlu sıralama, token ve değişim yüzdeleri.
  - `docs/screenshots/round6-openrouter/03-market-share.png` — yazar bazlı istek payı bölümü.
  - `docs/screenshots/round6-openrouter/04-fastest-models.png` — sağlayıcı bazlı hız/throughput bölümü.

## Sayfanın gerçek bilgi mimarisi

OpenRouter rankings sayfası yalnızca tek bir model tablosu göstermiyor. Sol navigasyon ve başlıklar şu bölümleri doğruluyor:

1. **Top Models / LLM Leaderboard**: token işleme hacmine göre model sıralaması; dönem seçici (`This Week`, Today, This Month, New & Trending) ve `All models` filtresi.
2. **Top models today / this month / new & trending**: aynı verinin farklı pencereler için metin özetleri.
3. **Top models by task**: yazılım, veri, bilgi, yazım, asistans, yaratıcı, medya ve retrieval gibi görev harcaması payları.
4. **Cost per session**: 1, 2–9, 10–49 ve 50+ tur için oturum maliyeti.
5. **Market Share**: token değil, yazar bazlı **istek payı**; haftalık değişim.
6. **Open / Closed**: açık/ağırlık ve kapalı modellerin token payı.
7. **Benchmarks**: Artificial Analysis zekâ indeksi, fiyat/zekâ grafiği.
8. **Fastest models**: model × sağlayıcı bazında gerçek throughput (`tok/s`) ve fiyat.
9. **Languages / Programming / Domain / Context Length / Tool Calls / Images / Top Apps**.

## Gözlenen gerçek sıralama verileri

Sayfanın belirttiği veri tazeliği: **Usage data through Dec 29, 2026**.

### Bu hafta — token

| Sıra | Model | Yazar | Token | Değişim |
|---:|---|---|---:|---:|
| 1 | DeepSeek V4.1 Flash 1214 | deepseek | 121T | -8% |
| 2 | DeepSeek V4.1 Flash 1017 | deepseek | 26.9T | -32% |
| 3 | Hy4.1 flash * | tencent | 21.6T | new |
| 4 | DeepSeek V4.1 Flash | deepseek | 9.56T | -17% |
| 5 | GPT-6 Luna | openai | 7.32T | -10% |
| 6 | GLM 5.3 Flash | z-ai | 6.5T | -16% |
| 7 | Muse Ember 1.1 | meta | 5.93T | +6% |
| 8 | Kimi K3.1 Pro | moonshotai | 5.82T | +24% |
| 9 | Claude Opus 5.5 | anthropic | 4.21T | -48% |
| 10 | MiniMax M4 | minimax | 3.55T | +105% |

### Son 24 saat — token

İlk 10: DeepSeek V4.1 Flash 1214 `20.6T (+27%)`; DeepSeek V4.1 Flash 1017 `4.33T (+6%)`; Hy4.1 flash `3.32T (-1%)`; DeepSeek V4.1 Flash `1.33T (-1%)`; GLM 5.3 Flash `1.04T (-1%)`; MiniMax M4 `999B (-13%)`; GPT-6 Luna `957B (-15%)`; Kimi K3.1 Pro `758B (-20%)`; Mistral 5 Flash `714B (+27%)`; Claude Opus 5.5 `669B (-2%)`.

### Son 30 gün — token

İlk 5: DeepSeek V4.1 Flash 1214 `264T (new)`; DeepSeek V4.1 Flash 1017 `258T (-12%)`; DeepSeek V4.1 Flash `50.5T (-23%)`; GLM 5.3 Flash `44.5T (-15%)`; Claude Opus 5.5 `36T (+26%)`.

### Pazar payı — istek

Hafta başlangıcı 21 Aralık 2026 olan pencerede yazarların metin isteği payı: DeepSeek `40.5% (+2%)`, OpenAI `17.7% (0%)`, Google `12.3% (-3%)`, Anthropic `5.7% (-11%)`, Qwen `5.2% (-13%)`, Z.ai `4.8% (-18%)`, Mistral `3.1% (+40%)`, Tencent `2.1%`, Meta `1.7% (-53%)`, diğerleri `6.9% (+5%)`.

### Hız

OpenRouter'ın fastest listesi modeli sağlayıcıyla birlikte gösterir; örnekler: `gpt-oss-120b` / Cerebras `941 tok/s`, DeepSeek V4.1 Flash 1214 / Inferact vLLM `697 tok/s`, Inkling 2 Small / Cerebras `692 tok/s`, DeepSeek V4.1 Flash 1017 / BaseTen `634 tok/s`. Bu, model başına tek bir hız değil, **model × sağlayıcı** ölçümüdür.

## Yöntemden çıkan ürün kararları

- OpenRouter token sıralaması ile istek/pazar payı sıralaması ayrı metriklerdir. Bizim sayfamızda da token, istek, ortalama token/istek ve pay ayrı gösterilmelidir.
- Değişim yüzdesi önceki eşit pencereye göre hesaplanır; `new` önceki pencerede anlamlı veri olmayışı demektir.
- Hız sağlayıcı/kanal boyutundadır; model genelinde tek bir hızmış gibi sunulmamalıdır.
- Benchmark/zekâ skoru ile kullanım sıralaması karıştırılmamalıdır.
- OpenRouter verisi CC BY 4.0 lisanslıdır; ekran görüntüleri ve gözlemler araştırma/ilham amaçlıdır, yerel sıralama verisi OpenRouter'dan kopyalanıp sahte yerel istatistik gibi gösterilmez.

## Yerel uygulamaya yansıyan gerçek veri

- `quota_data` tablosundaki `sum(token_used)`, `sum(count)` ve `sum(quota)` alanları artık ranking servisinde birlikte okunur.
- Model satırları `total_tokens`, `requests`, `total_quota`, `avg_tokens` ve `share` döndürür.
- UI, token hacminin yanında gerçek istek sayısını ve token/istek ortalamasını gösterir.
- Geçmişte olmayan performans, başarı veya pazar verisi uydurulmaz; bu alanlar yalnızca mevcut yerel kayıtlardan beslenir.
