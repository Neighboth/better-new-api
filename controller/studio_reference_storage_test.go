package controller

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreStudioReferencePreservesBlockedVideosFileAndRecovers(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll("uploads", 0o755))
	require.NoError(t, os.WriteFile("uploads/videos", []byte("stale blocker"), 0o600))
	png := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 64)...)

	url, err := storeStudioReference(7, bytes.NewReader(png), "png", 1<<20)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(url, "/uploads/videos/7/studio-ref-"), url)
	stored, err := os.ReadFile(filepath.FromSlash(strings.TrimPrefix(url, "/")))
	require.NoError(t, err)
	assert.Equal(t, png, stored)

	matches, err := filepath.Glob(filepath.Join("uploads", "videos.stale-*"))
	require.NoError(t, err)
	require.Len(t, matches, 1, "the blocking file must be preserved for the administrator")
	content, err := os.ReadFile(matches[0])
	require.NoError(t, err)
	assert.Equal(t, "stale blocker", string(content))
}
