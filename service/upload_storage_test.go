package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreflightUploadsStorageProbesRealWriteRenameDelete(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, PreflightUploadsStorage())
	entries, err := os.ReadDir(filepath.Join("uploads", "videos"))
	require.NoError(t, err)
	assert.Empty(t, entries, "the probe must clean up after itself")
}

func TestPreflightUploadsStorageReportsBlockedUploadPath(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("uploads", []byte("not a directory"), 0o600))
	err := PreflightUploadsStorage()
	require.Error(t, err)
}
