# Round 6 — saklanan yerel kabul görüntüleri

31 Aralık 2026. Bu klasör **önceki OpenCode oturumunda** tamamlanmış yerel
Playwright/Chromium kabulüne ait 62 JPG içerir. Kullanıcının son talebi üzerine
Codex devamında yeni ekran görüntülü test yapılmadı. `34` numarası iki farklı
model için kullanıldığından dosya sayısı 62, en yüksek numara 61'dir.

Gerçek Gin router ve yeni SQLite ile çalışan fixture; 32 sentetik kullanıcı,
sekiz model, yedi vendor, sentetik telemetry/ranking ve loopback sağlayıcılar
kullanır. Ödeme adresleri, anahtarlar, tutarlar ve transfer kimlikleri test
verisidir. Görüntüler canlı merchant tahsilatı, gerçek Discord guild işlemi,
production AA ölçümü veya deployment kabulü anlamına gelmez.

| Dosya numarası | Kanıtlanan yerel akış |
| --- | --- |
| 01–10 | Pricing sırası, drawer/tam ekran/geri, P95, availability, Activity/Requests/Performance, 390×844 mobil |
| 11–17 | Hedefli mail, ZIP/TAR/TAR.GZ selector, iki referral ödülü/davet eden/davet edilenler, redemption limiti, beş mesajlı tool geçmişi |
| 18–22 | Guest→login→aynı model, 6.211→6.22 minimum, düşük tutar backend reddi, kripto popup, model bağış formu save/reload/banner |
| 23–30 | Guild yokken disabled alanlar, legacy fallback, isimli kanal/rol seçimi ve reset, tek satır iptali + yedi başarılı kanal testi |
| 31–34 | Gizli modelde Try yok, doğru Studio/Playground hedefi ve iki modül kapalı durumda butonun gizlenmesi |
| 35–38 | Sahipli dosya indirme, eksik dosyada tekrar deneme, 1 saniyelik Whisper WAV playback ve PNG decode |
| 39–44 | Token/request/ortalama sıralaması, case-insensitive vendor/model araması, market share, metodoloji/dönem, mobil |
| 45–48 | Manuel kripto minimumları ve uygun ağ, TxID bildirimi, manuel review/receipt/history, tek bağış ve sıfır wallet kaydı |
| 49 | EPay POST, imzalı money=42.00 merchant tutarı, reload ile aynı order ve form recovery; son düzeltilmiş sürüm |
| 50–51 | PayTR ve Stripe sandbox checkout; sentetik transport, gerçek tahsilat yok |
| 52 | Direct Link manuel review ve reload sonrası aynı order/URL; son düzeltilmiş açıklama |
| 53–58 | AA resmi/site input-output fiyatları, P50→P95 TPS/TTFT ve yalnız seçili comparison satırı; mobil overflow=0 |
| 59–61 | AA disable, input/output modalities, resmi provider/component seçicileri, save/reload ve public AA gizlenmesi |

EPay/Direct son tekrar günlüğü `sh_2ca80da44001II6hcqa3fCILIU.out`, AA/admin
son günlüğü `sh_2ca8534da0012n097NAvhIeQVQ.out` ile biter: `page errors / HTTP: []`.
Bu dosyalar yerel OpenCode arşivindedir; repo runtime bağımlılığı değildir.
Beklenen olumsuz senaryolarda (ör. eksik indirmede 404) HTTP hatası kabulün
parçasıdır. Error/probe veya geçici contact-sheet görüntüleri bu klasöre alınmadı.

[36 maddelik kabul kaydı](../../ROUND6-ACCEPTANCE-2026-12-30.md) ·
[OpenRouter araştırması](../../round6-openrouter-rankings-research.md)
