//go:build linux

package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requireLinuxSandboxAcceptance(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 || os.Getegid() == 0 {
		t.Skip("run the unprivileged API account; root is deliberately rejected by the worker")
	}
	if strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_CGROUP_ROOT")) == "" {
		t.Skip("PLAYGROUND_SANDBOX_CGROUP_ROOT must point to a delegated cgroup-v2 cpu/memory/pids subtree")
	}
	root, err := sandboxRuntimeRoot()
	if err != nil {
		t.Skip("dedicated PLAYGROUND_SANDBOX_RUNTIME_ROOT is not ready: " + err.Error())
	}
	t.Logf("using dedicated sandbox runtime root %s", root)
}

func linuxAcceptanceSetting() *operation_setting.PlaygroundSetting {
	setting := operation_setting.PlaygroundSetting{
		CodeExecutionEnabled:           true,
		CodeExecPerContainerRAMMB:      256,
		CodeExecPerContainerStorageMB:  256,
		CodeExecPerContainerCPUPercent: 50,
		CodeExecTimeoutValue:           60,
		CodeExecTimeoutUnit:            "seconds",
	}
	return &setting
}

func TestLinuxSandboxCgroupEnforcesAggregateLimits(t *testing.T) {
	if os.Getenv("PLAYGROUND_SANDBOX_INTEGRATION") != "1" {
		t.Skip("requires PLAYGROUND_SANDBOX_INTEGRATION=1")
	}
	if strings.TrimSpace(os.Getenv("PLAYGROUND_SANDBOX_CGROUP_ROOT")) == "" {
		t.Skip("requires a delegated cgroup-v2 subtree")
	}

	setting := linuxAcceptanceSetting()
	setting.CodeExecPerContainerRAMMB = 64
	setting.CodeExecPerContainerCPUPercent = 50
	group, err := newSandboxProcessGroup(setting)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, group.Close()) })

	memoryMax, err := group.root.ReadFile("memory.max")
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatInt(64*1024*1024, 10), strings.TrimSpace(string(memoryMax)))
	pidsMax, err := group.root.ReadFile("pids.max")
	require.NoError(t, err)
	assert.Equal(t, "128", strings.TrimSpace(string(pidsMax)))
	cpuMax, err := group.root.ReadFile("cpu.max")
	require.NoError(t, err)
	assert.Equal(t, "50000 100000", strings.TrimSpace(string(cpuMax)))

	t.Run("all forked descendants stay under pids.max", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `i=0; while [ "$i" -lt 200 ]; do sleep 30 & i=$((i+1)); done; wait`)
		group.configure(cmd)
		require.NoError(t, cmd.Start())
		defer func() {
			assert.NoError(t, group.Kill())
			_ = cmd.Wait()
		}()
		limitReached := regexp.MustCompile(`(?m)^max [1-9][0-9]*$`)
		require.Eventually(t, func() bool {
			events, err := group.root.ReadFile("pids.events")
			return err == nil && limitReached.Match(events)
		}, 5*time.Second, 20*time.Millisecond, "the kernel must reject a fork at the PID limit")

		currentRaw, err := group.root.ReadFile("pids.current")
		require.NoError(t, err)
		current, err := strconv.Atoi(strings.TrimSpace(string(currentRaw)))
		require.NoError(t, err)
		assert.LessOrEqual(t, current, 128)
	})

	t.Run("memory limit kills an oversized allocation", func(t *testing.T) {
		if _, err := exec.LookPath("python3"); err != nil {
			t.Skip("python3 is not installed in the test environment")
		}
		memoryGroup, err := newSandboxProcessGroup(setting)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, memoryGroup.Close()) })

		cmd := exec.CommandContext(t.Context(), "python3", "-c", "x=bytearray(200*1024*1024); print(len(x))")
		memoryGroup.configure(cmd)
		err = cmd.Run()
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		events, err := memoryGroup.root.ReadFile("memory.events")
		require.NoError(t, err)
		assert.Regexp(t, `(?m)^oom_kill [1-9][0-9]*$`, string(events))
	})
}

func TestLinuxSandboxGuestIdentityAndProcPrivacy(t *testing.T) {
	if os.Getenv("PLAYGROUND_SANDBOX_INTEGRATION") != "1" {
		t.Skip("requires PLAYGROUND_SANDBOX_INTEGRATION=1")
	}
	requireLinuxSandboxAcceptance(t)
	setting := linuxAcceptanceSetting()
	stdout, stderr, exit, err := runSandboxWorker(t.Context(), SandboxExecRequest{
		Language: "python", Code: `import os, socket
assert os.getuid() == 0 and os.getgid() == 0
assert socket.gethostname() == 'sandbox'
assert open('/proc/cpuinfo').read().splitlines()[1].endswith('Sandbox CPU')
assert open('/proc/meminfo').read().splitlines() == ['MemTotal: 262144 kB','SwapTotal: 0 kB']
assert [line.split()[0] for line in open('/proc/stat')] == ['cpu','cpu0','intr']
for path in ('diskstats','cmdline','version','uptime','loadavg','swaps','modules','partitions'):
    with open('/proc/'+path,'rb') as src:
        assert not src.read(1), path
mounts = open('/proc/self/mountinfo').read()
assert '/var/lib/' not in mounts and '/DATA/' not in mounts, mounts
for path in ('/', '/sandbox-worker', '/run/workspace-seed', '/run/sandbox-broker', '/proc/cpuinfo'):
    # None of these may expose the host's block/overlay filesystem statistics.
    import subprocess
    result = subprocess.check_output(['stat', '-f', '-c', '%T', path], text=True).strip()
    assert result in ('overlayfs', 'tmpfs'), (path, result)
print('private guest')`,
	}, t.TempDir(), 16*1024*1024, setting)
	require.NoError(t, err)
	require.Zero(t, exit, "%s", stderr)
	assert.Contains(t, stdout, "private guest")
	stdout, stderr, exit, err = runSandboxWorker(t.Context(), SandboxExecRequest{
		Language: "javascript", Code: `console.log('guest cpus',require('os').cpus().length)`,
	}, t.TempDir(), 16*1024*1024, setting)
	require.NoError(t, err)
	require.Zero(t, exit, "%s", stderr)
	assert.Equal(t, "guest cpus 1", strings.TrimSpace(stdout))
}

func TestLinuxSandboxTimeoutKillsAllDescendants(t *testing.T) {
	if os.Getenv("PLAYGROUND_SANDBOX_INTEGRATION") != "1" {
		t.Skip("requires PLAYGROUND_SANDBOX_INTEGRATION=1")
	}
	requireLinuxSandboxAcceptance(t)

	setting := linuxAcceptanceSetting()
	workspace := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	code := `i=0; while [ "$i" -lt 64 ]; do sleep 30 & i=$((i+1)); done; wait`
	stdout, stderr, exitCode, err := runSandboxWorker(ctx, SandboxExecRequest{
		Language: "shell",
		Code:     code,
	}, workspace, 128*1024*1024, setting)

	require.NoError(t, err, "stderr=%s stdout=%s", stderr, stdout)
	assert.Equal(t, 124, exitCode)
}

func TestLinuxSandboxDiskQuotaStopsOversizedWrite(t *testing.T) {
	if os.Getenv("PLAYGROUND_SANDBOX_INTEGRATION") != "1" {
		t.Skip("requires PLAYGROUND_SANDBOX_INTEGRATION=1")
	}
	requireLinuxSandboxAcceptance(t)

	setting := linuxAcceptanceSetting()
	setting.CodeExecPerContainerStorageMB = 1
	workspace := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, stderr, exit, err := runSandboxWorker(ctx, SandboxExecRequest{
		Language: "shell",
		Code:     `dd if=/dev/zero of=big.bin bs=1M count=10 status=none`,
	}, workspace, 1024*1024, setting)
	require.NoError(t, err)
	require.NotZero(t, exit)
	assert.Contains(t, stderr, "No space left on device")
	info, err := os.Stat(filepath.Join(workspace, "big.bin"))
	require.NoError(t, err)
	assert.LessOrEqual(t, info.Size(), int64(1024*1024))
}

func TestLinuxSandboxChatWorkspacePackagesAndIsolationPersist(t *testing.T) {
	if os.Getenv("PLAYGROUND_SANDBOX_INTEGRATION") != "1" {
		t.Skip("requires PLAYGROUND_SANDBOX_INTEGRATION=1")
	}
	if os.Getenv("PLAYGROUND_SANDBOX_PACKAGE_INTEGRATION") != "1" {
		t.Skip("requires PLAYGROUND_SANDBOX_PACKAGE_INTEGRATION=1 for real pip/npm network acceptance")
	}
	requireLinuxSandboxAcceptance(t)

	setting := linuxAcceptanceSetting()
	setting.CodeExecPerContainerRAMMB = 512
	setting.CodeExecPerContainerStorageMB = 512
	setting.CodeExecTimeoutValue = 240
	workspace := t.TempDir()

	installCode := `set -eu
printf 'chat-file\n' > persisted.txt
python3 -m pip install --break-system-packages six
python3 - <<'PY'
import six
print('PIP_OK', six.__version__)
PY
npm install --no-save is-odd
node -e "const isOdd=require('is-odd'); if(!isOdd(3)) process.exit(1); console.log('NPM_OK')"
`
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	stdout, stderr, exitCode, err := runSandboxWorker(ctx, SandboxExecRequest{
		Language: "shell",
		Code:     installCode,
	}, workspace, 512*1024*1024, setting)
	cancel()
	require.NoError(t, err, "install worker failed: stderr=%s stdout=%s", stderr, stdout)
	require.Zero(t, exitCode, "install worker exited: stderr=%s stdout=%s", stderr, stdout)
	assert.Contains(t, stdout, "PIP_OK")
	assert.Contains(t, stdout, "NPM_OK")
	require.FileExists(t, filepath.Join(workspace, "persisted.txt"))

	persistCode := `set -eu
grep -q '^chat-file$' persisted.txt
python3 - <<'PY'
import six
print('PIP_PERSISTED', six.__version__)
PY
node -e "const isOdd=require('is-odd'); if(!isOdd(3)) process.exit(1); console.log('NPM_PERSISTED')"
`
	ctx, cancel = context.WithTimeout(context.Background(), 60*time.Second)
	stdout, stderr, exitCode, err = runSandboxWorker(ctx, SandboxExecRequest{
		Language: "shell",
		Code:     persistCode,
	}, workspace, 512*1024*1024, setting)
	cancel()
	require.NoError(t, err, "persistence worker failed: stderr=%s stdout=%s", stderr, stdout)
	require.Zero(t, exitCode, "persistence worker exited: stderr=%s stdout=%s", stderr, stdout)
	assert.Contains(t, stdout, "PIP_PERSISTED")
	assert.Contains(t, stdout, "NPM_PERSISTED")

	otherWorkspace := t.TempDir()
	ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
	_, otherStderr, otherExit, otherErr := runSandboxWorker(ctx, SandboxExecRequest{
		Language: "shell",
		Code:     `test ! -e .pylibs/six.py && test ! -e node_modules/is-odd && cat persisted.txt`,
	}, otherWorkspace, 128*1024*1024, setting)
	cancel()
	require.NoError(t, otherErr)
	assert.Contains(t, otherStderr, "persisted.txt: No such file or directory")
	assert.NotZero(t, otherExit)
}
