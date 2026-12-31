package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxNativeEntryPreservesPreviousGuestFilesAndEntryCleanup(t *testing.T) {
	for _, name := range []string{"sandbox_main.go", ".sandbox_run.cjs"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			previous := filepath.Join(dir, name)
			require.NoError(t, os.WriteFile(previous, []byte("guest-owned"), 0o600))
			entry, err := createSandboxNativeEntry(dir, name, "new code")
			require.NoError(t, err)
			body, err := os.ReadFile(previous)
			require.NoError(t, err)
			assert.Equal(t, "guest-owned", string(body))
			require.NoError(t, os.Remove(entry))
			body, err = os.ReadFile(previous)
			require.NoError(t, err)
			assert.Equal(t, "guest-owned", string(body))
		})
	}
}

func TestSandboxWebreadHelpersDoNotOverwriteGuestLibraries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".pylibs", "webread.py")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("guest library"), 0o600))
	ensureSandboxWebreadHelpers(dir)
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "guest library", string(body))
}
