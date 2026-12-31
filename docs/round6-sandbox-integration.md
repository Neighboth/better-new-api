# R6-01 / R6-02 / R6-22 — entegrasyon ve kabul kaydı

> **31 Aralık 2026 merkezi entegrasyon notu:** Ortak router, normal/hızlı
> migration ve sekiz locale/static-key birleştirmesi ana çalışma ağacında
> tamamlandı. Aşağıdaki ajan teslimine ait “ekleyin”, “ana oturumda kaldı” ve
> geçici derleme/typecheck engeli kayıtları teslim anının tarihsel kaydıdır;
> güncel açık iş listesi değildir. Son doğrulama ve gerçek erişim sınırları için
> [Round 6 kabul kaydı](ROUND6-ACCEPTANCE-2026-12-30.md) esas alınır.
> Yerel fixture sonucu canlı sağlayıcı veya production kabulü sayılmaz.

30 Aralık 2026. Bu dosya ajan 153'ün uygulama/yerel kanıt kaydıdır; production
kabulü değildir. Compose, commit/push, ayrıcalıklı host komutu veya alt ajan yok.
Diğer ajanların değişiklikleri korunur. Genel router/main/model/locale dosyaları
ana oturuma aittir.

## Ana oturumun birleştirmesi gereken bağlantılar

1. Bu çalışma ağacındaki `router/api-router.go` blog grubunda
   `OPTIONS/GET/HEAD/DELETE/POST/PUT/PATCH /api/blog/proxy` satırları ve
   `BlogProxyRateLimit` ile anonim gövde limiti zaten duruyor. POST
   `?grant=1` issuer'ıdır; ayrı herkese açık grantsiz fetch rotası eklemeyin.
   `controller.BlogProxyOptions` ve `controller.BlogProxy` kendi CORS
   başlıklarını yazar: yetkisiz yanıtta `Access-Control-Allow-Origin` silinir,
   başarılı grant/iframe kabulünde yalnızca `null` yazılır. `/api` grubu bu
   ağaçta genel `middleware.CORS()` kullanmıyor; ana oturum genel CORS
   eklerse `/api/blog/proxy` için wildcard/kimlik bilgili CORS üretmemeli.
2. Genel middleware `OPTIONS` isteklerini route'a ulaşmadan 204 ile kesiyorsa
   `/api/blog/proxy` bunun dışında kalmalı. Grantli JSON POST ve opaque-origin
   iframe preflight/request sözleşmesi ancak böyle çalışır.
3. `main.go` içindeki `service.RunPlaygroundSandboxWorker()` çağrısı
   `InitResources()`/DB/cache/secrets yüklenmeden **önce** kalmalı (bu ağaçta
   `main.go:64`). `controller.StartPlaygroundCleanupWorker()` çağrısı DB
   hazır olduktan sonra kalmalı (`main.go:216`).
4. Playground route'ları `router/api-router.go:600-617` arasındadır. Yeni DB
   şeması yoktur; `model.PlaygroundChat` ve `model.PlaygroundDownloadFile`
   migration'ları `model/main.go:353-354` içinde zaten kayıtlıdır.
5. **Tamamlanan indirme bağlantısı:**
   `GET /api/playground/downloads/:file_uuid`, `middleware.UserAuth()` ve kayıt
   sahipliğiyle bağlıdır. Frontend dashboard `Authorization` ile `api.get<Blob>`
   kullanır. Sahip 200, diğer hesap 404, misafir 401, expired 410; private/no-store,
   `os.OpenInRoot` containment ve gerçek Blob indirmesi doğrulandı. Rastgele UUID
   tek başına erişim izni değildir.
6. `round6-sandbox-translations.json` içindeki 5 yeni blog anahtarı sekiz dile
   çevrilidir; genel locale dosyalarına aktarın. Kaynakta literal `t(...)`
   anahtarları vardır. Genel build, locale sync ve gerçek router kabulü ana
   oturumda tekrarlanmalı.

## R6-01 — uygulanan sözleşme

- Issuer `POST /api/blog/proxy?grant=1`: exact site `Origin`, JSON,
  `X-Blog-Reader: 1`, yayımlanmış post ve birebir localized blok eşleşmesi.
  Token 5 dakika, 128 istek; process-local store en çok 2048 kayıt. Token post,
  locale/source revision, blok, HTTPS origin, yöntemler ve okur IP+UA'sına bağlı.
- İzinler varsayılan GET/HEAD/POST; `methods="GET,HEAD"` ile daraltılabilir.
  Her hedef aynı yayımlanmış origin'e ait ve public-only DNS-pinned olmalı.
  Redirect, URL credentials, host-cookie/header aktarımı yok. Yanıt no-store.
- Author script yalnız opaque-origin `sandbox` + `credentialless` iframe'de.
  Grant hazırlanırken/başarısızken/expired iken script çalışmaz. Yayımlanmamış
  preview inert; otomatik token yenileme yok, kullanıcı Retry ile ister.
- Fetch/XHR/nested iframe rewrite yalnız proxy yoluna izin veren CSP kullanır;
  site origin'inin tamamına connect/frame izni verilmez. Server-mode forms
  kapalıdır. Upstream XFO veya CSP frame-ancestors kaldırılarak aşılmaz; inert
  açıklamalı 403 ve orijinal hedef ayrımı vardır.
- Anonim okura açık yayımlanmış blok otomatik istemci tarafından da okunabilir.
  Bu insan/bot ayırma veya endpoint'i gizleme garantisi değildir. Kısa/bounded
  grant ve yayımlanmış hedef/yöntem sınırı açık proxy'yi engeller. Restart veya
  farklı instance token'ı fail-closed reddeder; sticky routing ya da eşdeğer
  bounded ortak grant store çok-instance kurulumunda ayrıca gerekir.

### Yerel kanıt

- İlk grantsiz proxy regresyonları FAIL, grant kontrolü sonrası PASS.
- `go test ./controller ./service -run 'TestBlogProxy|TestBlogPublishedServer|TestReadWebpage|TestPlaygroundFetch|TestWebpageRender' -count=1 -timeout=90s`
  → controller PASS .216s, service PASS .271s (önceki yerel koşu).
- `web/`: `bun run test src/features/blog --maxWorkers=1 --testTimeout=20000`
  → 6 dosya / 52 test PASS, 76.42s; `bun run typecheck` PASS.
- `web/`: `bun build ./src/features/blog/components/__tests__/browser/entry.tsx --outdir "$env:TEMP\opencode\round6-blog" --entry-naming '[name].[ext]' --target browser --minify` PASS.
- PowerShell, repo kökü:

  ```powershell
  $env:BLOG_PROXY_BROWSER_INTEGRATION='1'
  $env:BLOG_BROWSER_BUNDLE="$env:TEMP\opencode\round6-blog\entry.js"
  $env:BLOG_BROWSER_SCREENSHOT="$env:TEMP\opencode\round6-blog.png"
  go test ./controller -run '^TestBlogProxyBrowserIntegration$' -count=1 -timeout=100s -v
  ```

  → ilk PASS controller 2.086s; 30 Aralık 2026 son tekrarında güncel controller
  test binary'si ile **PASS 3.89s**, `page_errors: []`; screenshot
  `docs/round6-blog-server-acceptance.png` (21.384 byte) olarak saklandı.
  Derlenmiş binary doğrudan çalıştırılırken çalışma dizini
  `source/controller` olmalıdır; çünkü Python doğrulayıcıya
  `../tools/blog-proxy-acceptance/verify.py` göreli yolu verilir.
  Gerçek production React/parser/API, Go handler ve iki kontrollü TLS origin
  kullanılır; yalnız public upstream connection/DNS sınırı certificate-verified
  ikinci local TLS server'a yönlendirilir. Grant, opaque origin, credentialless,
  preflight POST, iframe + proxied fetch, upstream embed refusal, grantsiz/
  foreign-origin/CSRF, yanlış hedef/yöntem/reader ve header sızıntısı sınanır.
  Normal `SetRouter` middleware zinciri kullanılmaz; yukarıdaki merkezi
  entegrasyonun yerine geçmez. Fixture: `tools/blog-proxy-acceptance/`.
- Sahip olunan 11 blog TS/TSX dosyasında `oxfmt --write`, `oxlint --no-ignore -c
  .oxlintrc.json`: 0 error / 4 warning. Son `oxfmt --check` 11/11 PASS (3.637s).

## R6-02 — uygulanan sözleşme

- Toplam okuma bütçesi 40s; text 12s, renderer 25s. Varsayılan JS shell okuması
  renderer hata/unavailable sonucunu metadata 200 ile gizlemez. Açık
  `render:false` partial/text-only davranışını korur; asla rendered:true sayılmaz.
- Renderer domcontentloaded + okunabilir DOM bekler; network-idle gerektirmez.
  Timeout, busy, unavailable, empty DOM, anti-bot/access challenge ve upstream
  HTTP ayrı hatalardır. Upstream 429 render/kimlik değişimiyle tekrarlanmaz.
- Gerçek worker WebSocket'i explicit kapatır; service worker, nested document,
  POST ve doğrudan ağ yok. stdin EOF pending broker yanıtlarını bitirir ve
  browser'ı kapatır; worker deadline browser'ı kapatır. Daemon cleanup ayrı sınırdır.

### Yerel kanıt ve ortam sınırı

```powershell
Copy-Item tools/webpage-renderer/render.mjs "$env:TEMP\opencode\round6-renderer\render.mjs" -Force
$env:RENDERER_SCRIPT="$env:TEMP\opencode\round6-renderer\render.mjs"
node --test tools/webpage-renderer/render.test.mjs
```

7/7 PASS, 26.03s: hydrated DOM, POST/nested ret, challenge, empty DOM,
WebSocket spy 0 upgrade, upstream403, cevapsız broker navigation_timeout ve
stdin iptali. Windows Python Playwright **1.63.0** driver'ına temp resolver shim
ile bağlanır; gerçek `render.mjs` byte kopyasıdır. Üretim pinned **1.65.2** image
değildir. WebSocket fixture düzeltme öncesi de geçti; bu alt test için yeni
FAIL→PASS iddiası yok. Reader ilk bounded/fail-visible regresyonları FAIL→PASS.

`docker info` Linux engine named pipe bulunamadı. Pinned container, cgroup OOM,
CPU/PID yükü, gerçek container removal ve production kabulü **BLOCKED**.

## R6-22 — uygulanan sözleşme ve güncel kanıt

### Çalışma alanı, kalıcılık ve kimlik

- Kalıcı dizin: `uploads/playground_workspaces/<user_id>/<chat_uuid>`.
  `chat_uuid` yalnızca `[A-Za-z0-9_-]{1,64}` olabilir; `../`, slash, boşluk,
  Unicode ve fazla uzun kimlikler sessizce başka sohbete yönlendirilmez.
- Aynı hesap/sohbet için process-içi kapı + Linux `flock` ile çapraz süreç
  kilidi alınır. Upload, download workspace okuma, kod çalıştırma, snapshot
  replacement, silme ve cleanup aynı kilidi kullanır.
- Guest, host workspace dizinini doğrudan yazabilir şekilde bağlanmaz. Host
  workspace salt-okunur `/run/workspace-seed` olarak bağlanır; guest'in
  `/workspace` dizini boyutu ayarlanan tmpfs'tir. Çalışma sonunda snapshot
  doğrulanır, staging'de kopyalanır, sonra atomik rename ile eski workspace'in
  yerini alır. Başarısız snapshot eski durumu korur; başarılı replacement
  silmeleri, executable bit'leri ve göreli npm `.bin` symlink'lerini korur.
- Paketler workspace içinde kalır: pip için `PIP_TARGET=/workspace/.pylibs`,
  npm için `node_modules`, Go için `.go-cache`/`.go-mod`; bunlar snapshot'a
  girer. İkinci komut aynı host workspace'inden seed edilir, böylece dosya ve
  paketler sonraki komutta görünür. Başka chat/hesap yolu bağlanmaz.
- Upload atomik `.upload-<uuid>` + `O_EXCL` + rename kullanır; symlink/hardlink
  üzerinden yazma ve workspace dışına çıkış dizin handle'larıyla reddedilir.
  Download workspace okuması da symlink'i takip etmez.

### Runtime, izolasyon ve kaynak sınırları

- Üretim yolu yalnızca Linux + bubblewrap + kullanıcı namespace + zorunlu
  cgroup-v2 ile çalışır. Windows/macOS veya bwrap/cgroup/runtime kökü eksik
  ortamda izolasyonsuz interpreter/Docker fallback yoktur; istek 503/
  `sandbox_unavailable` döner.
- Runtime kökü varsayılan olarak `/opt/playground-runtime` veya
  `PLAYGROUND_SANDBOX_RUNTIME_ROOT` ile değiştirilir. Bu kök API host'unun canlı
  `/usr`, `/bin`, `/lib`, `/etc` bağları yerine Dockerfile'daki ayrı
  `sandbox-runtime` stage'inden kopyalanır. Eksik/düzenlenebilir/grup-yazılır
  kök fail-closed'dur.
- Dockerfile `node:24.24.0-bookworm-slim` çoklu-arch manifest digest'i
  `sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202`
  ile pinlenir; Debian runtime stage'i Python/pip/venv, PHP, Ruby, Lua,
  golang-go, build araçları, git, CA ve Node/npm içerir. Image build bu
  makinede Docker engine olmadığı için yapılmamıştır; digest doğrulaması Docker
  Hub tag API metadata'sına dayanır.
- Cgroup yolu `PLAYGROUND_SANDBOX_CGROUP_ROOT` ile verilen delege edilmiş bir
  cgroup-v2 alt ağacı olmalıdır. Ürün kodu root/euid0, `/sys/fs/cgroup`
  dışında yol, cgroup2 FS, `cpu/memory/pids` controller'ı veya `cgroup.kill`
  yoksa worker başlatmaz. Her worker grubu:
  - `memory.max=<RAM>`, `memory.swap.max=0`, `memory.oom.group=1`;
  - `pids.max=128`;
  - `cpu.max=<percent*1000> 100000`;
  - `CLONE_INTO_CGROUP` ile process ilk komutundan önce gruba yerleştirilir.
- İptal/zaman aşımında `cmd.Cancel` cgroup `cgroup.kill=1` yazar; parent
  `cgroup.events populated 0` olana kadar en fazla 3 saniye bekler. Worker
  içindeki PID namespace cleanup'ı da `kill(-1)` sonrası PID 1/kendisi/zombie
  dışındaki process'lerin bitmesini 2 saniye bekler. Cleanup hatası yutulmaz;
  snapshot commit'inden önce görünür olur.
- Global governor RAM/CPU rezervasyonu yapar. Yeni güvenlik düzeltmesi:
  per-container değer global bütçeden büyükse değer sessizce global değere
  kırpılmaz; `ErrSandboxResourceLimitInvalid` ile istek reddedilir ve yönetici
  loglanır. Aksi halde governor başka sayıya, cgroup başka değere göre
  çalışırdı.
- Disk sınırı iki katmandır: guest tmpfs `--size=<storage>` ve host snapshot
  kopyası `maxBytes`/entry sayısı/depth ile bounded. Çıktı 128 KiB, broker frame
  4 MiB, HTTP gövdesi 2 MiB ile sınırlıdır.
- Ağ: guest'te harici network interface yoktur. HTTP/HTTPS ve CONNECT, host
  üzerindeki ortak public-only DNS-pinned dialer'dan geçer; loopback, private,
  CGNAT, link-local, metadata, site hostname/public IP ve host arayüz adresleri
  reddedilir. Redirect ve connection reuse aynı politikayı uygular. Ek host
  alias'ları `PLAYGROUND_SANDBOX_DENY_HOSTS` ile eklenebilir.

### Bu oturumda eklenen/doğrulanan son güvenlik düzeltmeleri

- İndirme kaydı artık `UserId` ile istek sahibini karşılaştırır; yabancı UUID
  404 döner. Depolama yolu `uploads/playground_downloads/<user_id>/` içinde
  kalmalıdır; dışarı/`..`/başka kullanıcı klasörü reddedilir. İstemciye ham
  host yolu veya worker stderr'i verilmez; gerçek neden sunucu loguna yazılır.
- Public ve authenticated artifact render gövdeleri 16 MiB ile sınırlıdır;
  bozuk JSON 400 `sandbox_invalid_request`, büyük gövde 413
  `sandbox_payload_too_large` döner. Render hataları artık ham `err.Error()`
  yerine sınıflandırılmış güvenli zarf ve log olarak döner.
- Artifact istekleri için dosya sayısı (200), tek dosya (2 MiB), toplam
  (16 MiB), env/query/body alan sayısı ve değer uzunlukları, method allowlist'i
  ve path traversal doğrulaması eklendi. Geçersiz artifact, sandbox
  çalıştırılmadan önce reddedilir.
- Chat kaydı 64 MiB JSON gövdesiyle bounded; download oluşturma gövdesi base64
  genişlemesi dahil 72 MiB ile bounded. Download quota kontrolü, dosya yazımı ve
  metadata kaydı process-içi mutex ile serileştirilir. Bu yalnız tek process
  içindir; çok instance için ortak quota/lock store gerekir.
- Cleanup/erişim yarışı kapatıldı: public artifact erişimi yalnız artifact
  doluyken `last_accessed_at` günceller; cleanup ise yalnız kayıt hâlâ eski
  cutoff altındaysa ve artifact doluysa satırı temizler. Cleanup ancak bu
  koşullu DB claim başarılı olursa workspace'i siler.

### Son FAIL → PASS kayıtları

- `model/playground_chat_cleanup_test.go`: önce yeni koşullu fonksiyonlar
  eksik olduğu için derleme FAIL; `TouchPlaygroundChatArtifact` ve
  `ClearStalePlaygroundArtifacts` sonrası ayrı model test binary'sinde PASS.
- `controller/playground_workspace_access_test.go`: ilk koşuda yabancı
  kullanıcı ve dış path 200 + `outside-secret` döndürdü; public render bozuk
  JSON'u yutup sandbox hatasını ham geçirdi ve büyük gövdeye 413 yerine 400
  verdi. Düzeltme sonrası üç senaryo PASS.
- `service/playground_resource_governor_test.go`: önce eksik sentinel/sabitler
  nedeniyle derleme FAIL; query testinin aynı map key'ini tekrar kullanması
  nedeniyle bir kez FAIL görüldü, unique key düzeltmesinden sonra governor ve
  artifact validation senaryoları PASS.

Çalıştırılan odaklı komutlar (Windows host, PowerShell):

```powershell
go test -c -o "$env:TEMP\opencode\round6-model.test.exe" ./model
& "$env:TEMP\opencode\round6-model.test.exe" -test.run='^TestStaleArtifactCleanupCannotClearATouchedChat$' -test.count=1 -test.v -test.timeout=60s
# PASS

go test -c -o "$env:TEMP\opencode\round6-controller.test.exe" ./controller
& "$env:TEMP\opencode\round6-controller.test.exe" `
  -test.run='^(TestDownloadPlaygroundFileEnforcesOwnerAndContainedStoragePath|TestPublicArtifactRenderRejectsMalformedAndOversizedJSONBeforeExecution|TestPlaygroundIdentityRejectsAliasesInsteadOfSilentlyChangingThem|TestPlaygroundUploadCannotOverwriteThroughAWorkspaceLink|TestPlaygroundDownloadRejectsWorkspaceLinkBeforeReadingOrCreatingRecord)$' `
  -test.count=1 -test.v -test.timeout=90s
# PASS; Windows'ta symlink gerektiren iki test SKIP (ayrıcalık yok)

go test -c -o "$env:TEMP\opencode\round6-service-final.test.exe" ./service
& "$env:TEMP\opencode\round6-service-final.test.exe" `
  -test.run='^(TestSandbox|TestWorkspace|TestAcquireSandboxSlot|TestRenderPlaygroundArtifact|TestWebpageRenderBroker|TestWebpageRender|TestReadWebpage)' `
  -test.count=1 -test.timeout=240s
# PASS
```

Linux cross-compile ve WSL çalıştırması:

```powershell
$env:GOOS='linux'; $env:CGO_ENABLED='0'
go test -c -o "$env:TEMP\opencode\round6-service-linux-final.test" ./service
Remove-Item Env:GOOS,Env:CGO_ENABLED
# cross-compile PASS

wsl.exe --exec /mnt/c/Users/simse/AppData/Local/Temp/opencode/round6-service-linux-final.test `
  -test.run='^(TestLinuxSandbox|TestSandboxRuntimeRequiresDedicatedCompleteRoot|TestWebpageRenderBrokerCancellation|TestWorkspaceSnapshot|TestWorkspaceCopy|TestSandboxNativeEntry|TestSandboxWebreadHelpers)' `
  -test.v -test.timeout=90s
# Runtime/native/snapshot/cancellation PASS.
# Bu ilk koşumda TestLinuxSandbox* ve TestIsolatedWorker runtime/delegasyon
# yokluğu nedeniyle SKIP idi. Aşağıdaki 31 Aralık merkezi kabulü bu engeli giderdi.
```

### Gerçek Linux kabulü için eklenen opt-in testler

`service/playground_worker_acceptance_linux_test.go`:

- `TestLinuxSandboxCgroupEnforcesAggregateLimits`: `memory.max`, `pids.max`,
  `cpu.max` değerlerini doğrular; 200 fork/background sleep altında
  `pids.current <= 128`; 64 MiB gruba 200 MiB allocation OOM ile ölür.
- `TestLinuxSandboxTimeoutKillsAllDescendants`: 64 çocuk süreçli kabuk 3 sn
  timeout sonrası 124 döner; cgroup cleanup hatası üretmez.
- `TestLinuxSandboxDiskQuotaStopsOversizedWrite`: 1 MiB tmpfs üzerine 10 MiB
  yazının reddedildiğini doğrular.
- `TestLinuxSandboxChatWorkspacePackagesAndIsolationPersist`: ilk komutta
  `persisted.txt`, gerçek `pip install six` ve `npm install is-odd`; ikinci
  komutta dosya + paketlerin yeniden kullanımı; ayrı workspace'te aynı dosyanın
  görünmemesi. Bu test gerçek ağ/paket kabulü için ayrıca
  `PLAYGROUND_SANDBOX_PACKAGE_INTEGRATION=1` ister.

Hazır bir Linux staging/delegasyon ortamında tam komut:

```sh
export PLAYGROUND_SANDBOX_INTEGRATION=1
export PLAYGROUND_SANDBOX_CGROUP_ROOT=/sys/fs/cgroup/playground-10001
export PLAYGROUND_SANDBOX_RUNTIME_ROOT=/opt/playground-runtime
# Paket/network kabulü onaylı çıkışta ayrıca:
export PLAYGROUND_SANDBOX_PACKAGE_INTEGRATION=1

go test ./service -count=1 -timeout=300s -v \
  -run '^(TestIsolatedWorker|TestLinuxSandbox|TestSandboxExecutesBasicCodeInsideIsolation|TestSandboxPublicHTTPFetchUsesCheckedBroker|TestSandboxPythonPublicHTTPSUsesCheckedProxy)$'
```

### 31 Aralık merkezi Linux kabulü ve kalan ortam sınırı

- Önceki WSL delegasyon/runtime engeli giderildi. Kullanıcı scope'u
  `systemd-run --user -p Delegate=yes -p DelegateSubgroup=agent` ile kuruldu;
  `cpu memory pids` controller'ları delege edildi. Ayrı Debian Bookworm runtime,
  SHA doğrulanmış Node `v24.24.0`, Go ve Lua ile kullanıcıya özel yaklaşık
  805 MiB runtime hazırlandı. Host-root, privileged veya izolasyonsuz fallback
  kullanılmadı; `docker-compose.yml` değiştirilmedi.
- `r6-worker-accept.log` içinde **sekiz üst seviye gerçek Linux testi PASS**,
  systemd `code=exited, status=0/SUCCESS` vardır. Testler JS/Python/Go/Lua/SQL/
  shell/WASM, public HTTP ve HTTPS, aggregate PID ve gerçek bellek OOM kill,
  timeout sonrası çocuk cleanup, 1 MiB disk aşımı, gerçek `pip install six`
  ve `npm install is-odd`, ikinci komutta paket/dosya kalıcılığı ve ayrı
  workspace izolasyonunu kapsar. Bu sonuç yalnız Linux cross-compile değildir.
- Aynı merkezi kabul zincirinde private runtime root `0770` ret/`0700` kabulü,
  guest namespace/capability/private-network ve 64 MiB workspace kontrollerini
  içeren 42 odaklı test PASS olarak kaydedildi. Kanıtların birleşik listesi
  [ana kabul kaydındadır](ROUND6-ACCEPTANCE-2026-12-30.md).
- Node `--jitless`, WebAssembly tabanlı `fetch` bağımlılığını kırdığı için
  kaldırıldı. V8 CodeRange için `RLIMIT_DATA` sanal rezervasyonuna 512 MiB pay
  eklendi; zorunlu `memory.max`, `memory.swap.max=0`, `memory.oom.group=1`,
  `pids.max=128` ve `cpu.max` grup sınırları korunur.
- Guest UID/GID `0:0`, hostname `sandbox`; `/proc/cpuinfo`, `stat` ve `meminfo`
  yalnız guest limitlerini gösteren dosyalara bağlanır. Diğer 18 host-global
  `/proc` girdisi salt okunur boş dosyalarla maskelenir. Kabul testi host
  canary'sini okuyamaz ve Node tek guest CPU görür.
- Docker Linux engine yokluğu nedeniyle pinned image build/gerçek container
  kabulü halen yapılmadı. WSL'deki ayrı runtime sonucu production Docker veya
  renderer image kabulünün yerine geçmez. Hedef sunucuda delegation, runtime
  izinleri, seccomp/userns, egress ve cleanup tekrar doğrulanmalıdır.
- Paylaşılan kernel syscall'ları host kapasitesi hakkında bilgi verebilir;
  önceki Node `os.totalmem()` gözlemi `8186920960` bayttır. `/proc` maskesi
  microVM düzeyinde host/sibling gizliliğini kanıtlamaz. Firecracker/gVisor
  güçlendirmesi uygulanmış veya production çoklu-tenant gizliliği garanti
  edilmiş sayılmaz.

## Resmi araştırma (başarıyla indirilen kaynaklar)

`curl.exe` ile `%TEMP%\opencode\round6-*` dosyalarına indirildi; başarısız
webfetch/Code Mode fetch timeout'ları araştırma başarısı sayılmadı:

- https://raw.githubusercontent.com/microsoft/playwright/main/docs/src/api/class-browsercontext.md
  (`routeWebSocket` v1.48+, page'den önce kurulmalı).
- https://raw.githubusercontent.com/containers/bubblewrap/main/bwrap.xml
  (yanlış `bubblewrap.xml` URL'si 404 verdi; bu başarılı kaynak).
- https://www.kernel.org/doc/html/latest/admin-guide/cgroup-v2.html
- https://gvisor.dev/docs/user_guide/rootless/
- https://raw.githubusercontent.com/firecracker-microvm/firecracker/main/docs/getting-started.md
- https://hub.docker.com/v2/repositories/library/node/tags/24.24.0-bookworm-slim
  (Docker Hub tag metadata; çoklu-arch index digest
  `sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202`
  ve amd64 manifest digest
  `sha256:1e2a191da7ef812346099744c3eabe9206ad21fdde53e9c2f5d2eaa76aeb60e0`
  doğrulandı; image build yapılmadı).
- https://raw.githubusercontent.com/nodejs/docker-node/main/24/bookworm-slim/Dockerfile
  (Node 24.24.0 bookworm-slim kaynağı).
- https://raw.githubusercontent.com/nodejs/node/v24.13.0/doc/api/cli.md
  (`--use-env-proxy`; Node 24.5+).

İlk araştırmada WSL'de delegasyon ve ayrı Linux runtime yoktu. Bu engel
31 Aralık merkezi kabulünde yukarıdaki kullanıcı scope'u ve ayrı runtime ile
giderildi. KVM/microVM kurulumu ve Docker image kabulü yapılmadı; host-root,
privileged, host-network, Docker socket veya izolasyonsuz fallback eklenmedi.
