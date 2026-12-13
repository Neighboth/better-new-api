package minimax

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMiniMaxExplicitAspectRatioOverridesSize(t *testing.T) {
	var request dto.ImageRequest
	require.NoError(t, common.Unmarshal([]byte(`{"model":"image-01","prompt":"portrait","size":"1024x1024","aspect_ratio":"9:16"}`), &request))
	assert.Equal(t, "9:16", oaiImage2MiniMaxImageRequest(request).AspectRatio)
}
