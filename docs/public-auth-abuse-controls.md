# Public signup and email budgets

`/api/verification`, `/api/reset_password` and `/api/user/register` always run
the public-auth guards, even if the general API or critical limiter is disabled.
These are abuse controls, not a promise to identify every bot or absorb a DDoS.

## Admission limits

| Scope | Default | Configuration |
| --- | --- | --- |
| Verification + reset attempts, global | 300 / hour | `PUBLIC_MAIL_GLOBAL_HOURLY_LIMIT` |
| Verification + reset attempts, client | 20 / 24 hours | fixed |
| Password registration attempts, global | 100 / hour | `PUBLIC_REGISTER_GLOBAL_HOURLY_LIMIT` |
| Password registration attempts, client | 8 / 24 hours | `REGISTER_IP_DAILY_LIMIT` |
| Verification + reset, recipient | 1 / minute and 5 / 24 hours | fixed |

Environment overrides accept positive integers up to 1,000,000. Missing, invalid,
zero and negative values use the default; they do not disable the guard. Admission
attempts count even when later validation/CAPTCHA fails. Recipient budgets count
only after CAPTCHA succeeds (or is explicitly disabled). The recipient guard does
not refund an SMTP error, avoiding retry floods. Gmail dots, plus tags and
`googlemail.com` are collapsed **for this budget only**, not for account identity.
This does not prove that a mailbox exists.

Windows start at the first admitted attempt and are not extended by denials.
They are not sliding windows; the boundary can allow two allowances close together.
429 responses include remaining `Retry-After` seconds. Global/IP admission and
recipient admission are separate checks; a recipient denial still counts against
the earlier attempt budget.

IPv4-mapped addresses use the same IPv4 bucket. IPv6 uses a /64 client bucket.
Configure `TRUSTED_PROXIES` for the actual reverse-proxy peers, and block direct
access around that proxy. Do not trust client-supplied forwarding headers.
Do not use these controls to rotate IPs or bypass another provider's quota.

## Storage and concurrency

When Redis is configured, Lua performs each group of checks/increments atomically.
A missing/failing Redis client returns 503; there is no process-local outage
fallback. All instances must share Redis. Redis eviction, flushes or data loss can
reset counters; use a suitably provisioned, protected store and monitor failures.

Without Redis, the atomic bounded map (20,000 entries) and eight inflight slots are
per process and reset on restart. This is not a distributed quota. Configuring
multiple instances without a shared store multiplies the effective limit.

Eight local slots bound concurrent CAPTCHA/SMTP/registration handlers without a
waiting queue. Redis also provides eight cluster-wide admission leases with a
120-second expiry and normal-return release. A stalled database handler can outlive
that lease; this is not an indefinite distributed mutex or proof of a production
hang repair. SMTP dial, TLS/greeting/auth and each message have 30-second deadlines;
QUIT has a two-second deadline. CAPTCHA HTTP requests have a ten-second timeout and
a 16 KiB JSON-read limit. There are no automatic mail retries.

## Verification codes

Codes are stored as SHA-256 digests, expire after ten minutes, permit at most five
incorrect guesses, and are consumed atomically on success. When Redis is enabled,
they are shared across instances and store failures fail closed. Without Redis,
the bounded 20,000-entry store is per process. A database failure after consuming
a code requires a new code; consumption is not rolled back or made reusable.
Upgrading invalidates the old process-local in-flight codes.

Local tests use SQLite, miniredis and synthetic loopback SMTP; no real user mail
is sent. Cloudflare credentials/hostname policy, reverse-proxy deployment, live
Redis behavior under failover/eviction and production abuse load require separate
deployment verification.
