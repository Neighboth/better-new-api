package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnsureWritableRuntimeRootKeepsWritableWorkingDirectory(t *testing.T) {
	cwd := t.TempDir()
	fallback := t.TempDir()

	got, changed := resolveWritableRuntimeRoot(
		cwd,
		fallback,
		func(string) error { return nil },
	)
	require.False(t, changed)
	require.Equal(t, cwd, got)
}

func TestEnsureWritableRuntimeRootFallsBackWhenWorkingDirectoryIsUnwritable(t *testing.T) {
	fallback := t.TempDir()

	got, changed := resolveWritableRuntimeRoot(
		"/does/not/exist",
		fallback,
		func(path string) error {
			if path == "/does/not/exist" {
				return os.ErrPermission
			}
			return nil
		},
	)
	require.True(t, changed)
	require.Equal(t, fallback, got)
}

func TestEnsureWritableRuntimeRootReturnsWorkingDirectoryWhenFallbackIsUnusable(t *testing.T) {
	cwd := t.TempDir()

	got, changed := resolveWritableRuntimeRoot(
		cwd,
		filepath.Join(cwd, "missing"),
		func(path string) error {
			return os.ErrPermission
		},
	)
	require.False(t, changed)
	require.Equal(t, cwd, got)
}

func TestEnsureWritableRuntimeRootUsesConfiguredFallback(t *testing.T) {
	fallback := t.TempDir()

	got, changed := resolveWritableRuntimeRoot(
		"/does/not/exist",
		fallback,
		func(path string) error {
			if path == "/does/not/exist" {
				return os.ErrPermission
			}
			return nil
		},
	)
	require.True(t, changed)
	require.Equal(t, fallback, got)
}

func TestEnsureWritableRuntimeRootCreatesFallbackDirectory(t *testing.T) {
	parent := t.TempDir()
	fallback := filepath.Join(parent, "nested", "runtime")

	got, changed := resolveWritableRuntimeRoot(
		"/does/not/exist",
		fallback,
		probeWritableStorageDir,
	)
	require.True(t, changed)
	require.Equal(t, fallback, got)
	require.True(t, probeWritableStorageDir(fallback) == nil)

	// Clean up the nested directory tree this test created outside t.TempDir's
	// direct child so a failed assertion cannot leave runtime artifacts behind.
	_ = os.RemoveAll(parent)
}
