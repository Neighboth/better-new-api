# Isolated webpage rendering

Isolated server-side renderer for the authenticated Playground webpage-fetch
tool. Ordinary readable HTML remains available without it (`rendered: false`).
JavaScript-only shells require a working renderer by default; missing or failed
rendering returns an explicit error, never a successful metadata-only result.
Callers can send `render: false` to opt into partial text-only output or
`render: true` to require rendering even for an ordinary HTML page.
A render failure never falls back to a host browser or disables its sandbox.

## Explicit text-only output

Without renderer configuration, the fetcher sends an SSRF-checked public GET and
extracts readable text. A transient `502`, `503` or `504` is retried once only
when `Retry-After` is absent or at most two seconds; `429` and other statuses are
never retried. Client-rendered shells (for example a SPA with an empty `#root`
and script bundles) cannot be executed by the text fetcher. For those pages it
returns title/metadata only when the caller explicitly chose `render: false`,
sets `requires_javascript: true`, and includes a notice in the markdown. Default
reads of those pages instead propagate renderer unavailable/busy/timeout,
upstream HTTP, empty DOM or access-challenge errors. Metadata is not rendered DOM.

## Private Unix socket deployment (preferred)

Run `broker.py` as a host service. The API container needs neither Docker CLI
nor the Docker socket. Copy `broker.py`, `seccomp.json` and the supplied systemd
unit to a root-owned `/opt/pixrouter-renderer` installation. Build the image,
record an approved `@sha256:` digest, and fill in `broker.env.example` as
`/etc/pixrouter-renderer.env` (root-owned, mode 0600). Install
`pixrouter-renderer.service` in `/etc/systemd/system`, then run:

```sh
systemctl daemon-reload
systemctl enable --now pixrouter-renderer.service
```

`WEBPAGE_RENDERER_CLIENT_UID` must match the API's runtime UID and GID, normally
10001. The broker creates a root-owned 0750 directory with that group and a 0600
socket owned by that UID. Mount `/run/pixrouter-renderer` read-only into the API
at the same path, and configure:

```sh
WEBPAGE_RENDERER_SOCKET=/run/pixrouter-renderer/render.sock
```

Mount the directory, rather than the socket inode, so a broker restart can
replace the socket. Do not expose this service over TCP or share the directory
with unrelated workloads. Peer credentials restrict callers to the configured
UID. The host launcher accepts only a start URL followed by the bounded resource
protocol; the image, security profile and Docker arguments are fixed by the
operator. At most two workers run, with a 30-second launcher deadline and bounded
traffic/buffers. The API continues to enforce SSRF and resource-response limits.

The supplied `pixrouter-bwrap-userns.apparmor` profile is for the separate code
sandbox on Ubuntu restricted-userns hosts. Install/load it on the host and set
`PLAYGROUND_SANDBOX_APPARMOR_PROFILE=pixrouter-bwrap` in the API. This does not
replace the browser seccomp profile, delegate cgroups, or disable global AppArmor
policy. See `.env.example` for the private-container cgroup bootstrap contract.

## Direct Docker deployment (legacy)

Requires a dedicated Linux Docker host with cgroup memory/CPU/PID enforcement,
unprivileged user namespaces and Chromium sandbox support. Build and inspect the
image before enabling it:

```sh
docker build -t new-api-webpage-renderer:1.65.2 tools/webpage-renderer
export WEBPAGE_RENDERER_IMAGE=new-api-webpage-renderer:1.65.2
export WEBPAGE_RENDERER_SECCOMP=/absolute/path/to/tools/webpage-renderer/seccomp.json
```

Image and seccomp paths are server-owned configuration, not request parameters.
Use an approved image digest in production and update Playwright and its image
together. The Docker CLI needs the daemon; do not mount its socket in the browser
worker. Docker access from the API process itself is privileged infrastructure;
prefer a dedicated host/daemon, not a daemon shared with sensitive workloads.

The seccomp allowlist is based on the approach in Microsoft's [Playwright Docker
guide](https://playwright.dev/docs/docker) and [v1.65.2 example profile](https://github.com/microsoft/playwright/blob/v1.65.2/utils/docker/seccomp_profile.json),
with a reduced syscall set, explicit clone3 fallback and x86-64/ARM64 targets.
It retains namespace syscalls needed by Chromium; it does not use
`seccomp=unconfined`, root, `--no-sandbox`, host networking or host mounts.
If the kernel/profile cannot run the sandbox, fix deployment rather than weakening
isolation. Desktop tests alone do not establish kernel or cgroup behavior.

## Bounds and network policy

- Two renders per API process, 40-second total reader budget, 12-second text
  budget, 25-second render host deadline, 24-second worker deadline.
- 512 MiB RAM and swap ceiling, one CPU, 128 PIDs, read-only root, non-root user,
  no capabilities, no new privileges, bounded tmpfs/shared memory, no host mounts.
- `--network=none`: browser traffic can only use intercepted GET resource requests
  sent over stdin/stdout. No WebSockets, direct DNS, POSTs, service workers,
  downloads, nested documents or binary media through the broker.
- 64 requests, 2 MiB per decoded response, 8 MiB aggregate, 32 KiB response headers,
  eight seconds per resource. All HTTP redirect hops return through the broker.
- Only HTTP(S) ports 80/443; no URL credentials or private/reserved IPs, even if
  general fetch settings allow them. Existing admin domain/IP/port filters narrow
  access. DNS answers are checked at dial time and connections use validated IPs.
  Environment proxies, insecure TLS settings, cookies and caller headers are not
  inherited. Cookie and authentication response headers are not forwarded.
- 24,000 rendered text characters and 1,024 title characters. This is readable
  page text, not a faithful visual snapshot. Navigation waits for DOMContentLoaded
  and readable DOM, not network idle. Interactive POST-only/login content can
  fail by design. Empty DOM and anti-bot challenges are not successful content.
- HTTP 429 stops the render, including for subresources. Text and rendered fetches
  share a per-process hostname cooldown, including redirect hops. A full table
  (1,024 active or cooling hosts) fails closed. The API returns `Retry-After` in
  seconds; no automatic retries are scheduled. This is not a multi-replica limit.
- Cancellation or errors explicitly remove only the uniquely named render worker.
  An API crash can leave a daemon-owned container; the worker's own deadline exits
  it, but the operator must monitor and reap orphaned `webpage-render-*` containers.

Do not use this tool to bypass authentication, CAPTCHA, anti-bot checks or provider
rate limits. It has no retries or identity rotation.

## Verification

`node --test tools/webpage-renderer/render.test.mjs` exercises the actual worker
and Chromium with a controlled stdin/stdout resource broker: hydrated text,
blocked POST/nested frames/WebSockets, empty DOM, challenge/upstream errors,
broker timeout and stdin cancellation. It requires Node, Playwright and its
Chromium; `RENDERER_SCRIPT` can select an exact worker copy. Running this on a
desktop does not verify the pinned image, network namespace or cgroup limits.

`go test ./service -run WebpageRender` exercises resource budgets, URL/dial policy,
redirect handling, credential stripping and the broker protocol without public
network requests. `go test ./controller -run PlaygroundFetch` checks explicit
unavailable rendering fails closed. Linux integration verification must additionally
load a controlled JS-rendered page and test cgroup OOM/timeouts, blocked egress,
private redirects/rebinding, cancellation and container removal before enabling.

After configuring the dedicated Linux daemon, image and profile above, run from
the repository root:

```sh
WEBPAGE_RENDERER_TEST_LINUX=1 go test ./service -run '^TestWebpageRenderLinuxWorker$' -count=1 -v -timeout=90s
```

This opt-in test starts the actual worker, serves a controlled script and fetch
through an in-memory broker transport, inspects Docker's configured limits and
checks removal after success and cancellation. A skip is not a pass. It does not
prove kernel enforcement under pressure, real DNS/egress or deadline cleanup.

Round 7 also exercised the private socket on the production Linux host: a client
running as UID/GID 10001 supplied a controlled JavaScript page through the real
broker and isolated browser; hydrated text was returned in 3.39 seconds, and no
`webpage-render-*` container remained afterwards. This verifies that deployment
path. It does not establish that arbitrary public sites permit automated reads,
or replace OOM/load/real-egress testing.
