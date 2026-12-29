package service

import (
	"math"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAudioDurationBillingPreservesLongMediaAndAuditsOverflow(t *testing.T) {
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	oldUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 1_000_000
	t.Cleanup(func() {
		common.QuotaPerUnit = oldUnit
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{"audio-hour":"duration_hour","audio-second":"duration_second"}`,
	}))
	for _, tc := range []struct {
		name, model string
		duration    float64
		want        int
		overflow    bool
	}{
		{"long media", "audio-hour", 3601, 20006, false},
		{"fractional media", "audio-second", 3.2, 64000, false},
		{"unrepresentable duration", "audio-second", math.MaxFloat64, common.MaxQuota, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			quota, clamp := calculateAudioQuota(QuotaInfo{
				ModelName: tc.model, UsePrice: true, ModelPrice: .02, GroupRatio: 1,
				UseTimeSeconds: 1, BillingDurationSeconds: tc.duration,
			})
			assert.Equal(t, tc.want, quota)
			assert.Equal(t, tc.duration, billingDurationSeconds(textQuotaSummary{UseTimeSeconds: 1, BillingDurationSeconds: tc.duration}))
			if tc.overflow {
				require.NotNil(t, clamp)
				assert.Equal(t, common.QuotaClampOverflow, clamp.Kind)
				assert.Equal(t, common.MaxQuota, clamp.Clamped)
			} else {
				assert.Nil(t, clamp)
			}
		})
	}
}
