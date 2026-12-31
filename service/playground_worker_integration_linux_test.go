//go:build linux

package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Run explicitly on a Linux host with unprivileged user namespaces:
// PLAYGROUND_SANDBOX_INTEGRATION=1 go test ./service -run TestIsolatedWorker -count=1
func TestIsolatedWorker(t *testing.T) {
	if os.Getenv("PLAYGROUND_SANDBOX_INTEGRATION") != "1" {
		t.Skip("requires an explicitly enabled Linux namespace integration environment")
	}
	requireLinuxSandboxAcceptance(t)
	require.NotEmpty(t, detectBwrapBinary(), "bubblewrap and unprivileged user namespaces are required")
	setting := *operation_setting.GetPlaygroundSetting()
	setting.CodeExecPerContainerRAMMB = 256
	t.Setenv("PLAYGROUND_TEST_SECRET", "application-secret-must-not-reach-worker")

	t.Run("guest zero is the unprivileged caller in a fresh namespace", func(t *testing.T) {
		require.NotZero(t, os.Geteuid(), "use an unprivileged test account")
		require.NotZero(t, os.Getegid())
		// --disable-userns creates a nested namespace. uid_map shows only
		// its immediate parent (0 -> 0), not the original host UID. Verify
		// ownership of a regular file copied by the unprivileged API as well.
		code := `import os
assert os.geteuid() == 0 and os.getegid() == 0
assert os.stat('input.txt').st_uid == 0
assert os.stat('input.txt').st_gid == 0
status = dict(line.split(':', 1) for line in open('/proc/self/status'))
assert int(status['NoNewPrivs']) == 1
for key in ['CapEff', 'CapPrm', 'CapBnd', 'CapAmb']:
    assert int(status[key], 16) == 0, key
assert not os.path.exists('/var/run/docker.sock')
assert not os.path.exists('/run/docker.sock')
assert not os.path.exists('/workspace/other-chat.txt')
print(*open('/proc/self/uid_map').read().split())
print(*open('/proc/self/gid_map').read().split())
for ns in ['user', 'pid', 'mnt', 'net', 'ipc']:
    print(os.readlink('/proc/self/ns/' + ns))
open('other-chat.txt', 'w').write('ok')`
		for range 2 {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			ws := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(ws, "input.txt"), []byte("demo"), 0o600))
			out, stderr, exit, err := runSandboxWorker(ctx, SandboxExecRequest{Language: "python", Code: code}, ws, 1024*1024, &setting)
			cancel()
			require.NoError(t, err)
			require.Zero(t, exit, stderr)
			lines := strings.Split(strings.TrimSpace(out), "\n")
			require.Len(t, lines, 7)
			assert.Equal(t, "0 0 1", lines[0])
			assert.Equal(t, "0 0 1", lines[1])
			for idx, ns := range []string{"user", "pid", "mnt", "net", "ipc"} {
				host, err := os.Readlink("/proc/self/ns/" + ns)
				require.NoError(t, err)
				assert.NotEqual(t, host, lines[idx+2], ns)
			}
			data, err := os.ReadFile(filepath.Join(ws, "other-chat.txt"))
			require.NoError(t, err)
			assert.Equal(t, "ok", string(data))
		}
	})

	t.Run("embedded runtimes execute behind the namespace boundary", func(t *testing.T) {
		for _, tc := range []struct{ language, code, want string }{
			{"javascript", `console.log(6 * 7)`, "42"},
			{"go", "package main\nimport \"fmt\"\nfunc main(){fmt.Println(42)}", "42"},
			{"lua", `print(6 * 7)`, "42"},
			{"sql", `SELECT 6 * 7;`, "42"},
		} {
			t.Run(tc.language, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				// Go links its executable on the bounded workspace, so allow
				// compiler scratch space. Disk exhaustion has a separate 1 MiB test.
				out, stderr, exit, err := runSandboxWorker(ctx, SandboxExecRequest{Language: tc.language, Code: tc.code}, t.TempDir(), 64*1024*1024, &setting)
				require.NoError(t, err)
				assert.Zero(t, exit, stderr)
				assert.Contains(t, out, tc.want)
			})
		}
	})

	t.Run("native code cannot access application secrets files or private networking", func(t *testing.T) {
		_, err := exec.LookPath("python3")
		require.NoError(t, err)
		code := `import os, urllib.request
assert os.getenv("PLAYGROUND_TEST_SECRET") is None
assert not os.path.exists("/data")
assert not os.path.exists("/proc/1/root/data")
try:
    urllib.request.urlopen("http://127.0.0.1:3000/api/status", timeout=2)
    raise AssertionError("private network was reachable")
except (urllib.error.URLError, OSError):
    pass
open("result.txt", "w").write("isolated")
print("isolation-ok")
`
		workspace := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, stderr, exit, err := runSandboxWorker(ctx, SandboxExecRequest{Language: "python", Code: code}, workspace, 1024*1024, &setting)
		require.NoError(t, err)
		require.Zero(t, exit, stderr)
		assert.Contains(t, out, "isolation-ok")
		data, err := os.ReadFile(filepath.Join(workspace, "result.txt"))
		require.NoError(t, err)
		assert.Equal(t, "isolated", string(data))
	})

	t.Run("output is bounded before crossing into the application", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, stderr, exit, err := runSandboxWorker(ctx, SandboxExecRequest{Language: "javascript", Code: `console.log("x".repeat(1024 * 1024))`}, t.TempDir(), 1024*1024, &setting)
		require.NoError(t, err)
		assert.Zero(t, exit, stderr)
		assert.LessOrEqual(t, len(out), maxSandboxOutputBytes)
	})
}
