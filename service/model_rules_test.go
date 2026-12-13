package service

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
)

func TestResolveStudioPromptLimitUsesConfiguredDefaultsWhenSelectionIsOmitted(t *testing.T) {
	model := operation_setting.MediaModel{
		DefaultDuration: 5, DefaultQuality: "high", DefaultRatio: "9:16", MaxPromptLength: 100,
		Constraints: []operation_setting.MediaModelConstraint{{Durations: []int{5}, Qualities: []string{"high"}, Ratios: []string{"9:16"}, MaxPromptLength: 3}},
	}
	assert.Equal(t, 3, ResolveEffectiveStudioModel(model, 0, false, "", "").MaxPromptLength)
	assert.Equal(t, 100, ResolveEffectiveStudioModel(model, 10, true, "standard", "1:1").MaxPromptLength)
}

func TestResolveEffectiveStudioModelAppliesCombinedAndConditionalQuotas(t *testing.T) {
	audioEnabled := operation_setting.MediaModel{
		Model:              "video-model",
		ReferenceImage:     true,
		MaxReferenceImages: 5,
		MaxTotalReferences: 15,
		MaxPromptLength:    12000,
		AudioReference:     true,
		MaxAudioReferences: 3,
		VideoReference:     true,
		MaxVideoReferences: 10,
		Constraints: []operation_setting.MediaModelConstraint{{
			Durations:          []int{10},
			MaxTotalReferences: 12,
			MaxPromptLength:    8000,
			MaxAudioReferences: -1,
		}},
	}

	options := ResolveEffectiveStudioModel(audioEnabled, 10, true, "", "")
	assert.Equal(t, 5, options.MaxReferenceImages)
	assert.Equal(t, 10, options.MaxVideoReferences)
	assert.Equal(t, 0, options.MaxAudioReferences)
	assert.Equal(t, 12, options.MaxTotalReferences)
	assert.Equal(t, 8000, options.MaxPromptLength)
	assert.False(t, options.AudioReferencesAllowed)
	assert.True(t, options.VideoReferencesAllowed)
}

func TestResolveEffectiveStudioModelKeepsIndependentCapsOutsideMatchingRules(t *testing.T) {
	model := operation_setting.MediaModel{
		ReferenceImage:     true,
		MaxReferenceImages: 5,
		MaxTotalReferences: 18,
		AudioReference:     true,
		MaxAudioReferences: 3,
		VideoReference:     true,
		MaxVideoReferences: 10,
		Constraints: []operation_setting.MediaModelConstraint{{
			Durations:          []int{10},
			MaxTotalReferences: 12,
		}},
	}

	options := ResolveEffectiveStudioModel(model, 5, true, "", "")
	assert.Equal(t, 5, options.MaxReferenceImages)
	assert.Equal(t, 3, options.MaxAudioReferences)
	assert.Equal(t, 10, options.MaxVideoReferences)
	assert.Equal(t, 18, options.MaxTotalReferences)
	assert.Equal(t, DefaultStudioPromptMaxLength, options.MaxPromptLength)
}
