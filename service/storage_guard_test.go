package service

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withStorageProbe replaces the OS probe for the duration of one test.
func withStorageProbe(t *testing.T, probe func(string) error) {
	t.Helper()
	original := storageProbe
	storageProbe = probe
	t.Cleanup(func() { storageProbe = original })
}

func staleEntries(t *testing.T, parent string) []string {
	t.Helper()
	entries, err := os.ReadDir(parent)
	require.NoError(t, err)
	var stale []string
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".stale-") {
			stale = append(stale, filepath.Join(parent, entry.Name()))
		}
	}
	return stale
}

func TestEnsureWritableStorageDirPreservesUnwritableDirectoryAndRestoresFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	target := filepath.Join("uploads", "videos", "42")
	require.NoError(t, os.MkdirAll(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "old.mp4"), []byte("old-video"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(target, "shared.mp4"), []byte("old-copy"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join("uploads", "videos", "7"), 0o755))
	rejected := false
	withStorageProbe(t, func(path string) error {
		if path == target && !rejected {
			rejected = true
			return fs.ErrPermission
		}
		return probeWritableStorageDir(path)
	})

	require.NoError(t, EnsureWritableStorageDir(target))

	// The fresh directory is writable and untouched content came along.
	require.NoError(t, probeWritableStorageDir(target))
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(target, "old.mp4"))
		return err == nil
	}, 5*time.Second, 20*time.Millisecond)
	content, err := os.ReadFile(filepath.Join(target, "old.mp4"))
	require.NoError(t, err)
	assert.Equal(t, "old-video", string(content))
	// The preserved directory is never deleted.
	stale := staleEntries(t, filepath.Join("uploads", "videos"))
	require.Len(t, stale, 1)
	preserved, err := os.ReadFile(filepath.Join(stale[0], "old.mp4"))
	require.NoError(t, err)
	assert.Equal(t, "old-video", string(preserved))
	// The unrelated sibling directory is not touched.
	_, err = os.Stat(filepath.Join("uploads", "videos", "7"))
	require.NoError(t, err)
}

func TestEnsureWritableStorageDirDoesNotOverwriteNewFilesDuringRestore(t *testing.T) {
	t.Chdir(t.TempDir())
	target := filepath.Join("uploads", "videos", "42")
	require.NoError(t, os.MkdirAll(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "clip.mp4"), []byte("stale-copy"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(target, "only-stale.mp4"), []byte("stale"), 0o644))
	rejected := false
	withStorageProbe(t, func(path string) error {
		if path == target && !rejected {
			rejected = true
			return fs.ErrPermission
		}
		return probeWritableStorageDir(path)
	})

	require.NoError(t, EnsureWritableStorageDir(target))
	require.NoError(t, os.WriteFile(filepath.Join(target, "clip.mp4"), []byte("fresh-copy"), 0o644))
	// The restore of the untouched file proves the background pass finished.
	require.Eventually(t, func() bool {
		_, statErr := os.Stat(filepath.Join(target, "only-stale.mp4"))
		return statErr == nil
	}, 5*time.Second, 20*time.Millisecond)
	content, err := os.ReadFile(filepath.Join(target, "clip.mp4"))
	require.NoError(t, err)
	assert.Equal(t, "fresh-copy", string(content), "a newly written file must win over the restored copy")
}

func TestEnsureWritableStorageDirKeepsOriginalOnNonPermissionFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	target := filepath.Join("uploads", "videos")
	require.NoError(t, os.MkdirAll(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "keep.mp4"), []byte("keep"), 0o644))
	withStorageProbe(t, func(path string) error {
		if path == target {
			return syscall.ENOSPC
		}
		return probeWritableStorageDir(path)
	})

	err := EnsureWritableStorageDir(target)
	require.Error(t, err)
	assert.Empty(t, staleEntries(t, target), "a full disk must never trigger a directory rename")
	content, readErr := os.ReadFile(filepath.Join(target, "keep.mp4"))
	require.NoError(t, readErr)
	assert.Equal(t, "keep", string(content))
}

func TestEnsureWritableStorageDirRestoresPathWhenFreshDirectoryStaysBlocked(t *testing.T) {
	t.Chdir(t.TempDir())
	target := filepath.Join("uploads", "videos", "42")
	require.NoError(t, os.MkdirAll(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "keep.mp4"), []byte("keep"), 0o644))
	calls := 0
	withStorageProbe(t, func(path string) error {
		if path != target {
			return probeWritableStorageDir(path)
		}
		calls++
		// First call rejects the existing directory; the retry on the fresh
		// directory also fails so the original must be restored.
		return fs.ErrPermission
	})

	err := EnsureWritableStorageDir(target)
	require.Error(t, err)
	assert.Equal(t, 2, calls)
	content, readErr := os.ReadFile(filepath.Join(target, "keep.mp4"))
	require.NoError(t, readErr)
	assert.Equal(t, "keep", string(content), "the original directory must be back in place")
	assert.Empty(t, staleEntries(t, filepath.Join("uploads", "videos")))
}

func TestEnsureWritableStorageDirRepairsUnwritableUploadsRoot(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(filepath.Join("uploads", "videos"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join("uploads", "videos", "old.mp4"), []byte("old-video"), 0o644))
	rejected := false
	withStorageProbe(t, func(path string) error {
		if path == "uploads" && !rejected {
			rejected = true
			return fs.ErrPermission
		}
		return probeWritableStorageDir(path)
	})

	require.NoError(t, EnsureWritableStorageDir("uploads"))

	require.NoError(t, probeWritableStorageDir("uploads"))
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join("uploads", "videos", "old.mp4"))
		return err == nil
	}, 5*time.Second, 20*time.Millisecond)
	stale := staleEntries(t, ".")
	require.Len(t, stale, 1)
	assert.True(t, strings.HasPrefix(filepath.Base(stale[0]), "uploads.stale-"))
}

func TestEnsureWritableStorageDirRecoversChildWhenUploadsRootWasMovedAside(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(filepath.Join("uploads", "videos"), 0o755))
	withStorageProbe(t, func(path string) error {
		if strings.HasPrefix(filepath.ToSlash(path), "uploads") && len(staleEntries(t, ".")) == 0 {
			return fs.ErrPermission
		}
		return probeWritableStorageDir(path)
	})

	require.NoError(t, EnsureWritableStorageDir(filepath.Join("uploads", "psiphon")))

	require.NoError(t, probeWritableStorageDir(filepath.Join("uploads", "psiphon")))
	require.Len(t, staleEntries(t, "."), 1)
}

func TestCanRepairUploadsPathStaysInsideUploadsTree(t *testing.T) {
	assert.True(t, canRepairUploadsPath("uploads"))
	assert.False(t, canRepairUploadsPath("."))
	assert.False(t, canRepairUploadsPath(".."))
	assert.False(t, canRepairUploadsPath("../uploads/videos"))
	assert.False(t, canRepairUploadsPath("/data/uploads/videos"))
	assert.True(t, canRepairUploadsPath("uploads/videos"))
	assert.True(t, canRepairUploadsPath("uploads/videos/watermark"))
}
