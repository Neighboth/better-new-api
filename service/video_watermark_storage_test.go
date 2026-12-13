package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWatermarkStoragePreflightCreatesAndRemovesOnlyItsProbe(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(VideoWatermarkDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(VideoWatermarkDir, "keep.png"), []byte("keep"), 0644))
	require.NoError(t, PreflightVideoWatermarkStorage())
	files, err := os.ReadDir(VideoWatermarkDir)
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, "keep.png", files[0].Name())
}

func TestWatermarkManifestCleanupKeepsSharedStampThenDeletesLastReference(t *testing.T) {
	root := t.TempDir()
	name := "stamp_logo_0123456789abcdef0123456789abcdef.png"
	require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte("stamp"), 0644))
	previous := operation_setting.VideoWatermarkConfig{LogoFile: name}
	next := operation_setting.VideoWatermarkConfig{TextFile: name}
	require.NoError(t, cleanupUnusedVideoWatermarkAssetsAt(root, previous, next))
	_, err := os.Stat(filepath.Join(root, name))
	require.NoError(t, err)
	require.NoError(t, cleanupUnusedVideoWatermarkAssetsAt(root, next, operation_setting.VideoWatermarkConfig{}))
	_, err = os.Stat(filepath.Join(root, name))
	assert.True(t, os.IsNotExist(err))
}

func TestWatermarkLayerResolutionUsesSavedManifestNotOtherDrafts(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(VideoWatermarkDir, 0755))
	name := "stamp_logo_0123456789abcdef0123456789abcdef.png"
	for _, file := range []string{name, VideoWatermarkLogoFile, VideoWatermarkCombinedFile} {
		require.NoError(t, os.WriteFile(filepath.Join(VideoWatermarkDir, file), []byte("stamp"), 0644))
	}
	layers := resolveWatermarkLayers(operation_setting.VideoWatermarkConfig{LogoURL: "/uploads/videos/watermark/logo_test.png", LogoFile: name})
	require.Len(t, layers, 1)
	assert.Equal(t, filepath.Join(VideoWatermarkDir, name), layers[0].path)
	assert.Empty(t, resolveWatermarkLayers(operation_setting.VideoWatermarkConfig{}), "removing all layers must not revive the legacy combined stamp")
}

func TestWatermarkLogoFallbackRejectsPathsOutsideWatermarkStorage(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(VideoWatermarkDir, 0755))
	require.NoError(t, os.WriteFile("private.png", []byte("private file"), 0644))
	assert.Empty(t, resolveWatermarkLayers(operation_setting.VideoWatermarkConfig{
		LogoURL: "/uploads/videos/../../private.png",
	}))
	require.NoError(t, os.WriteFile(filepath.Join(VideoWatermarkDir, "logo_valid.png"), []byte("logo"), 0644))
	layers := resolveWatermarkLayers(operation_setting.VideoWatermarkConfig{
		LogoURL: "/uploads/videos/watermark/logo_valid.png",
	})
	require.Len(t, layers, 1)
	assert.Equal(t, filepath.Join(VideoWatermarkDir, "logo_valid.png"), layers[0].path)
}
