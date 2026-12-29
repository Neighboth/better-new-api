package model

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCombinedModelPublicationHidesRawAndMappedVariants(t *testing.T) {
	mapping := `{"fast":"upstream-fast","mapped-only":"upstream-other"}`
	channel := &Channel{Models: "ordinary,fast,stable", ModelMapping: &mapping}
	config := dto.CombinedModel{Variants: []dto.CombinedModelVariant{
		{Model: "fast", MaxContextTokens: 64000}, {Model: "stable", MaxContextTokens: 128000},
	}}
	channel.SetSetting(dto.ChannelSettings{CombinedModels: map[string]dto.CombinedModel{"alias": config}})
	require.NoError(t, channel.ValidateSettings())
	assert.Equal(t, []string{"alias", "mapped-only", "ordinary"}, channel.PublishedModels())
	assert.Equal(t, config.Variants, channel.ModelVariants("alias"), "configured routing order is preserved")
	assert.Equal(t, 64000, channel.ModelVariants("fast")[0].MaxContextTokens)
	config.ShowVariants = true
	channel.SetSetting(dto.ChannelSettings{CombinedModels: map[string]dto.CombinedModel{"alias": config}})
	assert.Equal(t, []string{"alias", "fast", "mapped-only", "ordinary", "stable"}, channel.PublishedModels())
}

func TestCombinedModelSettingsRejectAmbiguousAndInvalidRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, alias, mapping string
		variants             []dto.CombinedModelVariant
	}{
		{"empty variants", "alias", "", nil},
		{"duplicate variants", "alias", "", []dto.CombinedModelVariant{{Model: "fast"}, {Model: "fast"}}},
		{"self alias", "alias", "", []dto.CombinedModelVariant{{Model: "alias"}}},
		{"invalid alias", "bad alias", "", []dto.CombinedModelVariant{{Model: "fast"}}},
		{"invalid variant", "alias", "", []dto.CombinedModelVariant{{Model: "bad,model"}}},
		{"oversized id", "alias", "", []dto.CombinedModelVariant{{Model: strings.Repeat("a", 256)}}},
		{"negative context", "alias", "", []dto.CombinedModelVariant{{Model: "fast", MaxContextTokens: -1}}},
		{"mapping conflict", "alias", `{"alias":"upstream"}`, []dto.CombinedModelVariant{{Model: "fast"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel := &Channel{ModelMapping: &tc.mapping}
			channel.SetSetting(dto.ChannelSettings{CombinedModels: map[string]dto.CombinedModel{
				tc.alias: {Variants: tc.variants},
			}})
			require.Error(t, channel.ValidateSettings())
		})
	}
}
