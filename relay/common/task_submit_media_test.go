package common

import (
	"testing"

	rootcommon "github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaskSubmitPreservesStudioSourceAndFrames(t *testing.T) {
	var req TaskSubmitReq
	require.NoError(t, rootcommon.Unmarshal([]byte(`{"model":"video-edit","image_url":"https://media.example/source.mp4","start_frame":"https://media.example/start.png","end_frame":"https://media.example/end.png","reference_images":["https://media.example/ref.png"]}`), &req))
	assert.Equal(t, "https://media.example/source.mp4", req.InputReference)
	assert.Equal(t, "https://media.example/start.png", req.Metadata["start_frame"])
	assert.Equal(t, "https://media.example/end.png", req.Metadata["end_frame"])
	assert.Equal(t, []string{"https://media.example/ref.png"}, req.Metadata["reference_images"])
}

func TestTaskSubmitCanonicalSourceWinsOverLegacyAlias(t *testing.T) {
	var req TaskSubmitReq
	require.NoError(t, rootcommon.Unmarshal([]byte(`{"input_reference":"canonical.mp4","image_url":"legacy.mp4","start_frame":"legacy.png","metadata":{"start_frame":"canonical.png"}}`), &req))
	assert.Equal(t, "canonical.mp4", req.InputReference)
	assert.Equal(t, "canonical.png", req.Metadata["start_frame"])
}
