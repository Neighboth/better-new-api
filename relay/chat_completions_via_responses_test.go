package relay

import (
	"math"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsResponsesEventStreamContentType(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		want        bool
	}{
		{name: "plain", contentType: "text/event-stream", want: true},
		{name: "mixed case with charset", contentType: "Text/Event-Stream; charset=utf-8", want: true},
		{name: "json", contentType: "application/json", want: false},
		{name: "empty", contentType: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isResponsesEventStreamContentType(tt.contentType))
		})
	}
}

func TestRecalcQuotaFromRatiosIgnoresInvalidMultipliers(t *testing.T) {
	info := &relaycommon.RelayInfo{
		PriceData: types.PriceData{
			Quota: 100,
		},
	}
	info.PriceData.AddOtherRatio("duration", 2)

	quota, ok := recalcQuotaFromRatios(info, map[string]float64{
		"duration": 3,
		"zero":     0,
		"negative": -1,
		"nan":      math.NaN(),
		"inf":      math.Inf(1),
	})

	require.True(t, ok)
	assert.Equal(t, 150, quota)
	assert.Equal(t, map[string]float64{"duration": 3}, info.PriceData.OtherRatios())
}

func TestRecalcQuotaFromRatiosRejectsAllInvalidAdjustedRatios(t *testing.T) {
	info := &relaycommon.RelayInfo{
		PriceData: types.PriceData{
			Quota: 100,
		},
	}
	info.PriceData.AddOtherRatio("duration", 2)

	quota, ok := recalcQuotaFromRatios(info, map[string]float64{
		"zero":     0,
		"negative": -1,
		"nan":      math.NaN(),
		"inf":      math.Inf(1),
	})

	require.False(t, ok)
	assert.Equal(t, 0, quota)
	assert.Equal(t, map[string]float64{"duration": 2}, info.PriceData.OtherRatios(), "a rejected adjustment must not mutate the billing context")
	assert.Equal(t, 100, info.PriceData.Quota)
}

func TestRecalcQuotaFromRatiosPreservesRawBaseAndSelectedChannel(t *testing.T) {
	for _, adjustedChannel := range []map[string]float64{
		{"seconds": 8},
		{"seconds": 8, "channel_discount": 999},
	} {
		baseQuota := 1.75
		info := &relaycommon.RelayInfo{PriceData: types.PriceData{Quota: 3, PerCallBaseQuota: &baseQuota}}
		info.PriceData.AddOtherRatio("seconds", 4)
		info.PriceData.AddOtherRatio("channel_discount", 0.5)

		quota, ok := recalcQuotaFromRatios(info, adjustedChannel)

		require.True(t, ok)
		assert.Equal(t, 7, quota, "submit adjustments must not reverse an already truncated price")
		assert.Equal(t, map[string]float64{"seconds": 8, "channel_discount": 0.5}, info.PriceData.OtherRatios(), "provider adjustments cannot replace the selected channel price")
		assert.Equal(t, 1.75, *info.PriceData.PerCallBaseQuota)
	}
}

func TestRecalcQuotaFromRatiosRejectsInvalidTaskFactorsWithoutMutation(t *testing.T) {
	baseQuota := 1.75
	info := &relaycommon.RelayInfo{PriceData: types.PriceData{Quota: 3, PerCallBaseQuota: &baseQuota}}
	info.PriceData.AddOtherRatio("seconds", 4)
	info.PriceData.AddOtherRatio("channel_discount", 0.5)

	quota, ok := recalcQuotaFromRatios(info, map[string]float64{"seconds": math.NaN(), "channel_discount": 2})

	require.False(t, ok)
	assert.Zero(t, quota)
	assert.Equal(t, map[string]float64{"seconds": 4, "channel_discount": 0.5}, info.PriceData.OtherRatios())
	assert.Equal(t, 3, info.PriceData.Quota)
}
