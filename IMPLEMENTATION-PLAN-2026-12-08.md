# Implementation tracker — 2026-12-08

> HISTORICAL / SUPERSEDED for the renewed December 13 request. See
> `IMPLEMENTATION-AUDIT-2026-12-13.md`. These older DONE labels do not establish
> acceptance of the user's complete or revised requirements.
> [Corrections and mapping of all 30 items](IMPLEMENTATION-AUDIT-2026-12-13.md#eski-raporla-karşılaştırma):
> the CAPTCHA panel and outlined stage button were removed. Video previews,
> online blog examples and confirmed Studio generation required further work.
> The production video failure remains unresolved (R43, formerly item 26).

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
3. DONE — Streaming generations now send bytes while prompt moderation runs and
    cancel upstream/suppress later bytes if flagged. Non-streaming output remains
    gated until verdict. Exposure tradeoff: bytes delivered before a flagged
    verdict cannot be recalled; the stream is cut off and no replacement HTTP
    error envelope is appended after response headers/body have started. Gate
    regression tests cover streaming, flagged stop, safe completion, and
    non-stream gating; focused controller tests pass.
4. DONE — Consecutive reasoning/tool events share one expandable block, with
    tool cards retained inline in timeline order. Visible text remains a boundary.
    Render-item and persistence/replay timeline tests plus frontend typecheck,
    lint, and formatting checks pass.
5. DONE — Saving watermark settings through either settings endpoint removes
   replaced uploaded logos and obsolete rendered stamps. Asset paths are scoped
   to generated watermark files; traversal and unrelated assets are preserved.
   Service regression tests report `ok`; the Windows runner still returns
   nonzero when it cannot unlink the completed test executable.
6. DONE — Studio's shared Video.js player now derives its frame aspect ratio
   from the current video's metadata, resets stale dimensions when sources change,
   and preserves a landscape fallback before metadata loads. All generated-video
   player contexts use this shared sizing. Studio tests (28), typecheck, lint,
   formatting, and diff checks pass; lint reports two pre-existing `prefer-const`
   warnings in the player.
7. DONE — Added configurable per-model prompt limits and conditional overrides;
    the Studio UI counts/truncates using UTF-16 units and the backend validates
    generation requests and caps optimizer output. Added shared image/audio/video
    reference quotas alongside independent modality caps, enforced in the UI,
    backend validation, and optimizer reference selection. Service/controller
    regressions pass; Studio and header tests pass (33); typecheck, scoped lint,
    formatting, and diff checks pass. Lint reports existing warnings in
    `studio/index.tsx`; Windows Go test runner reports `ok` but may exit nonzero
    when it cannot unlink the finished test executable.
8. DONE — Public/home header now uses the console's app-header height on mobile
    while retaining its larger desktop height. Added a responsive header layout
    regression test; header tests, typecheck, scoped lint, formatting, and diff
    checks pass.
9. DONE — Searched the working tree for `.exe`, `.log`, and `.db` files. The only
    executables are the two required BYOG worker binaries; no log or database
    files or disposable test executables were found, so nothing was deleted.
10. DONE — Studio requests now return a durable HTTP 202 acknowledgement before
    optimization/provider work, with bounded detached workers and per-item atomic
    deduplication. Multipart references replace base64 request payloads; base64-only
    image results are stored as files. Image/video history polling survives
    navigation, stale browser sync cannot overwrite server results, and interrupted
    submissions expire without blindly replaying billable work. Controller and model
    tests pass via compiled test binaries; Studio tests (39), typecheck, scoped lint
    (existing Studio warnings only), formatting and diff checks pass. Reference
    bytes must finish uploading before their URLs can be submitted. This does not
    claim process-restart replay or production provider/network verification.
11. DONE — Added opt-in `interactive-html` blog fences and Blog API popup guidance.
    Credentialless, opaque-origin script-only frames fail closed on unsupported
    browsers; CSP blocks fetches/external resources/forms/nested frames. Explicit
    run/stop consent resets when content changes; size is limited to 256 KiB of
    UTF-8. Seven blog component tests, typecheck, scoped lint (warnings only), and
    formatting pass. Browser integration remains unavailable; no CORS bypass or
    CPU/memory sandbox is claimed.
12. BLOCKED — Implemented an opt-in isolated Playwright worker and bounded HTTP
    resource broker, enabled via server-owned image/seccomp configuration. Default
    unconfigured behavior remains text-only; explicitly requested rendering fails
    closed without isolation. Broker/controller regressions pass, but Linux Docker
    daemon is unavailable here. Actual JS hydration, Chromium sandbox/seccomp,
    cgroup OOM/timeouts, egress isolation and daemon container cleanup must be
    verified before this item can be marked DONE. Deployment instructions and
    limitations are in `tools/webpage-renderer/README.md`.
13. DONE — Shared StudioDownloadAction uses compact ghost styling in history and
    the standard outlined treatment on stage. Missing local URLs are disabled and
    removed from the tab order. Three component regressions pass; Studio typecheck,
    scoped lint (existing warnings only), formatting and diff checks pass.
14. DONE — Persisted original Studio inputs separately from optimized details;
    recreate/edit actions require confirmation and an eligible model, preserve
    references/frames/audio, and upload local media durably before reuse. Deletion
    removes unshared assets while preserving shared references. Studio tests (58)
    and focused controller tests pass; frontend typecheck and scoped lint pass.
15. DONE — Moderation selectors request the installation catalogue via
    `/api/channel/models?scope=site`, resolving display names with ID fallback.
    Backend regression covers configured/disabled models and metadata name rules;
    frontend regressions cover labels, ID persistence, priority and offline state.
16. DONE — Selectors use compact wrapping chips, accessible names/descriptions
    and loading/error states. Guidance explains streaming exposure accurately.
    Moderation strings are translated across all eight shipped frontend locales.
    Eighteen component/i18n tests, frontend typecheck and scoped lint pass.
17. DONE — Added the Discord video model toggle, separate chat/image/video
    channels, `video`/`video-start`/`video-start-frame`/`video-baslat` prefix
    commands, `/video` with an optional image start frame, relay submission and
    polling/content proxying, a 24 MiB Discord upload cap, and idempotent pinned
    instructional embeds. Discord bot tests pass (8); frontend Discord/i18n
    regressions pass (9) and moderation i18n regressions pass (9). Typecheck,
    scoped lint, formatting, JSON validation, and diff checks pass. The scoped
    lint reports one pre-existing `no-explicit-any` warning in
    `section-registry.tsx`; no live Discord/provider calls were exercised.
18. DONE — Evaluated Tor, Cloudflare WARP, WireGuard, and public ProxyLists;
    retained only the existing authorized VPNGate and Psiphon modes. The
    official Tor Browser guidance does not support treating Tor as protection
    for all application traffic; Cloudflare One client modes require the
    applicable Zero Trust/MASQUE configuration for local proxy use; WireGuard
    is a peer-to-peer VPN, not a hosted proxy pool; reviewed public proxy lists
    were not sufficiently verified or reliable for automatic ingestion. No
    additional mode or mass source scraping was added. VPNGate reports only
    probed, non-cooled active slots, orders measured latency ahead of unknown
    values, and enforces bounded per-slot leases.
19. DONE — Assigned proxy checks and anonymous-channel 429 handling honor
    bounded `Retry-After` cooldowns, preserve the first upstream 429 response,
    and block later requests during channel cooldown. 429s do not rotate
    proxies, identities, channels, keys, or models; non-429 transport failover
    remains separate. Service, generic relay, controller guard, and OpenCode
    regression suites pass.
20. DONE — Psiphon status exposes observed tunnel counts only; configured
    `TargetTunnels` is not reported as active. VPNGate readiness, latency
    ordering, capacity leases, and slot replacement respect probe/health,
    cooldown, and inflight constraints. Service tests pass; frontend count
    regressions cover populated and unobserved counts.
21. DONE — Replaced the five per-modality fallback model text fields with
    searchable multi-selectors populated from site models. Selectors display
    model names, persist IDs in priority order, preserve unavailable configured
    IDs, and allow custom model IDs. Focused tests cover selection/save,
    unavailable/custom IDs, and catalogue failure.
22. DONE — Custom navigation icons show a link fallback immediately while the
    requested icon pack loads. The fallback/loading regression passes.
23. DONE — Support/admin and ad selectors expose translated field/option labels
    before opening; mobile Select menus portal outside clipping containers and
    restore trigger focus on Escape. The support panel fits the dynamic viewport,
    keeps its close header visible, and stacks above page banners. Related suites
    pass (23 tests); typecheck and scoped lint pass (existing warnings only).
24. DONE — Right-positioned user bubbles retain their placement but use left
    text alignment, matching assistant/left-layout content. The new regression
    reproduced the old behavior; all Playground tests pass (97), as do typecheck
    and scoped lint.
25. DONE — Separate upload/download values and KiB/s/MiB/s selectors persist
    independently. Backend validation rejects zero, invalid units and overflow;
    invalid stored values retain a bounded 1 MiB/s default. Per-execution token
    buckets are shared by HTTP/HTTPS/CONNECT/tunnel connections (32 KiB maximum
    burst). UI save/invalid and eight-locale tests pass; compiled Go settings,
    service and controller regressions pass. Linux runtime verification remains
    subject to item 12, not implied by these unit tests.
26. DONE — Regressions reproduced a redundant direct HEAD before proxied GET,
    direct fallback after proxy 429, and ignored GET Content-Length. Storage now
    makes one bounded GET on the configured path, retains the streaming cap and
    reports safe, actionable failures by URL/proxy/download/size/disk/database
    boundary. Logs include task ID, stage, HTTP status and elapsed time without
    signed URLs; failed jobs retain identity and reason in history, never publish
    an expiring result or settle as successful. Eight-locale error rendering and
    compiled service/controller regressions pass. This is not proof of the
    production incident's specific cause; live-provider evidence was unavailable.
27. BLOCKED — Current handler already maps missing isolation to 503 (not 400),
    while malformed code requests remain 400. Both existing controller regressions
    pass. The reported production 400 cannot be reproduced without its sanitized
    request/error and Linux runtime; Docker's Linux daemon pipe is still absent.
    No isolation bypass or unsafe fallback was introduced.
28. DONE — Localized suffix text now falls back to a stable nonempty available
    locale after current-language, English and legacy text. Regional Chinese
    matching is retained; localized feature lines skip blank entries too. The
    missing-locale regression failed first; helper and live language-switching
    component tests pass (four), along with typecheck and scoped lint/format.
29. DONE — FAQ, API descriptions, announcement previews/details and notification
    timelines use per-locale display fields with current/English/original/available
    fallback. Admin editors support all eight shipped locales; the API keeps
    legacy fields and validates translated fields, bounds and locale maps on both
    settings write paths. Notices save original and translations together and
    refresh cached notifications; changing language does not reset read status.
    Related web suites pass (126), compiled Go controller/model/settings regressions
    pass, and frontend typecheck and scoped lint/format pass.
30. BLOCKED — Reproduced and repaired a global-lock defect in `/api/status`:
    it retained the option read lock across exchange-rate HTTP, database queries
    and client writes, and recursively reacquired it in locale helpers (deadlock
    if a writer queued between reads). Local dependency-boundary regressions fail
    before and pass after narrowing the lock. Production attribution still needs
    incident-time stacks and dependency/resource evidence; periodic job logs are
    insufficient. `docs/hang-investigation.md` records findings and safe capture
    steps. No timeout inflation, blind job disabling or public diagnostics added.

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
- Moderation gate: focused controller tests pass for buffered non-streaming
  output, immediate streaming output, suppression after a flagged verdict, and
  continued output after a safe verdict. Playground render-item and persisted
  timeline tests pass (13 total); changed frontend files pass typecheck, scoped
  lint, and formatting checks.
- Watermark cleanup: service tests cover removal of replaced uploaded/rendered
  assets and reject traversal paths. The controller test package compiles; direct
  service test output reports `ok`, with only the Windows test-executable unlink
  failure after assertions complete.
- Studio player sizing: feature tests (28) pass; typecheck, scoped lint and
  formatting pass. The player lint output contains two existing `prefer-const`
  warnings unrelated to the sizing change.
- Studio quotas: controller regressions exercise Unicode prompt boundaries,
  conditional prompt limits, independent modality caps, shared combined limits,
  and metadata/media count consistency; service regressions cover effective
  model rule resolution. Web Studio and header tests pass (33 total), typecheck,
  scoped lint (no errors; existing Studio warnings), formatting, and diff checks
  pass. Go package test output reports `ok`; the Windows test runner may return
  nonzero only when unlinking its completed test executable.
- Mobile header consistency: public/home navigation uses the same
  `--app-header-height` as the console on mobile, with the desktop height
  preserved; public-header layout regression and shared-header action tests pass.
- Artifact review: no `.log` or `.db` files and no disposable test `.exe` files
   were present. Preserved both required worker executables.
- Studio acknowledgement: reproduced the unfinished controller test compile error,
  implemented the worker/claim lifecycle, and verified disconnect survival, retry
  deduplication, optimizer failure, video public IDs, base64 image file storage,
  stale sync protection, scoped ownership, and interrupted/deleted item handling.
  Both actual image/video handlers acknowledge before optimizer errors. Upload
  tests cover content/extension mismatch, unknown binary rejection, audio container
  signatures, and last-reference cleanup. Frontend tests reproduce and fix the
  delayed initial-history race and cover image remount recovery, transient poll
  failure, abort cleanup, multipart uploads, and durable result/error polling.
  Windows test binaries in the approved temp directory return PASS (avoiding the
  Go runner's finished-executable unlink failure). Database tests use isolated SQLite;
  MySQL/PostgreSQL deployment behavior was not exercised here.
- Interactive blogs: seven component regressions cover consent/stop, isolation
  attributes and CSP, inert ordinary/unclosed/oversized fences, unsupported-browser
  rejection, changing content (including changing back), and UTF-8 byte limits.
  All eight shipped locales contain the new UI/help strings. Typecheck, scoped
  lint and formatting pass. The desktop browser is disconnected; DOM tests do not
  demonstrate runtime browser isolation.
- Webpage renderer: service tests exercise strict public URL rules despite disabled
  or permissive general fetch protection, admin filters, pinned/mixed DNS answers,
  credential-header stripping, private redirect rejection, request/decoded-byte
  budgets, bounded protocol responses and missing-isolation failure. Controller
  tests verify explicit rendering never silently falls back and reject oversized
  request bodies. Compiled service/controller test binaries return PASS; worker
  syntax check passes. `docker info` fails because the Linux daemon pipe is absent;
  no image build or actual renderer/cgroup/seccomp execution was possible.
- Studio reuse and moderation: Studio suite passes (58 tests, two workers).
   Compiled controller binary passes Studio deletion/acknowledgement/generation/
   reference and site-model regressions. Moderation component/i18n suites pass
   (18 tests); all eight locale resources include the new guidance without an
   English fallback. Frontend typecheck and changed-file lint pass. No live
   Discord/provider calls or MySQL/PostgreSQL deployments were exercised.
- Discord video: settings synchronization covers the independent channels,
  model, toggle, and legacy chat-channel fallback. Prefix and slash command
  regressions cover image-only start frames and reference filtering. The bot
  test package passes (8), frontend Discord/i18n and moderation i18n tests pass
  (18), typecheck passes, scoped lint has only the existing warning, scoped
  formatting and `git diff --check` pass. Relay requests use the task video
  path and bounded local media reads; live Discord/provider calls were not
  exercised.
- Proxy modes and safety: authoritative references reviewed include [Tor
  Browser best practices](https://support.torproject.org/faq/staying-anonymous/),
  [Cloudflare One client modes](https://developers.cloudflare.com/cloudflare-one/team-and-resources/devices/warp/configure-warp/warp-modes/),
  and the [WireGuard Quick Start](https://www.wireguard.com/quickstart/).
  VPNGate readiness/capacity/order and anonymous 429 cooldown regressions pass;
  full service, channel, and OpenCode compiled test binaries pass. The full
  controller binary passes with the two long BYOG stress scenarios skipped; the
  unfiltered controller run exceeded the four-minute limit and is inconclusive.
  Linux Docker evidence for item 12 remains unavailable.
- Fallback model selectors: five focused Vitest cases across the proxy count
  and fallback selector files pass; frontend typecheck, scoped lint, formatting,
  and `git diff --check` pass. The selector uses the site-model endpoint, shows
   display names, retains saved IDs, accepts custom IDs, and saves ordered IDs.
- Navigation/support/ad verification: 23 tests pass across nine files, including
  selector saves, translated initial labels, mobile portal/Escape focus, immediate
  icon fallback, support-panel viewport/header stacking, and labeled close action.
  Typecheck and changed-file lint pass. Whole-web lint and format checks were
  attempted but fail on existing out-of-scope files; no global cleanup was made.
- Playground alignment: the right-bubble regression failed on `text-right` before
  the shared layout helper was corrected to `text-left`. Playground's 16 test
  files pass (97 cases), including multiline alignment and left-layout placement.
- Sandbox bandwidth: related web suites pass (32 cases across ten files), as do
  typecheck, scoped formatting and lint (one existing warning) and diff checks.
  Compiled Go settings/controller/service binaries return PASS for unit/boundary,
  invalid update, shared upload, chunked partial-write and download cancellation
  regressions. No Linux sandbox execution was available.
- Video storage: new deterministic service tests failed before the fix on the
  extra HEAD, direct retry after 429 and oversized GET acceptance, then passed.
  Storage/quota/task-failure service tests and durable-history/controller sandbox
  status tests return PASS. UI storage-error rendering passes in all eight locales
  (ten tests with existing error switching); typecheck and scoped lint/format pass.
  The existing three-minute storage deadline remains bounded; no blind retries,
   proxy rotation or timeout inflation were added.
- Console content: admin editors preserve original content and other locales;
  translated FAQ/API/announcement/notice fields are validated on single and bulk
  settings paths. Notification language switching uses cached translations and
  preserves read identity. Related web suites pass (126 cases across 26 files),
  including all eight locales' notification content/relative time. Compiled Go
  controller/model/settings regressions, frontend typecheck, scoped lint/format and
  diff checks pass. Content is authored per locale; missing translations fall
  back safely rather than being machine-translated at runtime.
- Hang investigation: deterministic probes reproduced a blocked configuration
  writer at status HTTP, DB and response-write boundaries. All three now pass;
  locale helpers no longer run under an enclosing read lock. No production dump
  was available, so this repair does not establish the reported incident's cause.
- Verification resource limits: a parallel two-worker web run hit Vitest's existing
   five-second per-test limit in FAQ editing and Studio reuse (no assertion failure).
   An earlier focused run passed 126 cases; a later eight-file single-worker run
   timed out in Studio reuse and was stopped after its worker stalled. The FAQ
   case passes in isolation. The broad single-worker rerun now passes all 243
   cases across 54 files, including Studio reuse and all three content editors;
   test deadlines have not been increased.
   Announcement-only unread-state regression also failed first, then passed after
   tracking the stored read keys explicitly in the notification memo dependencies.

## Final verification gate — 2026-12-10

- Latest frontend typecheck passes. Changed-file oxlint reports no errors, and
  oxfmt passes on all 103 changed/new TypeScript, TSX and JSON files. Added braces
  in the Studio reuse/sync/generation paths satisfy the configured curly rule.
- Changed Go files pass gofmt; `git diff --check` passes.
- Compiled service tests pass without filtering. Controller tests pass with
  `TestRealClients150ScenariosStress` and `TestManual300DetailedScenarios` skipped;
  the unfiltered controller run remains inconclusive, not a full-suite pass.
- Compiled model, console settings, operation settings, Discord bot, generic relay
  channel and OpenCode channel suites pass. Test binaries are outside the checkout
  in the approved temporary directory.
- Root `go build ./...` passes. The broad single-worker web regression run passes
  all 243 cases across 54 files. Frontend production build also passed.
- Items 12, 27 and 30 retain their documented environment/incident-evidence
  blockers. The outstanding working-tree changes have not been committed or
  pushed; verification is not fully green. This does not include the earlier
  ticket/CAPTCHA commits recorded below.

## Reporting and remote audit — 2026-12-11

- Re-read the committed original 30-item checklist as well as this current
  tracker to compare requested scope against implementation and limitations.
  The original conversational request's full verbatim text is not present in
  the currently available conversation context; do not claim it was re-read.
- `git ls-remote origin refs/heads/main` returns
  `2a54cf2183af294b4a2a638d276036bfe82476e0`, matching local HEAD. The earlier
  `398361b` (ticket creation limits) and `2a54cf2` (support CAPTCHA layout)
  commits are therefore already in remote main. The blanket earlier statement
  that nothing had ever been committed/pushed was inaccurate.
- All remaining modified/untracked implementation files are still local. No new
  commit or push was performed in this audit: the user's instruction conditions
  pushing on completion, and items 12, 27 and 30 remain BLOCKED. A plain push
  would not include uncommitted files.
- Latest completed verification remains 243 web tests across 54 files, scoped
  lint/format, frontend typecheck/build, root Go build and the documented Go
  suites. These checks were not all rerun during the report-only audit; the two
  unverified controller stress tests and environment limitations remain explicit.

## Explicit commit/push authorization — 2026-12-11

- Following the report, the user explicitly requested "Push et." This authorizes
  committing and pushing the outstanding implementation, tests and documentation
  despite the previously reported blockers; it supersedes the earlier condition
  that pushing should wait for every item to be complete.
- This snapshot retains 27 DONE items and BLOCKED items 12, 27 and 30. Publishing
  it does not establish Linux sandbox/renderer safety or resolve the unconfirmed
  production incidents. The two controller stress tests remain unverified.
- Pre-commit remote verification still identifies `origin/main` as
  `2a54cf2183af294b4a2a638d276036bfe82476e0`; `git diff --check` passes. The
  broader verification results above remain the latest completed suite results.
