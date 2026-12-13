# Investigating whole-system stalls

## Verified defect and remaining uncertainty

`controller.GetStatus` previously held `common.OptionMapRWMutex.RLock` for
the entire response, including exchange-rate HTTP requests, subscription/BYOG
database queries, and writing to the client. It also called
`getLocalizedMiscOption`, which acquired the same read lock again.

Two distinct failure mechanisms follow from that scope:

1. A slow dependency/client retains the read lock. A pending configuration writer
   (`model.SyncOptions` or a settings save) then prevents later readers from
   entering, spreading the stall to otherwise unrelated option consumers.
2. If a writer queues between the outer and nested read locks, the nested reader
   waits for that writer while still retaining the outer read lock. The writer
   cannot proceed until that same reader unlocks: a permanent deadlock.

The endpoint now resolves localized values without an enclosing read lock,
snapshots local configuration under a short lock, and releases it before external
I/O, database calls, content processing and response writing. Deterministic
controller regressions failed on all three dependency boundaries before this
change and pass afterward. They also protect localized status fields and legal
flags. No sleeps, load generation, live exchange-rate calls or timeout increases
are needed for these regressions.

This proves a reachable application defect, **not** that it caused the reported
production incident. Periodic “syncing options/channels” logs do not identify a
blocked goroutine, database wait, proxy failure, resource exhaustion or frontend
failure. A request's starting log is not proof that its job completed.

## Status dependencies and limits

Two other waits were reproduced locally. With the only connection in a SQLite
pool checked out, disconnecting a client left both status handlers queued until
the connection was returned. With a slow exchange-rate transport, simultaneous
status reads started independent refreshes. A failed primary could start a second
full timeout, including after client cancellation or an upstream 429.

- `/api/status` snapshots currency configuration with the other options. The
  optional rate lookup has a two-second budget, followed by a separate two seconds
  shared by subscription and BYOG queries. All derive from the request context.
  A rate failure uses previous or configured values. An unavailable database can
  leave both flags false in a **200** response. This route is not a DB health check.
- The admin-only `/api/status/test` handler uses a two-second `PingContext`.
  One caller probes the pool; other callers can leave independently. Only a
  success on the same pool is cached, for ten seconds. Failure returns 503.
- `/api/currency/rates` shares one eight-second budget across both providers.
  A concurrent status read can reuse the last good rates without queueing. A
  provider 429 stops fallback and sets a process-local cooldown even for forced
  refreshes. The dedicated rates route returns 429 with `Retry-After` or 503
  for capacity. Responses above 256 KiB are discarded.

These are handler dependency budgets. They do not cover middleware, response
delivery, every driver operation, or unrelated routes. They cannot establish
which dependency stalled a production process.

## Evidence to collect during the next incident

Collect before restarting when operationally safe. Record UTC time, exact deployed
revision, instance/container identity, database type, affected routes, response
status/elapsed time, and whether the proxy or application returned the error.
Exclude credentials, request bodies, signed media URLs and full DSNs. Store raw
profiles/logs privately; inspect and redact them before sharing.

### Separate browser, reverse proxy and application

From an authorized shell in the application's network namespace, compare a
bounded local status request with the public URL and one failing route:

```sh
curl --max-time 10 --silent --show-error --output /dev/null \
  --write-out 'status=%{http_code} connect=%{time_connect} first_byte=%{time_starttransfer} total=%{time_total}\n' \
  'http://127.0.0.1:3000/api/status'
```

Use the actual configured application port (3000 is only an example). Do not put
tokens in commands or diagnostic bundles. If only the browser fails, capture the
failing URL path/status and sanitized console/network error instead of assuming a
backend deadlock. If local requests work but public ones fail, preserve reverse
proxy upstream/connect/read timeout evidence and request IDs.

### Linux: capture a private snapshot without an HTTP request

Before an incident, provision a **dedicated**, writable directory owned by the
service account with mode `0700` outside uploads, served paths and user workspaces.
Use a trusted parent directory and a small private volume. Set `STALL_CAPTURE_DIR`
to its absolute path on the application, for example `/run/new-api-stalls`, and
verify `stall capture ready on SIGUSR1` in that instance's startup log. The feature
is off by default. A missing or shared directory disables it. Test delivery and
writability during rollout; the startup check only validates access and ownership.

From an authorized operator shell, verify the positive numeric PID of **that Go
process** in the same PID namespace before signaling. Do not signal a supervisor,
sidecar, sandbox worker or a process that has not registered the handler.

```sh
kill -USR1 "$app_pid"
```

Check for `stall-<run-id>-<slot>.json` in the private directory. Repeat once
after 10–15 seconds if the same instance is still stalled. The handler accepts at
most one capture every five seconds and rotates four slots **per process run**.
Copy the files privately before restarting, especially on tmpfs. Old runs are
not automatically deleted. Apply the deployment's incident retention policy.
Only completed files are renamed into place; ignore any `.part` files.

Compare by `utc` within a single run. `pools.main` and, for a separate log pool,
`pools.log` contain connection counts and cumulative `wait_count` and `wait_ms`.
An outstanding wait can increase the count before its duration is recorded.
Compare deltas with database-side waits and the sampled call paths below.
`heap_bytes` measures Go heap objects, not RSS; `gc_cycles` is cumulative.

Stacks are grouped by call site and show only counts and function names (up to
64 groups, 32 frames each). `stack_groups_omitted` indicates dropped groups or
an unavailable sample, including when there are more than 4096 goroutines.
There are no arguments, request data, environment dumps, SQL strings or profile
labels. Treat the results as private. A blocked runtime, pool statistics lock or
filesystem can still prevent capture. Missing evidence does not rule out a stall.

### Capture full Go stacks if private diagnostics are already available

The existing `ENABLE_PPROF=true` mode listens on **all interfaces, port 8005**, with
no authentication. Do not expose/publish that port or enable it on an unprotected
deployment. Use only an already authorized, network-isolated diagnostic listener;
enabling it requires a controlled rollout and also starts the existing automatic
CPU-profile monitor. No new public diagnostic endpoint was added by this fix.

```sh
umask 077
curl --max-time 10 --fail --silent --show-error \
  'http://127.0.0.1:8005/debug/pprof/goroutine?debug=2' \
  --output goroutines-1.txt
```

Repeat into a second file while the stall persists. Do not send SIGQUIT merely to
collect stacks: Go normally exits afterward. Do not restart/kill a live process
without operational authorization.

Compare stacks for:

- Option readers blocked in `GetStatus` / `getLocalizedMiscOption` plus a writer
  in `model.updateOptionMap`: evidence consistent with the former recursive-lock
  cycle. After deploying this fix, that outer/nested pair should be absent.
- A status request in an exchange-rate HTTP call or DB query: it can still wait
  on that dependency, but must no longer retain the option read lock.
- `database/sql.(*DB).conn` queues, database lock waits or long transactions:
  compare pool settings (`SQL_MAX_OPEN_CONNS`, `SQL_MAX_IDLE_CONNS`) and database
  connection/lock/slow-query summaries. Do not “fix” this by blindly increasing
  pool size or deadlines.
- Pricing/channel-cache locks: inspect the actual waiting stacks. Current channel
  cache code releases `channelSyncLock` before invalidating pricing; the periodic
  channel log alone does not prove that older lock inversion is present.
- Many runnable goroutines, GC pressure or stuck disk/network operations: correlate
  with CPU, RSS, container limits, free disk/inodes and OOM/restart events.

### Preserve resource and scheduled-job evidence

For container deployments, collect bounded `docker stats --no-stream`, container
restart/OOM state and recent application/proxy logs using existing operational
access. Collect database-side read-only wait/lock summaries for the actual engine
(SQLite, MySQL or PostgreSQL). Save scheduled-task run status/start/finish times;
do not disable jobs or change scheduling based only on nearby log timestamps.

The production diagnosis remains open until contemporaneous stacks and dependency
or resource evidence distinguish these cases. The local Windows environment has
no working Linux Docker daemon and cannot establish production cgroup/OOM or
container/network behavior.
