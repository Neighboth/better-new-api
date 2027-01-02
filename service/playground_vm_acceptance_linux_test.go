//go:build linux

package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLinuxSandboxVMRootResourcesNetworkingAndWorkspace(t *testing.T) {
	if os.Getenv("PLAYGROUND_SANDBOX_INTEGRATION") != "1" || !sandboxVMConfigured() {
		t.Skip("requires an unprivileged KVM acceptance environment")
	}
	setting := linuxAcceptanceSetting()
	setting.CodeExecPerContainerRAMMB = 512
	setting.CodeExecPerContainerCPUPercent = 50
	setting.CodeExecPerContainerStorageMB = 4096
	setting.CodeExecPerContainerSwapMB = 64
	setting.CodeExecTimeoutValue = 120
	workspace := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	stdout, stderr, exit, err := runSandboxWorker(ctx, SandboxExecRequest{
		Language: "python", Files: map[string]string{"uploaded.txt": "uploaded payload"},
		Code: `import os, pathlib, subprocess, urllib.request
assert os.getuid() == 0 and os.getgid() == 0
assert os.cpu_count() == 1, os.cpu_count()
assert len(os.sched_getaffinity(0)) == 1
cpu = pathlib.Path('/proc/cpuinfo').read_text()
assert cpu.count('processor\t:') == 1, cpu
assert pathlib.Path('/sys/fs/cgroup/workload/cpu.max').read_text().strip() == '50000 100000'
disk = os.statvfs('/')
assert 3.5 * 1024**3 < disk.f_blocks * disk.f_frsize <= 4 * 1024**3, disk
assert 'model name' in cpu and 'Sandbox CPU' not in cpu
status = pathlib.Path('/proc/self/status').read_text()
assert 'CapEff:\t0000000000000000' not in status, status
pathlib.Path('/root/root-write-proof').write_text('root is writable')
pathlib.Path('/etc/root-write-proof').write_text('OS is writable')
assert pathlib.Path('uploaded.txt').read_text() == 'uploaded payload'
assert int(next(line.split()[1] for line in pathlib.Path('/proc/meminfo').read_text().splitlines() if line.startswith('SwapTotal:'))) > 60000
subprocess.run(['ip','address','show'],check=True,stdout=subprocess.DEVNULL)
assert '/DATA/' not in pathlib.Path('/proc/self/mountinfo').read_text()
with urllib.request.urlopen('https://example.com',timeout=20) as response:
    assert response.status == 200
print('ROOT_CPU_SWAP_UPLOAD_NETWORK_OK')
pathlib.Path('persisted.txt').write_text('workspace persists')
`,
	}, workspace, 4096*1024*1024, setting)
	require.NoError(t, err, "stdout=%s stderr=%s", stdout, stderr)
	require.Zero(t, exit, "stdout=%s stderr=%s", stdout, stderr)
	assert.Contains(t, stdout, "ROOT_CPU_SWAP_UPLOAD_NETWORK_OK")
	data, err := os.ReadFile(filepath.Join(workspace, "persisted.txt"))
	require.NoError(t, err)
	assert.Equal(t, "workspace persists", string(data))
	stdout, stderr, exit, err = runSandboxWorker(ctx, SandboxExecRequest{Language: "shell", Code: "test ! -e /root/root-write-proof && cat persisted.txt"}, workspace, 4096*1024*1024, setting)
	require.NoError(t, err)
	require.Zero(t, exit, "%s", stderr)
	assert.Contains(t, stdout, "workspace persists")
}
