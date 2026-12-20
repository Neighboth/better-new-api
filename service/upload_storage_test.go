package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreflightUploadsStorageProbesRealWriteAndCleansUp(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, PreflightUploadsStorage())
	require.NoError(t, PreflightUploadsStorage(), "a healthy directory must stay writable on repeated runs")
	entries, err := os.ReadDir(filepath.Join("uploads", "videos"))
	require.NoError(t, err)
	assert.Empty(t, entries, "the probe must clean up after itself")
}

func TestPreflightUploadsStorageReportsBlockedUploadPath(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("uploads", []byte("not a directory"), 0o600))
	err := PreflightUploadsStorage()
	require.Error(t, err)
	content, readErr := os.ReadFile("uploads")
	require.NoError(t, readErr)
	assert.Equal(t, "not a directory", string(content), "preflight must not replace an existing path")
}
