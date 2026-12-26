package controller

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyPricingUptimeUsesEachChannelsOwnMeasurement(t *testing.T) {
	pricingUptimeCache.Lock()
	previousModels := pricingUptimeCache.models
	previousChannels := pricingUptimeCache.channels
	previousFetchedAt := pricingUptimeCache.fetchedAt
	pricingUptimeCache.models = map[string]pricingUptimeEntry{
		"model-with-tps": {Rate: 97.5, AvgTps: 42.25},
	}
	pricingUptimeCache.channels = map[int]pricingUptimeEntry{
		1: {Rate: 99.5, AvgTps: 51.5},
		3: {Rate: 80.0, AvgTps: 12.25},
	}
	pricingUptimeCache.fetchedAt = time.Now()
	pricingUptimeCache.Unlock()
	t.Cleanup(func() {
		pricingUptimeCache.Lock()
		pricingUptimeCache.models = previousModels
		pricingUptimeCache.channels = previousChannels
		pricingUptimeCache.fetchedAt = previousFetchedAt
		pricingUptimeCache.Unlock()
	})

	pricing := []model.Pricing{
		{
			ModelName: "model-with-tps",
			Channels: []model.PricingChannel{
				{Id: 1, Name: "provider-a", Group: "default"},
				{Id: 2, Name: "provider-b", Group: "default"},
				{Id: 3, Name: "provider-c", Group: "default"},
			},
		},
		{
			ModelName: "model-without-measurement",
			Channels:  []model.PricingChannel{{Id: 4, Name: "other", Group: "default"}},
		},
	}

	enriched := applyPricingUptime(pricing)

	require.Len(t, enriched, 2)
	require.Len(t, enriched[0].Channels, 3)
	first := enriched[0].Channels[0]
	require.NotNil(t, first.Uptime)
	assert.Equal(t, 99.5, *first.Uptime)
	assert.Equal(t, 51.5, first.TPS)

	unmeasuredProvider := enriched[0].Channels[1]
	assert.Nil(t, unmeasuredProvider.Uptime, "a provider without its own requests must not copy the model rate")
	assert.Zero(t, unmeasuredProvider.TPS)

	third := enriched[0].Channels[2]
	require.NotNil(t, third.Uptime)
	assert.Equal(t, 80.0, *third.Uptime)
	assert.Equal(t, 12.25, third.TPS)

	unmeasured := enriched[1].Channels[0]
	assert.Nil(t, unmeasured.Uptime)
	assert.Zero(t, unmeasured.TPS)
}
