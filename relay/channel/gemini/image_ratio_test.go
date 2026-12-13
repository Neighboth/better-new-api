package gemini

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImagenExplicitAspectRatioOverridesSize(t *testing.T) {
	var request dto.ImageRequest
	require.NoError(t, common.Unmarshal([]byte(`{"model":"imagen-3.0-generate-002","prompt":"portrait","size":"1024x1024","aspect_ratio":"9:16"}`), &request))
	converted, err := (&Adaptor{}).ConvertImageRequest(nil, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: request.Model}}, request)
	require.NoError(t, err)
	image, ok := converted.(dto.GeminiImageRequest)
	require.True(t, ok)
	assert.Equal(t, "9:16", image.Parameters.AspectRatio)
}
