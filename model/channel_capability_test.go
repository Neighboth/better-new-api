package model

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelCapabilitiesValidation(t *testing.T) {
	tests := []struct {
		name    string
		caps    *dto.ChannelCapabilities
		wantErr string
	}{
		{name: "nil capabilities valid", caps: nil},
		{name: "both endpoint mode valid", caps: &dto.ChannelCapabilities{EndpointMode: "both", MaxContextTokens: 128000}},
		{name: "chat only valid", caps: &dto.ChannelCapabilities{EndpointMode: "chat_only"}},
		{name: "responses only valid", caps: &dto.ChannelCapabilities{EndpointMode: "responses_only"}},
		{name: "explicit zero max context valid", caps: &dto.ChannelCapabilities{MaxContextTokens: 0}},
		{name: "unknown endpoint mode rejected", caps: &dto.ChannelCapabilities{EndpointMode: "embedding_only"}, wantErr: "endpoint_mode"},
		{name: "negative max context rejected", caps: &dto.ChannelCapabilities{MaxContextTokens: -1}, wantErr: "max_context_tokens"},
		{name: "max context above ceiling rejected", caps: &dto.ChannelCapabilities{MaxContextTokens: dto.MaxChannelContextTokens + 1}, wantErr: "max_context_tokens"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			channel := &Channel{}
			channel.SetSetting(dto.ChannelSettings{Capabilities: tt.caps})
			err := channel.ValidateSettings()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestChannelSupportsSelectionHonorsCapabilities(t *testing.T) {
	makeChannel := func(channelType int, caps *dto.ChannelCapabilities) *Channel {
		channel := &Channel{Type: channelType}
		channel.SetSetting(dto.ChannelSettings{Capabilities: caps})
		return channel
	}

	tests := []struct {
		name    string
		channel *Channel
		opts    ChannelSelectionOptions
		want    bool
	}{
		{
			name:    "no capabilities allows responses",
			channel: makeChannel(constant.ChannelTypeOpenAI, nil),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/responses", Model: "m"},
			want:    true,
		},
		{
			name:    "chat only allows chat completions",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{EndpointMode: "chat_only"}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m"},
			want:    true,
		},
		{
			name:    "chat only allows playground chat",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{EndpointMode: "chat_only"}),
			opts:    ChannelSelectionOptions{RequestPath: "/pg/chat/completions", Model: "m"},
			want:    true,
		},
		{
			name:    "chat only rejects responses",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{EndpointMode: "chat_only"}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/responses", Model: "m"},
			want:    false,
		},
		{
			name:    "responses only allows responses",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{EndpointMode: "responses_only"}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/responses", Model: "m"},
			want:    true,
		},
		{
			name:    "responses only allows compaction",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{EndpointMode: "responses_only"}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/responses/compact", Model: "m"},
			want:    true,
		},
		{
			name:    "responses only rejects chat completions",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{EndpointMode: "responses_only"}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m"},
			want:    false,
		},
		{
			name:    "agent only rejects regular browser client",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{AgentOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", IsAgentClient: false},
			want:    false,
		},
		{
			name:    "agent only allows agent client",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{AgentOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", IsAgentClient: true},
			want:    true,
		},
		{
			name:    "stream only openai chat can aggregate non stream client",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", StreamRequest: false},
			want:    true,
		},
		{
			name:    "stream only openai rejects non stream responses",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/responses", Model: "m", StreamRequest: false},
			want:    false,
		},
		{
			name:    "stream only anthropic chat can aggregate non stream client",
			channel: makeChannel(constant.ChannelTypeAnthropic, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", StreamRequest: false},
			want:    true,
		},
		{
			name:    "stream only anthropic messages can aggregate non stream client",
			channel: makeChannel(constant.ChannelTypeAnthropic, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/messages", Model: "m", StreamRequest: false},
			want:    true,
		},
		{
			name:    "stream only anthropic rejects non stream embeddings",
			channel: makeChannel(constant.ChannelTypeAnthropic, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/embeddings", Model: "m", StreamRequest: false},
			want:    false,
		},
		{
			name:    "stream only gemini aggregates non stream chat",
			channel: makeChannel(constant.ChannelTypeGemini, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", StreamRequest: false},
			want:    true,
		},
		{
			name:    "stream only gemini aggregates non stream responses",
			channel: makeChannel(constant.ChannelTypeGemini, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/responses", Model: "m", StreamRequest: false},
			want:    true,
		},
		{
			name:    "stream only gemini aggregates non stream native generateContent",
			channel: makeChannel(constant.ChannelTypeGemini, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1beta/models/gemini-2.5-flash:generateContent", Model: "m", StreamRequest: false},
			want:    true,
		},
		{
			name:    "stream only gemini allows streaming native streamGenerateContent",
			channel: makeChannel(constant.ChannelTypeGemini, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1beta/models/gemini-2.5-flash:streamGenerateContent", Model: "m", StreamRequest: true},
			want:    true,
		},
		{
			name:    "stream only gemini rejects native embedContent",
			channel: makeChannel(constant.ChannelTypeGemini, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1beta/models/gemini-2.5-flash:embedContent", Model: "m", StreamRequest: false},
			want:    false,
		},
		{
			name:    "stream only gemini rejects native countTokens",
			channel: makeChannel(constant.ChannelTypeGemini, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1beta/models/gemini-2.5-flash:countTokens", Model: "m", StreamRequest: false},
			want:    false,
		},
		{
			name:    "stream only openai rejects native gemini generateContent",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1beta/models/gemini-2.5-flash:generateContent", Model: "m", StreamRequest: false},
			want:    false,
		},
		{
			name:    "stream only non openai allows streaming chat",
			channel: makeChannel(constant.ChannelTypeAnthropic, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", StreamRequest: true},
			want:    true,
		},
		{
			name:    "stream only rejects non streaming endpoint even for streaming request",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/embeddings", Model: "m", StreamRequest: true},
			want:    false,
		},
		{
			name:    "stream only codex aggregates non stream responses",
			channel: makeChannel(constant.ChannelTypeCodex, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/responses", Model: "gpt-5-codex", StreamRequest: false},
			want:    true,
		},
		{
			name:    "stream only codex aggregates non stream chat completions",
			channel: makeChannel(constant.ChannelTypeCodex, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "gpt-5-codex", StreamRequest: false},
			want:    true,
		},
		{
			name:    "stream only codex rejects non stream embeddings",
			channel: makeChannel(constant.ChannelTypeCodex, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/embeddings", Model: "gpt-5-codex", StreamRequest: false},
			want:    false,
		},
		{
			name:    "stream only codex allows streaming responses",
			channel: makeChannel(constant.ChannelTypeCodex, &dto.ChannelCapabilities{StreamOnly: true}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/responses", Model: "gpt-5-codex", StreamRequest: true},
			want:    true,
		},
		{
			name:    "max context allows equal budget",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{MaxContextTokens: 4096}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", RequiredContextTokens: 4096},
			want:    true,
		},
		{
			name:    "max context rejects larger request",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{MaxContextTokens: 4096}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", RequiredContextTokens: 4097},
			want:    false,
		},
		{
			name:    "unknown context budget skips max context filter",
			channel: makeChannel(constant.ChannelTypeOpenAI, &dto.ChannelCapabilities{MaxContextTokens: 4096}),
			opts:    ChannelSelectionOptions{RequestPath: "/v1/chat/completions", Model: "m", RequiredContextTokens: 0},
			want:    true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ChannelSupportsSelection(tt.channel, tt.opts))
		})
	}
}

func TestChannelSupportsSelectionSub2APIPlaygroundConversion(t *testing.T) {
	channel := &Channel{Type: constant.ChannelTypeSub2API}
	channel.SetSetting(dto.ChannelSettings{Capabilities: &dto.ChannelCapabilities{EndpointMode: "responses_only", StreamOnly: true, AgentOnly: true}})
	opts := ChannelSelectionOptions{RequestPath: "/pg/chat/completions", Model: "m", IsAgentClient: true, AllowChatToResponses: true}
	assert.True(t, ChannelSupportsSelection(channel, opts), "Playground may convert chat to Responses and aggregate the upstream stream")
	opts.IsAgentClient = false
	assert.False(t, ChannelSupportsSelection(channel, opts), "conversion does not bypass the agent requirement")
	opts.IsAgentClient = true
	opts.AllowChatToResponses = false
	assert.False(t, ChannelSupportsSelection(channel, opts), "ordinary chat callers must not use a responses-only channel")
}

func TestIsAgentClientUserAgent(t *testing.T) {
	assert.True(t, IsAgentClientUserAgent("deepseek-harness/0.4.1-alpha.1 (+https://github.com/deepseek-ai/deepseek-harness)"))
	assert.True(t, IsAgentClientUserAgent("codex_cli_rs/0.44.0"))
	assert.True(t, IsAgentClientUserAgent("claude-code/1.2.3"))
	assert.True(t, IsAgentClientUserAgent("opencode/0.10"))
	assert.False(t, IsAgentClientUserAgent("Mozilla/5.0 (Windows NT 10.0; Win64; x64)"))
	assert.False(t, IsAgentClientUserAgent("OpenAI/NodeJS/4.0"))
	assert.False(t, IsAgentClientUserAgent("   "))
}

func TestSDKAgentHeadersEnableAgentOnlyRouting(t *testing.T) {
	request := &http.Request{Header: http.Header{}}
	request.Header.Set("User-Agent", "OpenAI/NodeJS/6")
	assert.False(t, IsAgentRequest(request))
	request.Header.Set("X-Title", "Kilo Code")
	assert.True(t, IsAgentRequest(request))
}
