# Video and Studio reference storage diagnostics

Generated videos and Studio reference files are written under `uploads/videos`
inside the process working directory. The container image sets `WORKDIR /data`
and runs as UID/GID `10001:10001`; the Compose bind mount is `./data:/data` and
the CasaOS bind mount is `/DATA/AppData/pixrouter:/data`.

If Studio shows "The upstream link may have expired, or the file could not be
stored on the server", first check whether the generated video was actually
persisted. Do not publish upstream provider URLs as a workaround - they are
short-lived and may require provider credentials.

## 1. Confirm the runtime mapping and rights

Run these read-only checks inside the running container. They do not change
files or permissions:

```sh
docker exec better-new-api id
docker exec better-new-api sh -c 'stat -c "%u:%g %a %F %n" /data /data/uploads /data/uploads/videos'
docker exec better-new-api sh -c 'df -h /data; df -i /data'
```

The gateway account (`uid=10001 gid=10001`) must own, or have write access to,
`/data/uploads` and `/data/uploads/videos`. The application also probes this
tree at startup and logs:

- `uploads storage preflight failed; video results and Studio references cannot be saved.`
- `video storage task_row=<row> attempt=<n> stage=<stage> ... cause_class=<class>`

`cause_class` classifies the failure without logging signed URLs or proxy
credentials: `permission_denied`, `no_space`, `read_only`, `not_a_directory`,
`cancelled`, `timeout`, `truncated`, `disk_other` or `database_other`.

## 2. Fix only the affected directory (host-side, targeted)

Stop the container, repair ownership of the shared video directory, then start
it again. Keep the regular host user as owner of unrelated files; do not run
the container as root, use `chmod 777`, enable `privileged`, or change the
Compose file.

Standard Compose mount (`./data` next to the Compose file):

```sh
docker compose stop new-api
sudo install -d -o 10001 -g 10001 -m 0755 ./data/uploads/videos
sudo chown 10001:10001 ./data/uploads/videos
docker compose up -d new-api
```

CasaOS mount (`/DATA/AppData/pixrouter:/data`):

```sh
sudo install -d -o 10001 -g 10001 -m 0755 /DATA/AppData/pixrouter/uploads/videos
sudo chown 10001:10001 /DATA/AppData/pixrouter/uploads/videos
```

Then regenerate once and confirm a new file appears in
`uploads/videos/<user-id>/` and the Studio item plays from
`/uploads/videos/<user-id>/<file>`.

## 3. Stage meanings for `video storage task_row=...`

| Stage | Meaning | First check |
| --- | --- | --- |
| `quota` | User video storage quota is full | User storage usage or retention settings |
| `size` | Downloaded file exceeds the configured asset size limit | Video storage max bytes setting |
| `disk` | Write, watermark or rename below `uploads/videos` failed | `cause_class`, section 1 permissions and free space |
| `database` | `video_assets` or the task row could not be committed | Database connectivity; task remains retryable |
| `proxy` | Channel proxy or embedded tunnel was unavailable | Channel proxy setting and tunnel status |
| `url` | Provider result URL failed validation (scheme/SSRF) | Provider output URL host; never bypass SSRF protection |
| `download` | Provider download failed, timed out or returned non-200 | `upstream_status`, `cause_class`, Retry-After cooldown |

Aepi Media uses the same pipeline. Its result URLs are resolved against the
channel base URL, downloaded through the channel proxy when one is configured,
and only published after the local file and `video_assets` row are committed.
An Aepi output URL that is unreachable from the gateway appears as `download`
or `proxy`; a failed final file write appears as `disk`.
