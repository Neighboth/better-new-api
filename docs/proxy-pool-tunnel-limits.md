# Anonymous tunnel pool — architectural limits

This note records what the unified Psiphon/VPNGate tunnel pool can and cannot
guarantee. It exists so the acceptance checklist does not read a configuration
ceiling as a measured result.

## 24 is a ceiling, not 24 distinct public IPs

- `psiphonTunnelPoolSize = 24` (`service/psiphon.go`) is the value written into
  the core's `TunnelPoolSize` configuration. It bounds how many tunnels the
  process may ask the core to keep alive; it is not evidence that 24 tunnels
  exist, and it is not evidence that 24 distinct egress addresses exist.
- The same applies to `vpngateDefaultWarmPoolSize = 24`
  (`service/vpngate.go`): a warm-slot target for the local pool, not a promise
  about address diversity.

## Exit addresses are chosen by the provider, not by this gateway

- Psiphon selects the egress for each tunnel server-side. This gateway only
  observes addresses by probing through the local SOCKS endpoint. A probe that
  returns the same address twice records one row, not two.
- VPNGate diversity is bounded by the public candidate list at that moment. If
  the feed offers few reachable servers, the pool serves fewer distinct
  addresses than its slot target.
- Several tunnels behind one NAT (or one carrier-grade NAT) share a single
  public address. Two live tunnels can therefore legitimately report the same
  IP; that is a property of the network, not a reporting bug.

## Rotation does not guarantee a new address

`RotateUnifiedAnonTunnel` asks for a different exit after a transport failure.
The provider may honour that with a different region/IP, or may return the same
one. The code never claims a rotation produced a new address unless a probe
observed one.

## Observed rows are progressive and reset on reconnect

- `PsiphonRuntimeStatus.Exits` contains only addresses observed by probes since
  the tunnel connected. It is deduplicated and capped at
  `min(tunnelCount, 24)`.
- `TargetTunnels` is deliberately omitted from the payload: a configured pool
  size is not a live measurement.
- On reconnect or restart the observation list starts over, so the count can
  legitimately fall back to zero or one. The UI shows "observed of total"
  rather than a fixed ratio for this reason.
- VPNGate slots report per-slot rows (`VPNGateSlotSummary`); a slot whose last
  probes failed is `error`/`degraded` and carries no traffic.

## What the tests prove — and what they do not

- The Go tests use RFC 5737 / RFC 3849 documentation addresses
  (`192.0.2.x`, `198.51.100.x`, `203.0.113.x`). They prove the reporting
  contract: distinct rows, dedup, the `min(tunnelCount, 24)` cap, the reset on
  reconnect, and that a disabled channel reports no exits.
- They do **not** prove live exit diversity. Live evidence needs the
  `psiphon-tunnel-core` binary and outbound network access, neither of which is
  present on the development host used for this work.
- No container, privileged mode, host networking or additional port was
  introduced to manufacture that evidence. Doing so would trade a documented
  limitation for a real security regression.

## How to obtain live evidence

On a Linux host with the tunnel binary and outbound access: start the channel,
let the probe budget run (`psiphonExitProbeWorkers = 4`, 8s per probe, 40s
budget), and compare `exits[].egress_ip` against the tunnel count reported by
the core's notices. Distinct rows at or below `min(tunnelCount, 24)` confirm
the contract; identical rows confirm the NAT/provider constraint described
above.

## Public-list observations and the channel admission gap

Public sources are scheduled hourly (first check one minute after
startup). This is a process-local timer, not a persistent wall-clock job.
Disabled refresh, stale files, source failures and rate limits may skip work.
There is no per-source or per-sweep endpoint-count cap. Plain-text feeds stream
to private temporary spool files, and candidates are imported in 500-row database
transactions. Individual malformed lines are bounded; individual JSON API pages
retain a size guard. Geonode pagination follows its advertised `total/page/limit`
and fails closed if that metadata is incomplete or pages end early. Up to four
source downloads run concurrently. Health probes are separately serialized and
walk due records in keyset batches; entries in cooldown do not starve later pages.

The anonymous-channel detail API exposes a separately paginated `public_lists`
section with `check_scope: "egress_only"`. It lists recent successful generic
egress observations, not confirmed working responses from that channel. A
completed application response of at least 64 KiB may supply passive throughput;
it includes consumer delays, expires, and is not line capacity. Missing samples
are represented as `null` (displayed as an em dash), never as an estimated speed.

Anonymous channels may use managed tunnels and public pools. Ordinary multi-key
channels have a separate assignment card and may use only manually entered
proxies (`SourceName == ""`); managed Psiphon, VPNGate and other tunnel entries
are excluded from manual, automatic and rebalance assignments for those channels.
Ordinary explicitly configured channel proxies remain supported.
**The requested per-channel/model
pre-admission probe is not implemented yet**: the existing assignment path still
accepts generic egress health. The UI warning is not a replacement for that gate.

## Psiphon runtime packaging and limits

Psiphon remains an external `psiphon-tunnel-core` process, not a Go library
embedded in the gateway. On supported Linux amd64 and Windows 386/amd64 hosts,
the service now provisions the executable and its upstream `LICENSE` under
`uploads/psiphon/runtime/<revision>/<platform>` on demand. Downloads use HTTPS
without redirect following, a three-minute deadline, exact byte-count/SHA-256
verification, private files/directories, and atomic publication. Cached bytes
are rehashed before use. An explicit operator `PSIPHON_BINARY_PATH` is still
accepted; unpinned PATH and Dockerfile binaries are no longer discovered.

The artifact repository revision is pinned, but its commit is not publisher
signed. SHA-256 pins detect changed bytes; they do not prove publisher identity.
Only Linux amd64 and Windows 386/amd64 artifacts were found. Linux ARM and other
platforms fail explicitly. Windows download/install/CLI interoperability was
tested; Linux bytes and hash were checked, but Linux CLI execution and a real
Linux image/runtime were not verified here. Runtime install requires outbound
HTTPS and a writable persistent `uploads` path. No additional container, host
port, privileged setting, root mode, or Docker build-time dependency was added.

VPNGate uses the existing embedded pure-Go client; that does not establish live
diversity or channel compatibility.

Tor, WARP and WireGuard have additional research notes in
`network-client-libraries.md`. WireGuard needs authorized peer configuration and
egress infrastructure. The current embedded WARP path uses WireGuard; its
protocol investigation is recorded below. No arbitrary keys, invented peers,
unmeasured exit rows, or disabled TLS/signature checks should stand in for
working connectivity.

## WARP protocol investigation

A production-host investigation found that the embedded WireGuard client sent
handshakes to several Cloudflare endpoints and UDP ports but received no replies.
Changing the WireGuard destination to port 443 does not turn it into MASQUE.

The official Cloudflare Linux client was then tested in a temporary, isolated
Docker bridge container, without host networking, published ports or production
mounts. Client `2026.9.3927.0` connected in proxy mode with tunnel protocol
`MASQUE`; an HTTPS request through its local SOCKS proxy returned HTTP 200 and
Cloudflare's trace reported `warp=on`. The client also reported an unstable
network. This proves a working alternative protocol on that host, rather than
proving that every tunnel will remain healthy.

The application's embedded WARP integration still uses WireGuard. Adopting the
official MASQUE proxy requires an explicit managed-client lifecycle and health
integration; the successful investigation is not an in-application fix. The
temporary research container is removed after collecting the result.

Official references:

- https://developers.cloudflare.com/warp-client/get-started/linux/
- https://blog.cloudflare.com/faster-sase-proxy-mode-quic/
