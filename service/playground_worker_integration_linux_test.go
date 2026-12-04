package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
	require.NotEmpty(t, detectBwrapBinary(), "bubblewrap and unprivileged user namespaces are required")
	setting := *operation_setting.GetPlaygroundSetting()
	setting.CodeExecPerContainerRAMMB = 256
	t.Setenv("PLAYGROUND_TEST_SECRET", "application-secret-must-not-reach-worker")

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
				out, stderr, exit, err := runSandboxWorker(ctx, SandboxExecRequest{Language: tc.language, Code: tc.code}, t.TempDir(), 1024*1024, &setting)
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
