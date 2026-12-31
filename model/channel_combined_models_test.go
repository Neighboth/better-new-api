package model

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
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
		{"mapping targets alias", "alias", `{"fast":"alias"}`, []dto.CombinedModelVariant{{Model: "fast"}}},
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

func TestCombinedModelSharedBackendsPublishAndSelectEveryPublicAlias(t *testing.T) {
	resetPricingEndpointTestTables(t)
	aliases := []string{"deepseek-v4.1-flash", "deepseek-v4.1-flash-1214", "deepseek-v4.1-flash:free"}
	config := dto.CombinedModel{Variants: []dto.CombinedModelVariant{
		{Model: "flash-64k", MaxContextTokens: 64000},
		{Model: "flash-128k", MaxContextTokens: 128000},
		{Model: "flash-256k", MaxContextTokens: 256000},
	}}
	settings := dto.ChannelSettings{CombinedModels: map[string]dto.CombinedModel{}}
	for _, alias := range aliases {
		settings.CombinedModels[alias] = config
	}
	mapping := `{"deepseek-v4.1-flash":"legacy-provider-name","deepseek-v4.1-flash:free":"legacy-provider-name","deepseek-v4.1-flash-1214":"legacy-provider-name","flash-64k":"provider/flash-small","flash-128k":"provider/flash-medium","flash-256k":"provider/flash-large"}`
	channel := &Channel{Id: 8194, Type: constant.ChannelTypeOpenAI, Key: "fixture", Group: "default", Status: common.ChannelStatusEnabled, Models: "flash-64k,flash-128k,flash-256k", ModelMapping: &mapping}
	channel.SetSetting(settings)
	require.NoError(t, channel.ValidateSettings(), "public mapping origins must not shadow explicit combined variants")
	require.NoError(t, DB.Create(channel).Error)
	require.NoError(t, channel.AddAbilities(DB))
	assert.Equal(t, aliases, channel.PublishedModels())
	assert.ElementsMatch(t, aliases, GetGroupEnabledModels("default"))
	for _, cached := range []bool{false, true} {
		common.MemoryCacheEnabled = cached
		InitChannelCache()
		for _, alias := range aliases {
			selected, err := GetRandomSatisfiedChannelWithOptions("default", alias, nil, ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: alias, RequiredContextTokens: 128001})
			require.NoError(t, err)
			require.NotNil(t, selected, "alias %s, cache %v", alias, cached)
			assert.Equal(t, channel.Id, selected.Id)
			assert.Equal(t, config.Variants, selected.ModelVariants(alias))
			assert.False(t, ChannelSupportsSelection(selected, ChannelSelectionOptions{Model: alias, RequiredContextTokens: 256001}))
		}
		for _, hidden := range []string{"flash-64k", "flash-128k", "flash-256k", "provider/flash-small"} {
			selected, err := GetRandomSatisfiedChannel("default", hidden, nil, "/v1/chat/completions")
			require.NoError(t, err)
			assert.Nil(t, selected, "hidden backend %s must not become a public ability", hidden)
		}
	}
}

func TestCombinedModelRejectsNestedAliasesAndCycles(t *testing.T) {
	for _, target := range []string{"backend", "first"} {
		t.Run(target, func(t *testing.T) {
			channel := &Channel{}
			channel.SetSetting(dto.ChannelSettings{CombinedModels: map[string]dto.CombinedModel{
				"first":  {Variants: []dto.CombinedModelVariant{{Model: "second"}}},
				"second": {Variants: []dto.CombinedModelVariant{{Model: target}}},
			}})
			require.Error(t, channel.ValidateSettings())
		})
	}
}
