package service

import (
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
		Text:         "PixRouter Studio",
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
