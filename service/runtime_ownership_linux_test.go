//go:build linux

package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrepareRuntimeDataOwnershipIsNoOpWithoutRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("test covers the non-root no-op path")
	}
	dataDir := t.TempDir()
	t.Setenv("NEW_API_RUNTIME_DATA_DIR", dataDir)
	before, err := os.Stat(dataDir)
	require.NoError(t, err)

	require.NoError(t, PrepareRuntimeDataOwnership())

	after, err := os.Stat(dataDir)
	require.NoError(t, err)
	assert.Equal(t, before.Mode(), after.Mode())
}

func TestChownTreeToRuntimeUserSkipsEntriesAlreadyOwned(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "uploads", "videos"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "uploads", "videos", "clip.mp4"), []byte("x"), 0o644))

	// Passing the current UID/GID makes every entry already correct, so the
	// walk must skip chown for all of them and report zero changes.
	fixed, err := chownTreeToRuntimeUser(root, os.Getuid(), os.Getgid())
	require.NoError(t, err)
	assert.Zero(t, fixed)
	content, err := os.ReadFile(filepath.Join(root, "uploads", "videos", "clip.mp4"))
	require.NoError(t, err)
	assert.Equal(t, "x", string(content))
}
