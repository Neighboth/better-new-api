package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	operation_setting "github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestComputeOverlayPlacementPreservesAspectRatioAcrossOrientations(t *testing.T) {
	// Landscape 16:9 video with 2:1 stamp
	w, h, x, y := computeOverlayPlacement(1920, 1080, 400, 200, 20, 88, 88)
	assert.Equal(t, 0, w%2)
	assert.Equal(t, 0, h%2)
	assert.InDelta(t, 2.0, float64(w)/float64(h), 0.1)
	assert.GreaterOrEqual(t, x, 8)
	assert.LessOrEqual(t, x+w, 1920)
	assert.LessOrEqual(t, y+h, 1080)

	// Portrait 9:16 video with tall stamp must never exceed 45% video height
	pw, ph, px, py := computeOverlayPlacement(720, 1280, 300, 600, 50, 50, 50)
	assert.LessOrEqual(t, ph, 1280*45/100+2)
	assert.LessOrEqual(t, px+pw, 720)
	assert.LessOrEqual(t, py+ph, 1280)
}

func TestShouldApplyVideoWatermarkModelExemption(t *testing.T) {
	st := operation_setting.GetVideoStorageSetting()
	prevEnabled := st.WatermarkEnabled
	prevCfg := st.WatermarkConfig
	t.Cleanup(func() {
		st.WatermarkEnabled = prevEnabled
		st.WatermarkConfig = prevCfg
	})

	rawCfg, err := common.Marshal(operation_setting.VideoWatermarkConfig{
		Text:         "Studio Watermark",
		ExemptModels: []string{"veo-3-pro", "sora-2"},
	})
	require.NoError(t, err)
	st.WatermarkEnabled = true
	st.WatermarkConfig = string(rawCfg)

	assert.False(t, ShouldApplyVideoWatermark(0, "veo-3-pro"))
	assert.False(t, ShouldApplyVideoWatermark(0, "SORA-2"))
	assert.True(t, ShouldApplyVideoWatermark(0, "kling-2.1"))

	st.WatermarkEnabled = false
	assert.False(t, ShouldApplyVideoWatermark(0, "kling-2.1"))
}

func TestCleanupUnusedVideoWatermarkAssetsRemovesReplacedAssets(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"logo_old.png",
		"logo_new.png",
		VideoWatermarkLogoFile,
		VideoWatermarkTextFile,
		VideoWatermarkCombinedFile,
		"unrelated.txt",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte("asset"), 0o600))
	}

	previous := operation_setting.VideoWatermarkConfig{
		LogoURL:    "/uploads/videos/watermark/logo_old.png",
		Text:       "Old label",
		LayoutMode: "combined",
	}
	next := operation_setting.VideoWatermarkConfig{
		LogoURL:    "/uploads/videos/watermark/logo_new.png",
		Text:       "New label",
		LayoutMode: "independent",
	}

	require.NoError(t, cleanupUnusedVideoWatermarkAssetsAt(root, previous, next))
	for _, name := range []string{
		"logo_old.png",
		VideoWatermarkLogoFile,
		VideoWatermarkTextFile,
		VideoWatermarkCombinedFile,
	} {
		_, err := os.Stat(filepath.Join(root, name))
		assert.True(t, os.IsNotExist(err), "%s should be removed", name)
	}
	for _, name := range []string{"logo_new.png", "unrelated.txt"} {
		_, err := os.Stat(filepath.Join(root, name))
		assert.NoError(t, err, "%s should be preserved", name)
	}
}

func TestWatermarkCleanupSweepsOrphanUploadsAndUnreferencedDrafts(t *testing.T) {
	root := t.TempDir()
	// The uploaded logo is only referenced by the browser until the design is
	// saved, and the render endpoint writes a fresh stamp before the manifest
	// commits. Both become orphans the committed config no longer mentions.
	for _, name := range []string{
		"logo_removed.png",
		"logo_active.png",
		"stamp_logo_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png",
		"stamp_text_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.png",
		"stamp_logo_cccccccccccccccccccccccccccccccc.png",
		"unrelated.txt",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte("asset"), 0o600))
	}
	previous := operation_setting.VideoWatermarkConfig{}
	next := operation_setting.VideoWatermarkConfig{
		LogoURL:  "/uploads/videos/watermark/logo_active.png",
		LogoFile: "stamp_logo_cccccccccccccccccccccccccccccccc.png",
	}
	require.NoError(t, cleanupUnusedVideoWatermarkAssetsAt(root, previous, next))
	for _, name := range []string{
		"logo_removed.png",
		"stamp_logo_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png",
		"stamp_text_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.png",
	} {
		_, err := os.Stat(filepath.Join(root, name))
		assert.True(t, os.IsNotExist(err), "%s orphan should be removed", name)
	}
	for _, name := range []string{
		"logo_active.png",
		"stamp_logo_cccccccccccccccccccccccccccccccc.png",
		"unrelated.txt",
	} {
		_, err := os.Stat(filepath.Join(root, name))
		assert.NoError(t, err, "%s should be preserved", name)
	}
}

func TestCleanupUnusedVideoWatermarkAssetsRejectsLogoPathTraversal(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "keep.png"), []byte("keep"), 0o600))
	previous := operation_setting.VideoWatermarkConfig{
		LogoURL: "/uploads/videos/watermark/../keep.png",
	}
	next := operation_setting.VideoWatermarkConfig{}

	require.NoError(t, cleanupUnusedVideoWatermarkAssetsAt(root, previous, next))
	_, err := os.Stat(filepath.Join(root, "keep.png"))
	assert.NoError(t, err)
}
