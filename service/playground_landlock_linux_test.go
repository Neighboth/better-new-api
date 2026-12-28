//go:build linux

package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLandlockSandboxAllowsRuntimeSyscalls runs applyWorkerLandlockSandbox in a
// child process and exercises ordinary Go runtime/file syscalls afterwards.
// Both the Landlock file-type rules and the seccomp clone-flags guard must be
// correct or the child fails with EINVAL/EPERM before producing its marker.
func TestLandlockSandboxAllowsRuntimeSyscalls(t *testing.T) {
	if os.Getenv("PLAYGROUND_LANDLOCK_TEST_CHILD") == "1" {
		workspace := os.Getenv("PLAYGROUND_LANDLOCK_TEST_WORKSPACE")
		broker := os.Getenv("PLAYGROUND_LANDLOCK_TEST_BROKER")
		if err := applyWorkerLandlockSandbox(workspace, broker, 1); err != nil {
			fmt.Fprintln(os.Stderr, "sandbox:", err)
			os.Exit(1)
		}
		path := filepath.Join(workspace, "result.txt")
		if err := os.WriteFile(path, []byte("ok"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "write:", err)
			os.Exit(1)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "ok" {
			fmt.Fprintln(os.Stderr, "read:", err, string(data))
			os.Exit(1)
		}
		fmt.Println("LANDLOCK_OK")
		return
	}
	if detectLandlockABI() < 4 {
		t.Skip("kernel does not provide Landlock ABI >= 4")
	}
	base := t.TempDir()
	workspace, broker := filepath.Join(base, "workspace"), filepath.Join(base, "broker")
	require.NoError(t, os.MkdirAll(workspace, 0o700))
	require.NoError(t, os.MkdirAll(broker, 0o700))
	cmd := exec.Command(os.Args[0], "-test.run=^TestLandlockSandboxAllowsRuntimeSyscalls$")
	cmd.Env = append(os.Environ(),
		"PLAYGROUND_LANDLOCK_TEST_CHILD=1",
		"PLAYGROUND_LANDLOCK_TEST_WORKSPACE="+workspace,
		"PLAYGROUND_LANDLOCK_TEST_BROKER="+broker,
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	assert.Contains(t, string(out), "LANDLOCK_OK")
}
