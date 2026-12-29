package dto

import (
	"fmt"
	"strings"
	"unicode"
)

type CombinedModel struct {
	ShowVariants bool                   `json:"show_variants,omitempty"`
	Variants     []CombinedModelVariant `json:"variants"`
}

type CombinedModelVariant struct {
	Model            string `json:"model"`
	MaxContextTokens int    `json:"max_context_tokens,omitempty"`
}

// ValidateCombinedModels bounds work per request and rejects ambiguous/nested
// aliases. Variant names may still use the channel's ordinary model mapping.
func (s *ChannelSettings) ValidateCombinedModels() error {
	if s == nil {
		return nil
	}
	if len(s.CombinedModels) > 64 {
		return fmt.Errorf("combined_models supports at most 64 aliases")
	}
	for alias, config := range s.CombinedModels {
		if !validCombinedModelID(alias) {
			return fmt.Errorf("invalid combined_models alias: %q", alias)
		}
		if len(config.Variants) == 0 || len(config.Variants) > 16 {
			return fmt.Errorf("combined_models %q requires 1 to 16 variants", alias)
		}
		seen := make(map[string]bool, len(config.Variants))
		for _, variant := range config.Variants {
			if !validCombinedModelID(variant.Model) || seen[variant.Model] {
				return fmt.Errorf("invalid or duplicate combined_models variant: %q", variant.Model)
			}
			if _, nested := s.CombinedModels[variant.Model]; nested {
				return fmt.Errorf("combined_models variant may not reference an alias: %q", variant.Model)
			}
			if variant.MaxContextTokens < 0 || variant.MaxContextTokens > MaxChannelContextTokens {
				return fmt.Errorf("invalid combined_models max_context_tokens for %q", variant.Model)
			}
			seen[variant.Model] = true
		}
	}
	return nil
}

func validCombinedModelID(name string) bool {
	return name != "" && len(name) <= 255 && !strings.Contains(name, ",") &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}
