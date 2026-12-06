package service

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
)

func TestVideoWatermarkHonorsExplicitUserExemptions(t *testing.T) {
	cfg := operation_setting.GetVideoStorageSetting()
	before := *cfg
	t.Cleanup(func() { *cfg = before })
	cfg.WatermarkEnabled = true
	cfg.WatermarkConfig = `{"text":"site","exempt_users":[42]}`
	assert.False(t, ShouldApplyVideoWatermark(42, "video-model"))
	assert.True(t, ShouldApplyVideoWatermark(7, "video-model"))
	assert.True(t, ShouldApplyVideoWatermark(0, "video-model"))
}
