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

Public sources are scheduled every 12 hours (first check one minute after
startup). This is a process-local timer, not a persistent wall-clock job.
Disabled refresh, stale files, source failures and rate limits may skip work.
At most 500 parsed endpoints per source and 4000 unique candidates per sweep
are admitted to inventory; 4000 is not a database-size limit. Up to four source
downloads run concurrently. Health probes are separately serialized and budgeted.

The anonymous-channel detail API exposes a separately paginated `public_lists`
section with `check_scope: "egress_only"`. It lists recent successful generic
egress observations, not confirmed working responses from that channel. A
completed application response of at least 64 KiB may supply passive throughput;
it includes consumer delays, expires, and is not line capacity. Missing samples
are represented as `null` (displayed as an em dash), never as an estimated speed.

Managed pool assignments are restricted to anonymous channels. Ordinary explicitly
configured channel proxies remain supported. **The requested per-channel/model
pre-admission probe is not implemented yet**: the existing assignment path still
accepts generic egress health. The UI warning is not a replacement for that gate.

## Dependency packaging is still incomplete

Psiphon runs an external `psiphon-tunnel-core` executable found by
`findPsiphonBinary` (environment path, PATH, `data/bin`, or standard binary paths).
It is not embedded in the gateway executable, and the runtime does not download
it into `uploads`.

The existing `Dockerfile` already attempts to compile Psiphon during the image
build and copy it into the same image at `/usr/local/bin/psiphon-tunnel-core`.
If that optional step succeeds, no manual binary download or extra container is
needed. Build failure is tolerated with an empty placeholder, removed from the
final image, so an otherwise successful image build does not prove Psiphon is
included. The source checkout is unpinned. This delivery does not change the
Dockerfile or verify an actual image build; reliable automatic packaging across
supported platforms remains open.

VPNGate uses the existing embedded pure-Go client; that does not establish live
diversity or channel compatibility.

Tor, WARP and WireGuard have research notes in `network-client-libraries.md`, not
working lifecycle/dialer integrations or live popup sections. WireGuard also needs
authorized peer configuration and egress infrastructure; WARP registration and
authorized server/redistribution use must be resolved. No arbitrary keys, invented
peers, unmeasured exit rows, or disabled TLS/signature checks should stand in for
those requirements.
