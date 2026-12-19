# Watermark storage and volume permissions

The container runs as **UID/GID 10001:10001**, with working directory `/data`.
Watermark uploads and immutable rendered PNG drafts are written beneath
`/data/uploads/videos/watermark`. Image-build ownership does not change the
ownership of an existing bind mount. Do not run the application as root or use
`chmod 777` to repair this.

## Diagnose before changing a deployment

Run read-only checks on the affected Linux host (replace the service/container
name if needed):

```sh
docker inspect new-api --format '{{.Config.User}} {{.Config.WorkingDir}} {{json .Mounts}}'
docker exec new-api id
docker exec new-api sh -c 'stat -c "%u:%g %a %F %n" /data /data/uploads /data/uploads/videos /data/uploads/videos/watermark'
docker exec new-api sh -c 'df -h /data; df -i /data'
```

Also inspect a read-only mount flag, host ACLs, SELinux labels and NFS root-squash
where applicable. Ownership alone does not resolve a read-only filesystem,
exhausted disk/inodes, or mandatory-access-control denial. Avoid sharing secrets
from a complete `docker inspect` dump.

## Targeted repair for the standard bind mount

After confirming `./data` is this service's data mount and backing it up, stop
the service. On the **host**, an administrator can create only the required
directory and repair only its owned watermark files:

```sh
docker compose stop new-api
sudo install -d -o 10001 -g 10001 -m 0755 ./data/uploads/videos/watermark
sudo find ./data/uploads/videos/watermark -maxdepth 1 -type f \
  \( -name 'logo_*' -o -name 'stamp_*.png' \) -exec chown 10001:10001 {} +
sudo find ./data/uploads/videos/watermark -maxdepth 1 -type f \
  \( -name 'logo_*' -o -name 'stamp_*.png' \) -exec chmod 0644 {} +
docker compose up -d new-api
```

The parent directories must allow UID 10001 to traverse them; inspect those
permissions rather than recursively changing the entire data mount. For custom
UID mappings, rootless Docker or shared storage, use the mapped UID/GID instead.
Do not delete uploads, databases, logs, worker distributions or volumes.

## CasaOS deployment from the supplied compose file

The supplied deployment maps `/DATA/AppData/pixrouter` to `/data` and runs the
service as UID/GID `10001:10001`. That mapping and non-root identity are
compatible with watermark uploads; the compose file does not need `privileged`,
root, or a different network mode. The reported error is specific to the
watermark subdirectory: sibling upload folders being writable does not prove
that `/DATA/AppData/pixrouter/uploads/videos/watermark` exists or is writable.
An old directory or its files can have different ownership/mode from the rest
of the volume. A read-only mount, ACL, full filesystem/inodes, or SELinux policy
can also produce the same symptom, so inspect before repair.

For the supplied container name, first run these read-only checks on the host:

```sh
docker exec better-new-api id
docker exec better-new-api sh -c 'stat -c "%u:%g %a %F %n" /data/uploads/videos/watermark'
docker exec better-new-api sh -c 'df -h /data; df -i /data'
```

If the directory is missing or owned by another UID, and the bind mount really
is `/DATA/AppData/pixrouter:/data`, repair only that target on the CasaOS host:

```sh
sudo install -d -o 10001 -g 10001 -m 0755 /DATA/AppData/pixrouter/uploads/videos/watermark
sudo chown 10001:10001 /DATA/AppData/pixrouter/uploads/videos/watermark
sudo chmod 0755 /DATA/AppData/pixrouter/uploads/videos/watermark
```

This targeted directory fix intentionally does not recursively change the
uploads tree or modify the compose file. If the diagnostic shows the correct
owner and writable mode, do not apply `chown` blindly; investigate mount flags,
ACL/SELinux, and disk/inode availability instead. Verify by retrying an upload
as the existing container user and confirm the saved logo appears under the
watermark directory.

At startup the application tests create/write/rename/remove using a uniquely
named disposable probe, logs a diagnostic on failure and continues serving
unrelated features. Upload/render repeats the probe and returns a path-free
`watermark_storage_unavailable` error on failure; there is no alternate storage
or privilege fallback.

## Save lifecycle

Rendering creates new immutable PNG filenames. It never overwrites the current
stamp. Settings commit the returned manifest; only a successful settings save
can clean files referenced by the old design and not the new one. Failed
render/DB saves retain the active logo/stamps. Legacy fixed stamp files remain
readable and are retired when a new manifest replaces them.

This change has local Windows filesystem/SQLite regression coverage. Actual
Linux bind-mount UID/ACL repair and the reported production incident still
require the checks above. Multi-instance simultaneous design saves and cleanup
of abandoned, never-committed drafts are not yet verified by this change.
