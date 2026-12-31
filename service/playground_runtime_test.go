package service

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxRuntimeRequiresDedicatedCompleteRoot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("runtime root permissions require Linux")
	}
	for _, path := range []string{string(filepath.Separator), "relative/runtime", filepath.Join(t.TempDir(), "absent")} {
		t.Setenv("PLAYGROUND_SANDBOX_RUNTIME_ROOT", path)
		_, err := sandboxRuntimeRoot()
		require.ErrorIs(t, err, ErrSandboxUnavailable)
	}
	root := t.TempDir()
	t.Setenv("PLAYGROUND_SANDBOX_RUNTIME_ROOT", root)
	require.NoError(t, os.Chmod(root, 0o770))
	_, err := sandboxRuntimeRoot()
	require.ErrorContains(t, err, "not private")
	require.NoError(t, os.Chmod(root, 0o700))
	_, err = sandboxRuntimeRoot()
	require.ErrorContains(t, err, "incomplete")
	for _, path := range []string{"bin/sh", "usr/bin/env", "sandbox-worker"} {
		path = filepath.Join(root, filepath.FromSlash(path))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte("runtime placeholder, never executed"), 0o600))
	}
	path, err := sandboxRuntimeRoot()
	require.NoError(t, err)
	assert.Equal(t, root, path)
}
