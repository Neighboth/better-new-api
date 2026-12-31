package helper

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
)

func strPtr(s string) *string { return &s }

func TestGetChannelModelDiscount(t *testing.T) {
	assert.Equal(t, 1.0, GetChannelModelDiscount(nil, "gpt-4o"))
	assert.Equal(t, 1.0, GetChannelModelDiscount(&model.Channel{}, "gpt-4o"))
	assert.Equal(t, 1.0, GetChannelModelDiscount(&model.Channel{ModelRatioOverride: strPtr("")}, "gpt-4o"))
	assert.Equal(t, 1.0, GetChannelModelDiscount(&model.Channel{ModelRatioOverride: strPtr("not-json")}, "gpt-4o"))
	assert.Equal(t, 0.5, GetChannelModelDiscount(&model.Channel{ModelRatioOverride: strPtr(`{"gpt-4o":0.5}`)}, "gpt-4o"))
	assert.Equal(t, 1.0, GetChannelModelDiscount(&model.Channel{ModelRatioOverride: strPtr(`{"gpt-4o":0.5}`)}, "other-model"))
	assert.Equal(t, 1.0, GetChannelModelDiscount(&model.Channel{ModelRatioOverride: strPtr(`{"gpt-4o":0}`)}, "gpt-4o"))
	assert.Equal(t, 1.0, GetChannelModelDiscount(&model.Channel{ModelRatioOverride: strPtr(`{"gpt-4o":-1}`)}, "gpt-4o"))
}

func TestGetChannelModelDiscountMatchesPublishedLookup(t *testing.T) {
	for _, test := range []struct {
		name, raw string
		want      float64
	}{
		{"exact precedes lowercase and wildcard", `{"Model-A":0.5,"model-a":0.25,"*":2}`, 0.5},
		{"lowercase", `{"model-a":0.25,"*":2}`, 0.25},
		{"wildcard", `{"*":2,"default":3}`, 2},
		{"default", `{"default":3}`, 3},
		{"invalid exact falls back to wildcard", `{"Model-A":-1,"*":0.5}`, 0.5},
		{"excessive exact falls back to default", `{"Model-A":1001,"default":0.5}`, 0.5},
		{"excessive wildcard rejected", `{"*":1001}`, 1},
		{"upper bound accepted", `{"default":1000}`, 1000},
	} {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, GetChannelModelDiscount(&model.Channel{ModelRatioOverride: strPtr(test.raw)}, "Model-A"))
		})
	}
}
