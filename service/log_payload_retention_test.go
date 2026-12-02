package service

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCleanupLogPayloadsWithBudgetEnforcesAgeAndSizeCap(t *testing.T) {
	tmpDir := t.TempDir()

	writeFile := func(rel string, size int, age time.Duration) string {
		full := filepath.Join(tmpDir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, bytes.Repeat([]byte("a"), size), 0o644))
		ts := time.Now().Add(-age)
		require.NoError(t, os.Chtimes(full, ts, ts))
		return full
	}

	expiredFile := writeFile("2026-11-20/aa/expired.json", 1024, 10*24*time.Hour)
	olderKeptDay := writeFile("2026-12-01/aa/older.json", 4096, 20*time.Hour)
	newestFile := writeFile("2026-12-02/bb/newest.json", 4096, 1*time.Hour)

	// Keep 3 days, cap total size to 5000 bytes -> expired AND olderKeptDay must be pruned, newest kept.
	res, err := cleanupLogPayloadsInDir(tmpDir, 3, 5000)
	require.NoError(t, err)
	assert.Equal(t, int64(2), res.DeletedFiles)

	_, err = os.Stat(expiredFile)
	assert.True(t, os.IsNotExist(err), "expired payload should be deleted")
	_, err = os.Stat(olderKeptDay)
	assert.True(t, os.IsNotExist(err), "oldest payload exceeding byte budget should be deleted")
	_, err = os.Stat(newestFile)
	assert.NoError(t, err, "newest payload within budget should be kept")
}
