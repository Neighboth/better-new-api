package model

import (
	"github.com/stretchr/testify/assert"
	"math"
	"testing"
)

func TestVideoPricesRejectInvalidStoredTariffs(t *testing.T) {
	for _, prices := range []map[string]float64{{"unknown": 1}, {"1080p": -1}, {"1080p": math.Inf(1)}, {"2160p": math.NaN()}, {"720p": 1001}} {
		m := Model{VideoSecondPrices: prices}
		assert.Error(t, m.NormalizePresentation())
	}
	assert.NoError(t, validateVideoSecondPrices(map[string]float64{"1080p": 0, "4k": .2, "8k": .5, "360p": .01}))
	assert.Error(t, validateVideoSecondPrices(map[string]float64{"4k": .2, "2160p": .3}))
}
