package controller

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelTestCapabilitiesRejectIncompatibleEndpoints(t *testing.T) {
	t.Run("chat only channel rejects responses endpoint test", func(t *testing.T) {
		channel := &model.Channel{Type: constant.ChannelTypeOpenAI}
		channel.SetSetting(dto.ChannelSettings{
			Capabilities: &dto.ChannelCapabilities{EndpointMode: dto.ChannelEndpointModeChatOnly},
		})
		result := testChannelInternal(context.Background(), channel, 1, "gpt-4o", "openai-response", false, "")
		require.Error(t, result.localErr)
		assert.Contains(t, result.localErr.Error(), "capabilities do not allow testing endpoint")
	})

	t.Run("responses only channel rejects chat endpoint test", func(t *testing.T) {
		channel := &model.Channel{Type: constant.ChannelTypeOpenAI}
		channel.SetSetting(dto.ChannelSettings{
			Capabilities: &dto.ChannelCapabilities{EndpointMode: dto.ChannelEndpointModeResponsesOnly},
		})
		result := testChannelInternal(context.Background(), channel, 1, "gpt-4o", "openai", false, "")
		require.Error(t, result.localErr)
		assert.Contains(t, result.localErr.Error(), "capabilities do not allow testing endpoint")
	})

	t.Run("stream only channel rejects non streaming endpoint test", func(t *testing.T) {
		channel := &model.Channel{Type: constant.ChannelTypeOpenAI}
		channel.SetSetting(dto.ChannelSettings{
			Capabilities: &dto.ChannelCapabilities{StreamOnly: true},
		})
		result := testChannelInternal(context.Background(), channel, 1, "text-embedding-3-small", "embeddings", false, "")
		require.Error(t, result.localErr)
		assert.Contains(t, result.localErr.Error(), "capabilities do not allow testing endpoint")
	})
}

func TestNormalizeChannelTestEndpointUsesResponsesEndpointForResponsesOnlyChannel(t *testing.T) {
	channel := &model.Channel{Type: constant.ChannelTypeOpenAI}
	channel.SetSetting(dto.ChannelSettings{
		Capabilities: &dto.ChannelCapabilities{EndpointMode: dto.ChannelEndpointModeResponsesOnly},
	})
	assert.Equal(t, string(constant.EndpointTypeOpenAIResponse), normalizeChannelTestEndpoint(channel, ""))
	assert.Equal(t, string(constant.EndpointTypeAnthropic), normalizeChannelTestEndpoint(channel, string(constant.EndpointTypeAnthropic)))
}

func TestChannelRequiredContextTokensSaturates(t *testing.T) {
	assert.Equal(t, 120, channelRequiredContextTokens(100, &types.TokenCountMeta{MaxTokens: 20}))
	assert.Equal(t, dto.MaxChannelContextTokens, channelRequiredContextTokens(dto.MaxChannelContextTokens, &types.TokenCountMeta{MaxTokens: 1}))
	assert.Equal(t, 0, channelRequiredContextTokens(-5, nil))
}
