# R12 — yerel çalışma alanı envanteri ve güvenli temizlik

13 Aralık 2026'da gerçek dizin listelemesi yapıldı. Dosya adları/metadata ve
salt-okunur Go araçları kullanıldı; veritabanı veya eski log içeriği açılmadı.

## Ana dizin: `Z:\better-new-api`

| Öğe | Karar |
| --- | --- |
| `source/` | Git deposu; korundu. |
| `logs/` | Üç eski `oneapi-20261114*.log` (16.159 / 13.933 / 17.864 byte). Incident kanıtı olabileceğinden silinmedi. |
| `work/` | Medya, yayınlama/araştırma scriptleri, JSON manifestleri ve log; kullanıcı işi olarak korundu. Scriptler çalıştırılmadı. |
| `TR_RAPOR.md` | 4 Aralık tarihli eski rapor; tarihsel belge olarak korundu. Güncel kabul kanıtı değildir. |
| `sandbox-regression.test` | Yalnız bu disposable test binary'si silindi; aşağıdaki kanıtlar toplandı. |

Silinen dosya 94.071.520 byte idi. SHA-256:
`2035217A341012BE2EA3E1481B0E66CEABD656C874AF046F746CDE87EF9C0C87`.
`go version -m` uygulama yerine `github.com/QuantumNous/new-api/service.test`,
Go 1.27.0, Linux/amd64, CGO kapalı test build'ini gösterdi. `go tool nm` gerçek
`service.TestSandbox*` sembollerini doğruladı. Binary çalıştırılmadı. Yalnız tam
dosya yolu ile `Remove-Item -LiteralPath` kullanıldı; sonrasında yokluğu doğrulandı.

## `source/` üst seviye envanteri

```text
.agents/ .git/ .github/ bin/ common/ constant/ controller/ docs/ dto/
electron/ i18n/ logger/ middleware/ model/ oauth/ pkg/ relay/ relaykit/
router/ scratch/ service/ setting/ third_party/ tools/ types/ uploads/
web/ worker/
.dockerignore .env.example .gitattributes .gitignore = AGENTS.md CLAUDE.md
COMPLETED-2026-12-06.txt docker-compose.dev.yml docker-compose.yml Dockerfile
Dockerfile.dev go.mod go.sum IMPLEMENTATION-AUDIT-2026-12-13.md
IMPLEMENTATION-PLAN-2026-12-08.md LICENSE main.go makefile new-api.service
NOTICE README.en.md README.fr.md README.ja.md README.md README.zh_CN.md
README.zh_TW.md run_continuous_tests.ps1 sandbox-seccomp.json
THIRD-PARTY-LICENSES.md VERSION
```

- Recursive aday taraması `.git`, `node_modules`, `vendor`, `third_party` ve
  reparse-point dizinlerini takip etmedi. Kalan alanda `.exe/.db/.log/.test` adayları
  olarak yalnız `worker/binaries/BYOG Worker.exe` ve
  `worker/binaries/BYOG Worker Kurulumu.exe` bulundu. İkisi de Git'te izlenen
  dağıtım dosyasıdır ve korundu. Atlanan bağımlılık ağaçları için “boş” iddiası yoktur.
- `worker/binaries/` altındaki Windows kurulum/worker, Linux/Android/macOS binary
  ve APK dağıtımları korundu. `bin/` SQL migration ve test scripti içerir; silinmedi.
- `uploads/fine_tuning/`, web build çıktısı, bağımlılıklar, `.git`, üçüncü taraf
  kaynakları ve scratch çalışmaları korunur. Canlı veri olarak kullanılmadıkları
  kanıtlanmadıkça `.db`, uploads veya loglar disposable kabul edilmez.
- `source/=` ve `VERSION` sıfır byte olsa da Git'te izlenir; anlamları belirsiz
  olduğundan silinmedi. Uzantı veya yaş tek başına silme gerekçesi sayılmadı.
- Temizlik source Git ağacında dosya silmedi; yalnız bu belge ve kabul kaydı
  güncellemesi commit edilir. Ana dizindeki test çıktısının kaldırılması Git dışıdır.
