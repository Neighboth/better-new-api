# Playground worker boundary

`/api/playground/execute` and server-side Artifact rendering use the same
Linux worker. Run the service with a nonzero UID and GID, as in the Dockerfile.
The startup probe on first use requires bubblewrap with unprivileged user and
mount namespaces. It first tries the hardened argument set with
`--disable-userns` and `--assert-userns-disabled`; on hosts where that cannot
run (bubblewrap < 0.11 such as Debian bookworm's 0.8, or a container whose
read-only `/proc/sys` breaks the `user.max_user_namespaces` write performed by
newer bubblewrap), the probe retries the baseline namespace set
(`--unshare-all --unshare-user --uid 0 --gid 0 --new-session --die-with-parent
--cap-drop ALL`). The validated set is cached for the process lifetime and the
worker always launches with exactly the arguments the probe verified. If
neither set works, execution is unavailable. Keep execution disabled on
unsupported nodes. Never add a Docker socket, privileged mode, host network,
or a local interpreter fallback to make the probe pass.

The container seccomp profile must allow unprivileged `clone` with the seven
namespace flags and the new mount API (`mount_setattr`, `move_mount`,
`open_tree`, `fsopen`, `fsconfig`, `fsmount`, `fspick`) — the shipped
`sandbox-seccomp.json` does. The kernel's own capability checks remain the
security boundary for those syscalls.

## What guest root means

- UID/GID 0 is local to the worker's user namespace. The outer account is the
  non-root service user. A nested namespace prevents further user namespace
  creation. All capabilities are dropped; ordinary guest files are writable
  in a disposable copy of the selected chat. There is no package-manager
  access to a writable OS image. Only regular workspace files are exported.
- The worker does not bind the API host's live `/usr`, `/bin`, `/lib` or `/etc`.
  Its read-only root is the separately prepared `/opt/playground-runtime`
  image tree (or `PLAYGROUND_SANDBOX_RUNTIME_ROOT`), plus the API executable
  bind-mounted at `/sandbox-worker`, a private `/proc`, minimal `/dev`, a
  bounded tmpfs `/workspace`, read-only seed/broker mounts, and job-specific
  broker endpoints. A missing or group/world-writable runtime root fails closed.
  Treat runtime files as public package data. Never place site data there.
- The worker receives the supplied code and artifact variables, plus limits;
  keep private values out of artifact variables. The API starts the worker
  before database/cache/secrets initialization, so the worker process does not
  inherit application secrets.
- No external network interface is attached to the guest. Public HTTP(S) uses
  the host broker, which checks every resolved destination and connects to the
  validated public address. CONNECT carries opaque bytes; the broker cannot
  inspect HTTP status inside TLS. Do not retry rate-limited services through
  alternate identities or IPs. Site services with public addresses require
  additional `PLAYGROUND_SANDBOX_DENY_HOSTS` policy.
- A delegated cgroup-v2 subtree is mandatory. The worker is placed in the group
  before its first instruction with `CLONE_INTO_CGROUP`; `memory.max`,
  `memory.swap.max=0`, `memory.oom.group=1`, `pids.max=128` and `cpu.max` apply
  to the whole descendant group. Cancellation and timeout write
  `cgroup.kill=1`, then wait for `cgroup.events populated 0`; the in-namespace
  PID cleanup also waits for non-zombie descendants before snapshot export.
- `/workspace` is a size-bounded tmpfs. Persistent chat state is updated only
  from a validated snapshot. The host workspace is never the guest's writable
  mount. Package caches such as `.pylibs` and `node_modules` live inside that
  chat workspace and are included in the bounded snapshot.
- This remains a shared kernel. Namespaces, cgroups and directory handles do
  not provide microVM-equivalent host/sibling secrecy. A local namespace test
  cannot certify a production multi-tenant deployment; the delegated cgroup,
  runtime image, egress and cleanup must be verified on the target host.

## Stronger deployment design (not implemented)

Use a separate execution fleet with a trusted job dispatcher, one fresh
Firecracker microVM per invocation, and a fixed, signed guest kernel and root
image. The site passes a bounded job and receives bounded output only. It has
no access to KVM, the jailer, VM configuration sockets, or host mounts. The
dispatcher owns the job deadline, unique unprivileged VMM identity, jailer,
seccomp, cgroup v2 CPU/memory/PID limits, fixed-size scratch disk, and cleanup
after cancellation or transport loss. Never reuse guest state between jobs.

Provide guest root only within the VM. Use a job-scoped vsock service for
validated file exchange and policy-controlled HTTPS, with no default network
interface or metadata service. Keep the broker outside the site network.
Enforce destination and bandwidth limits there and deny site, host, tenant,
control-plane and metadata routes at the network boundary as well. Never trust
the guest to enforce its own quotas. Fail the job if any required boundary is
unavailable. Before rollout, verify concurrent tenant separation, resource
accounting, permitted HTTPS, cancellation, cleanup and loss of the dispatcher
on an authorized Linux staging host. No automatic downgrade to a shared kernel.

References: [bubblewrap security model](https://github.com/containers/bubblewrap#sandbox-security),
[Firecracker design and host responsibilities](https://github.com/firecracker-microvm/firecracker/blob/main/docs/design.md).

## Local verification

Run as a non-root Linux user with compatible bubblewrap, a prepared dedicated
runtime root, and a cgroup-v2 subtree delegated to that UID/GID with `cpu`,
`memory` and `pids` controllers:

```sh
export PLAYGROUND_SANDBOX_INTEGRATION=1
export PLAYGROUND_SANDBOX_CGROUP_ROOT=/sys/fs/cgroup/playground-10001
export PLAYGROUND_SANDBOX_RUNTIME_ROOT=/opt/playground-runtime

go test ./service -count=1 -v -timeout=300s \
  -run '^(TestIsolatedWorker|TestLinuxSandbox|TestSandboxExecutesBasicCodeInsideIsolation)$'

REQUIRE_SANDBOX_WORKER=1 go test ./router -run '^TestPlaygroundExecuteRoute$' -count=1 -v -timeout=40s
```

The package/persistence acceptance additionally needs approved outbound package
and DNS access:

```sh
export PLAYGROUND_SANDBOX_PACKAGE_INTEGRATION=1
go test ./service -count=1 -v -timeout=300s \
  -run '^TestLinuxSandboxChatWorkspacePackagesAndIsolationPersist$'
```

The optional `TestSandboxPublicHTTPFetchUsesCheckedBroker` and
`TestSandboxPythonPublicHTTPSUsesCheckedProxy` exercise `https://example.com`
and require working public DNS and trusted TLS. Check for skips. Run only with
approved outbound access.

Without a delegated cgroup subtree or dedicated runtime root, the Linux
acceptance tests skip and the product worker fails closed. A skipped test or a
successful Linux cross-compile is not evidence that cgroup limits, package
installation, persistence or descendant cleanup ran.
