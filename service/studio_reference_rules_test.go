package service

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
)

func TestStudioReferenceKindsActivateConditionalCapsAndWeightedSharedBudget(t *testing.T) {
	model := operation_setting.MediaModel{
		ReferenceImage: true, MaxReferenceImages: 5, AudioReference: true, MaxAudioReferences: 3,
		VideoReference: true, MaxVideoReferences: 10, MaxTotalReferences: 15, ReferenceVideoWeight: 3,
		Constraints: []operation_setting.MediaModelConstraint{{MinAudioReferences: 1, MaxVideoReferences: 4}},
	}
	withoutAudio := ResolveEffectiveStudioModel(model, 0, false, "", "", StudioReferenceCounts{Images: 5})
	withAudio := ResolveEffectiveStudioModel(model, 0, false, "", "", StudioReferenceCounts{Images: 5, Audio: 1})
	assert.Equal(t, 10, withoutAudio.MaxVideoReferences)
	assert.Equal(t, 4, withAudio.MaxVideoReferences)
	assert.True(t, withAudio.ReferenceBudgetAllows(StudioReferenceCounts{Images: 5, Audio: 1, Video: 3}))
	assert.False(t, withAudio.ReferenceBudgetAllows(StudioReferenceCounts{Images: 5, Audio: 1, Video: 4}))
	assert.False(t, withAudio.ReferenceBudgetAllows(StudioReferenceCounts{Images: int(^uint(0) >> 1), Video: int(^uint(0) >> 1)}))
	assert.False(t, withAudio.ReferenceBudgetAllows(StudioReferenceCounts{Audio: -1}))
}
