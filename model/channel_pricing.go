package model

import (
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// GetChannelModelPriceMultiplier is shared by published prices and billing.
// Invalid entries do not mask a valid, less-specific fallback.
func GetChannelModelPriceMultiplier(raw *string, modelName string) float64 {
	if raw == nil || *raw == "" {
		return 1
	}
	var overrides map[string]float64
	if err := common.UnmarshalJsonStr(*raw, &overrides); err != nil {
		return 1
	}
	for _, key := range []string{modelName, strings.ToLower(modelName), "*", "default"} {
		if value, ok := overrides[key]; ok && value > 0 && value <= 1000 && !math.IsNaN(value) && !math.IsInf(value, 0) {
			return value
		}
	}
	return 1
}
