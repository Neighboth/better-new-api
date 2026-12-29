package model

import (
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// PublishedModels is the shared DB/cache/discovery view of a channel. Hidden
// variants must not leak through the raw Models list or mapping origins.
func (channel *Channel) PublishedModels() []string {
	visible := make(map[string]bool)
	for _, name := range channel.GetModels() {
		visible[strings.TrimSpace(name)] = true
	}
	if channel.ModelMapping != nil && *channel.ModelMapping != "" {
		var mapping map[string]string
		if common.UnmarshalJsonStr(*channel.ModelMapping, &mapping) == nil {
			for name := range mapping {
				visible[strings.TrimSpace(name)] = true
			}
		}
	}
	variants := make(map[string]bool)
	combined := channel.GetSetting().CombinedModels
	for _, config := range combined {
		for _, variant := range config.Variants {
			variants[variant.Model] = variants[variant.Model] || config.ShowVariants
		}
	}
	for name, show := range variants {
		visible[name] = show
	}
	for alias := range combined {
		visible[alias] = true
	}
	names := make([]string, 0, len(visible))
	for name, show := range visible {
		if show && name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// ModelVariants returns the ordered choices for an alias, or the standalone
// model with the strictest configured ceiling when a variant is requested by ID.
func (channel *Channel) ModelVariants(name string) []dto.CombinedModelVariant {
	combined := channel.GetSetting().CombinedModels
	if config, ok := combined[name]; ok {
		return config.Variants
	}
	limit := 0
	for _, config := range combined {
		for _, variant := range config.Variants {
			if variant.Model == name && variant.MaxContextTokens > 0 && (limit == 0 || variant.MaxContextTokens < limit) {
				limit = variant.MaxContextTokens
			}
		}
	}
	return []dto.CombinedModelVariant{{Model: name, MaxContextTokens: limit}}
}

func (channel *Channel) HasVariantContextLimits(name string) bool {
	return slices.ContainsFunc(channel.ModelVariants(name), func(v dto.CombinedModelVariant) bool { return v.MaxContextTokens > 0 })
}
