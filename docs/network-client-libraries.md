# Tor, WARP and WireGuard options in Go — research record

This note answers "is there a Go library or a path for Tor, WARP and
WireGuard?" It records what exists, what each option costs, and why none of
them was wired into the gateway in the December 2026 round. The proxy pool
keeps using plain `ip:port` HTTP/SOCKS sources; this is a documented
limitation, not a silently skipped feature.

## Baseline: what this gateway already runs in-process

- **Psiphon** runs as an external `psiphon-tunnel-core` binary started with
  `os/exec` (`service/psiphon.go`), not as a Go library integration. On supported
  Linux amd64 and Windows 386/amd64, `service/psiphon_runtime.go` automatically
  provisions the pinned upstream binary and LICENSE beneath the private
  `uploads/psiphon/runtime` tree. The gateway itself does not embed the binary.
  The upstream revision is pinned but unsigned; SHA-256 pins are integrity
  checks, not publisher signatures. Other platforms fail explicitly. Windows
  install/CLI interoperability passed; Linux artifact execution and image build
  were not verified. See `docs/proxy-pool-tunnel-limits.md`.
- **VPNGate** runs fully in-process: the OpenVPN-style client under
  `third_party/minivpn` plus `service/vpngate_embedded.go` register a dialer
  for `vpngate://` URIs, so no extra binary and no extra host port are used
  (`service/http_client.go` routes the dial through it).

Any new tunnel type has to clear the same bar as those two: no privileged
mode, no host networking, no extra published port, and a reviewed dependency
source, license and lifecycle.

## Tor

| Option | Form | CGo / external process | Notes |
| --- | --- | --- | --- |
| `github.com/cretz/bine` | controller + SOCKS API around a Tor process | needs a `tor` binary, or a statically linked Tor embedded in the image | MIT, mature, closest thing to a standard; exposes `net.Conn`/`net.Listen` style APIs and v3 onion services |
| `github.com/gen2brain/go-arti` | Arti (the Rust Tor client) compiled to WASM, run under `wazero` | no CGo, no external binary | newest path, but pulls a WASM runtime and a large artifact into the build |
| `github.com/bounce-chat/go-arti` | Arti via CGo | CGo, static Arti | requires a C toolchain in the build |
| `github.com/cvsouth/tor-go` | pure Go Tor client + SOCKS5 | self-contained | younger project, smaller audit trail |
| `github.com/opd-ai/go-tor` | thin wrapper | depends on how Tor is supplied | convenience layer only |

Practical read: the two realistic routes are **bine + a `tor` binary** (well
understood, but a new process to supervise, and a new binary in the image) or
**go-arti** (no external process, but a WASM runtime inside the gateway).
`third_party/minivpn/obfs4` already contains obfs4 transport code, which is
useful if Tor ever arrives, but it does not give a Tor client on its own.

Cost if integrated: process supervision and health checks, a SOCKS listener
per pool (loopback only), egress IP probing through it, license review
(Tor is BSD-style; the bundled obfs4 is BSD), and an image-size/security
review for whatever binary or WASM artifact is shipped.

## WARP (Cloudflare)

| Option | Form | Notes |
| --- | --- | --- |
| `gitlab.com/ProjectWARP/warp-go` | registers a WARP device and exports a WireGuard configuration | configuration generator, not a tunnel |
| `canalpeer.com/core/warp` | userspace `wireguard-go` + gVisor netstack tunnel | no root, no TUN device |
| `iprodev/LightWarp` | multi-tunnel WARP SOCKS5 pool | vendored `wireguard-go`, wgcf-style registration, closest to what a proxy pool would want |
| `github.com/ViRb3/wgcf` | CLI/config generator (WARP account + WireGuard config) | Go, but produces config rather than running a tunnel |

Practical read: WARP is WireGuard plus a registration service, so every
option bottoms out on `wireguard-go`. The interesting one for this project is
a multi-tunnel SOCKS5 pool, because the proxy pool consumes `ip:port`
listeners, not interfaces.

Cost if integrated: account/registration abuse surface (WARP credentials are
per-device keys), long-lived connection state, and a userspace network stack
(gVisor) in-process — a real increase in attack surface for a gateway that
currently only dials TCP.

## WireGuard

| Option | Form | Notes |
| --- | --- | --- |
| `golang.zx2c4.com/wireguard` | official `wireguard-go` userspace implementation | device + `netstack` (gVisor) for pure-userspace operation; needs a peer config and a route/DNS story |
| `golang.zx2c4.com/wgctrl` | configures an *existing* WireGuard interface via netlink | requires the kernel module and an already-created `wg0`, i.e. host-level privileges |

Practical read: `wgctrl` is out immediately — it needs a kernel interface and
the privileges this deployment refuses to grant. `wireguard-go` with netstack
is the only userspace-only path, and it still needs a peer endpoint, key
handling and address routing implemented by us.

## Why none of them landed in this round

1. **Tor/WARP/WireGuard are not being integrated in this round.** Research does
   not supply authorized peer credentials, WARP registration/redistribution
   rights, or measured distinct exits.
2. **Every candidate adds either an external binary (Tor), a CGo/WASM toolchain
   (Arti), or a userspace network stack (WARP/WireGuard)**. Each needs a
   license audit, a supply-chain review and a security review before it can
   sit next to billing code.
3. **The pool contract is `ip:port` proxies.** A tunnel client only becomes
   useful when it exposes a local SOCKS5/HTTP listener, which means new
   lifecycle code (start/stop/reconnect/health) of the kind already written
   twice — once for Psiphon, once for VPNGate.

## Suggested order if this is ever pursued

1. `wireguard-go` + netstack behind the existing embedded-tunnel dialer
   pattern (`vpngate_embedded.go`), because it needs no new binary and no
   privileges.
2. `cretz/bine` + a pinned `tor` binary, reusing the external-process
   supervision already written for Psiphon.
3. WARP last: it reuses (1) but adds registration/credential handling.

Until then, Tor/WARP/WireGuard are **not available as pool transports**; the
pool serves HTTP/HTTPS/SOCKS4/SOCKS5 sources only.
