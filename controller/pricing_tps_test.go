package controller

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyPricingUptimeCarriesMeasuredThroughput(t *testing.T) {
	pricingUptimeCache.Lock()
	previousModels := pricingUptimeCache.models
	previousFetchedAt := pricingUptimeCache.fetchedAt
	pricingUptimeCache.models = map[string]pricingUptimeEntry{
		"model-with-tps": {Rate: 97.5, AvgTps: 42.25},
	}
	pricingUptimeCache.fetchedAt = time.Now()
	pricingUptimeCache.Unlock()
	t.Cleanup(func() {
		pricingUptimeCache.Lock()
		pricingUptimeCache.models = previousModels
		pricingUptimeCache.fetchedAt = previousFetchedAt
		pricingUptimeCache.Unlock()
	})

	pricing := []model.Pricing{
		{
			ModelName: "model-with-tps",
			Channels:  []model.PricingChannel{{Id: 1, Name: "provider", Group: "default"}},
		},
		{
			ModelName: "model-without-measurement",
			Channels:  []model.PricingChannel{{Id: 2, Name: "other", Group: "default"}},
		},
	}

	enriched := applyPricingUptime(pricing)

	require.Len(t, enriched, 2)
	measured := enriched[0].Channels[0]
	require.NotNil(t, measured.Uptime)
	assert.Equal(t, 97.5, *measured.Uptime)
	assert.Equal(t, 42.25, measured.TPS)

	unmeasured := enriched[1].Channels[0]
	assert.Nil(t, unmeasured.Uptime)
	assert.Zero(t, unmeasured.TPS)
}
