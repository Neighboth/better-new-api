# Implementation tracker — 2026-12-08

This tracker is the durable checklist for the user request in this session.
Update each item's status and evidence before moving on; do not infer completion
from previous commits. `DONE` means code plus relevant tests pass; `BLOCKED`
means the required safe/environmental verification is unavailable; `OPEN` means
not implemented or not verified.

## Safety and scope constraints

- Never rotate identity/IPs or otherwise evade third-party 429 limits. For
  authorized proxy use, honor `Retry-After`, cooldown, capacity, health and
  bounded retries; never promise zero errors.
- Blog-provided content must not access the main site's cookies, storage,
  origin, or API keys. Sandboxed embeds cannot bypass cross-origin/CORS policy.
- Do not delete live databases/uploads, dependency trees, vendor content, or
  required binaries. Delete only artifacts proven to be disposable test output.
- Do not claim a production timeout/sandbox/provider issue is resolved without
  a reproducible test or required production/Linux environment evidence.
- Keep this checklist current across context compaction. Final report must list
  every DONE, OPEN, and BLOCKED item separately.

## Request checklist

1. DONE — Put the authenticated first-message CAPTCHA in a responsive, labeled
   verification panel above the composer. Added a regression test for accessible
   identification, ordering, and submit gating. Widget tests, frontend typecheck,
   scoped lint, and diff checks pass.
2. DONE — Replaced ticket-creation throttles with guest daily creates,
   authenticated daily creates, and a shared per-IP cooldown. Removed the
   previous active-session and route-level generic ticket-create limits. Added
   controller, middleware, and settings-form regression tests; focused tests and
   frontend typecheck pass. Go reports successful package tests but the Windows
   runner exits nonzero when it cannot unlink a finished test executable.
3. OPEN — Let generation stream while prompt moderation starts; stop the stream
   when a flagged moderation verdict arrives. Document/test the exposure tradeoff.
4. OPEN — Keep adjacent reasoning/thinking in one block when tool calls are
   interleaved; place tool cards inline at their event positions.
5. OPEN — Delete watermark assets from server storage when removed in settings.
6. OPEN — Make vertical video sizing correct in every Studio player context.
7. OPEN — Per-model Studio prompt length; apply the cap in the UI and optimizer;
   extend modality/capability/reference-count rules for independent and shared
   quotas (e.g. image 5 + video 10 with audio consuming shared slots).
8. OPEN — Make mobile headers consistent between home and console.
9. OPEN — Find old test `.exe`, `.log`, `.db` artifacts; remove only verified
   disposable artifacts, preserving required binaries/live data.
10. OPEN — Acknowledge Studio generation quickly and continue uploads/optimization
    asynchronously; avoid base64 reference payloads in the generations request
    and browser devtools; preserve tasks across navigation.
11. OPEN — Add safe interactive blog content and document it in the blog API
    popup; preserve strict origin isolation and do not promise CORS bypass.
12. OPEN — Render JS-heavy pages in the webpage-fetch tool with SSRF, time,
    memory, and network limits.
13. OPEN — Keep Studio download action visually consistent with other actions.
14. OPEN — Add persistent Studio recreate/edit actions, confirmation, eligible
    model selection, saved references/frames/details, audio preview, and asset
    cleanup on video deletion.
15. OPEN — Use site models/display names (ID fallback) in moderation selectors.
16. OPEN — Fix selector sizing/descriptions and complete moderation i18n for
    every shipped frontend locale.
17. OPEN — Add Discord video model toggle, separate chat/image/video channels,
    file references/start-frame command, and pinned instructional embeds.
18. OPEN — Evaluate Tor/WARP/ProxyLists/WireGuard from authoritative sources;
    implement only viable authorized modes with bounded resource usage and
    honest active counts/speed ordering. Do not scrape hundreds of sources or
    promise 24 connections without evidence.
19. OPEN — Assigned proxy/channel health checks and safe 429 cooldown/retry
    behavior (not IP replacement to evade provider limits).
20. OPEN — Correct Psiphon/VPNGate active peer tables and counts.
21. OPEN — Add a model selector to relay fallback settings.
22. OPEN — Fix slow-loading custom-navigation icons.
23. OPEN — Fix support/admin and ad selector labels, stacking, and mobile close.
24. OPEN — Fix Playground message text alignment to the left.
25. OPEN — Add separate sandbox upload/download bandwidth settings with unit
    selectors and actual enforcement.
26. OPEN — Diagnose long-running Studio video storage failures; preserve results
    or report actionable failure without silently losing jobs.
27. OPEN — Reproduce and fix sandbox 400 while retaining isolation; no unsafe
    fallback.
28. OPEN — For model suffix labels, fall back to another available locale when
    current locale is absent.
29. OPEN — Localize FAQ, API information, announcements, notifications, and
    timelines across all shipped frontend locales.
30. OPEN — Investigate whole-system hangs using evidence; the supplied periodic
    job logs alone do not establish a root cause.

## Evidence log

- Initial checkout: clean `main`, commit `d8fa40e`, tracking `origin/main`.
- Artifact discovery so far found only `worker/binaries/BYOG Worker.exe` and
  `worker/binaries/BYOG Worker Kurulumu.exe`; these appear to be required worker
  binaries and are not candidates for deletion. No `.db` or `.log` files found
  in the initial tracked-file glob.
- Ticket-rate-limit work: `controller`, `middleware`, `model`, and `router`
  targeted test runs reported `ok`; controller/settings UI regressions cover
  guest daily limit, per-account daily limit, shared guest/auth cooldown, and
  the ticket-create exception from generic API limiting. Frontend focused test,
  typecheck, and scoped lint passed (one pre-existing `no-explicit-any` warning
  remains in `section-registry.tsx`).
