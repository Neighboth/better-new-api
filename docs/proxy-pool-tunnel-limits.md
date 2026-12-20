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
