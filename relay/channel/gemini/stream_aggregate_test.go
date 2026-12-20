package gemini

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newStreamOnlyGeminiContext(t *testing.T, relayMode int, format types.RelayFormat) (*gin.Context, *httptest.ResponseRecorder, *relaycommon.RelayInfo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-2.5-flash:generateContent", nil)
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelBaseUrl:    "https://gemini.example",
			UpstreamModelName: "gemini-2.5-flash",
			ChannelSetting:    dto.ChannelSettings{Capabilities: &dto.ChannelCapabilities{StreamOnly: true}},
		},
		RelayFormat:        format,
		RelayMode:          relayMode,
		OriginModelName:    "gemini-2.5-flash",
		RequestedModelName: "gemini-2.5-flash",
		IsStream:           false,
	}
	info.SetEstimatePromptTokens(9)
	return c, w, info
}

func geminiSSEResponse(lines ...string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(strings.Join(lines, "\n") + "\n")),
	}
}

func geminiStreamFixture() []string {
	return []string{
		`data: {"candidates":[{"index":0,"content":{"role":"model","parts":[{"text":"Hel"}]}}]}`,
		`data: {"candidates":[{"index":0,"content":{"parts":[{"text":"lo"}]}}]}`,
		`data: {"candidates":[{"index":1,"content":{"role":"model","parts":[{"text":"second"}]}}]}`,
		`data: {"candidates":[{"index":0,"content":{"parts":[{"text":" world"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":4,"totalTokenCount":13}}`,
	}
}

func TestGetRequestURLForcesStreamOnlyUpgrade(t *testing.T) {
	tests := []struct {
		name       string
		relayMode  int
		streamOnly bool
		isStream   bool
		wantAction string
		wantForced bool
	}{
		{name: "native generateContent upgraded", relayMode: relayconstant.RelayModeGemini, streamOnly: true, wantAction: "streamGenerateContent?alt=sse", wantForced: true},
		{name: "chat completions upgraded", relayMode: relayconstant.RelayModeChatCompletions, streamOnly: true, wantAction: "streamGenerateContent?alt=sse", wantForced: true},
		{name: "responses upgraded", relayMode: relayconstant.RelayModeResponses, streamOnly: true, wantAction: "streamGenerateContent?alt=sse", wantForced: true},
		{name: "plain channel keeps generateContent", relayMode: relayconstant.RelayModeGemini, wantAction: "generateContent", wantForced: false},
		{name: "stream client keeps stream endpoint", relayMode: relayconstant.RelayModeGemini, streamOnly: true, isStream: true, wantAction: "streamGenerateContent?alt=sse", wantForced: false},
		{name: "audio speech never upgraded", relayMode: relayconstant.RelayModeAudioSpeech, streamOnly: true, wantAction: "generateContent", wantForced: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelBaseUrl:    "https://gemini.example",
					UpstreamModelName: "gemini-2.5-flash",
					ChannelSetting:    dto.ChannelSettings{Capabilities: &dto.ChannelCapabilities{StreamOnly: tt.streamOnly}},
				},
				RelayMode: tt.relayMode,
				IsStream:  tt.isStream,
			}

			url, err := (&Adaptor{}).GetRequestURL(info)

			require.NoError(t, err)
			assert.Equal(t, tt.wantAction, strings.TrimPrefix(url, "https://gemini.example/v1beta/models/gemini-2.5-flash:"))
			assert.Equal(t, tt.wantForced, info.UpstreamStreamForced)
		})
	}
}

func TestGetRequestURLNeverUpgradesEmbeddingOrImageEndpoints(t *testing.T) {
	tests := []struct {
		name           string
		modelName      string
		batchEmbedding bool
		wantSuffix     string
	}{
		{name: "embeddings", modelName: "text-embedding-004", wantSuffix: ":embedContent"},
		{name: "batch embeddings", modelName: "gemini-embedding-001", batchEmbedding: true, wantSuffix: ":batchEmbedContents"},
		{name: "imagen prediction", modelName: "imagen-3.0-generate-002", wantSuffix: ":predict"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelBaseUrl:    "https://gemini.example",
					UpstreamModelName: tt.modelName,
					ChannelSetting:    dto.ChannelSettings{Capabilities: &dto.ChannelCapabilities{StreamOnly: true}},
				},
				RelayMode:              relayconstant.RelayModeGemini,
				IsGeminiBatchEmbedding: tt.batchEmbedding,
			}

			url, err := (&Adaptor{}).GetRequestURL(info)

			require.NoError(t, err)
			assert.True(t, strings.HasSuffix(url, tt.wantSuffix), "url %q must keep %q", url, tt.wantSuffix)
			assert.False(t, info.UpstreamStreamForced)
		})
	}
}

func TestGeminiStreamToNonStreamResponseMergesChunks(t *testing.T) {
	synthetic, apiErr := GeminiStreamToNonStreamResponse(geminiSSEResponse(geminiStreamFixture()...))

	require.Nil(t, apiErr)
	require.NotNil(t, synthetic)
	body, err := io.ReadAll(synthetic.Body)
	require.NoError(t, err)

	var merged dto.GeminiChatResponse
	require.NoError(t, common.Unmarshal(body, &merged))
	require.Len(t, merged.Candidates, 2)

	first := merged.Candidates[0]
	assert.Equal(t, "model", first.Content.Role)
	require.Len(t, first.Content.Parts, 1, "streamed text parts fold back into one part")
	assert.Equal(t, "Hello world", first.Content.Parts[0].Text)
	require.NotNil(t, first.FinishReason)
	assert.Equal(t, "STOP", *first.FinishReason)

	second := merged.Candidates[1]
	require.Len(t, second.Content.Parts, 1)
	assert.Equal(t, "second", second.Content.Parts[0].Text)

	require.True(t, merged.HasUsageMetadata)
	assert.Equal(t, 9, merged.UsageMetadata.PromptTokenCount)
	assert.Equal(t, 4, merged.UsageMetadata.CandidatesTokenCount)
	assert.Equal(t, 13, merged.UsageMetadata.TotalTokenCount)
	assert.Equal(t, "application/json", synthetic.Header.Get("Content-Type"))
}

func TestGeminiStreamToNonStreamResponseRejectsTruncatedStream(t *testing.T) {
	synthetic, apiErr := GeminiStreamToNonStreamResponse(geminiSSEResponse(
		`data: {"candidates":[{"index":0,"content":{"role":"model","parts":[{"text":"partial"}]}}]}`,
	))

	require.NotNil(t, apiErr)
	require.Nil(t, synthetic, "a truncated stream never reaches the client")
}

func TestGeminiStreamToNonStreamResponseRejectsInvalidResponse(t *testing.T) {
	_, apiErr := GeminiStreamToNonStreamResponse(nil)
	require.NotNil(t, apiErr)
}

func TestGeminiStreamToNonStreamResponseKeepsPromptBlock(t *testing.T) {
	synthetic, apiErr := GeminiStreamToNonStreamResponse(geminiSSEResponse(
		`data: {"promptFeedback":{"blockReason":"SAFETY"},"candidates":[]}`,
	))

	require.Nil(t, apiErr)
	require.NotNil(t, synthetic)
	body, err := io.ReadAll(synthetic.Body)
	require.NoError(t, err)

	var merged dto.GeminiChatResponse
	require.NoError(t, common.Unmarshal(body, &merged))
	require.Empty(t, merged.Candidates)
	require.NotNil(t, merged.PromptFeedback)
	require.NotNil(t, merged.PromptFeedback.BlockReason)
	assert.Equal(t, "SAFETY", *merged.PromptFeedback.BlockReason)
}

func TestDoResponseAggregatesForcedStreamForNativeGemini(t *testing.T) {
	c, w, info := newStreamOnlyGeminiContext(t, relayconstant.RelayModeGemini, types.RelayFormatGemini)
	info.UpstreamStreamForced = true

	usage, apiErr := (&Adaptor{}).DoResponse(c, geminiSSEResponse(geminiStreamFixture()...), info)

	require.Nil(t, apiErr)
	require.IsType(t, &dto.Usage{}, usage)
	assert.Contains(t, w.Body.String(), `"text":"Hello world"`)
	assert.Contains(t, w.Body.String(), `"finishReason":"STOP"`)
	assert.Contains(t, w.Body.String(), `"usageMetadata"`)
}

func TestDoResponseAggregatesForcedStreamForChatCompletions(t *testing.T) {
	c, w, info := newStreamOnlyGeminiContext(t, relayconstant.RelayModeChatCompletions, types.RelayFormatOpenAI)
	info.UpstreamStreamForced = true

	usage, apiErr := (&Adaptor{}).DoResponse(c, geminiSSEResponse(geminiStreamFixture()...), info)

	require.Nil(t, apiErr)
	require.IsType(t, &dto.Usage{}, usage)
	assert.Contains(t, w.Body.String(), `"content":"Hello world"`)
	assert.Contains(t, w.Body.String(), `"finish_reason":"stop"`)
}

func TestGeminiStreamToNonStreamResponseKeepsToolCallPartsSeparate(t *testing.T) {
	synthetic, apiErr := GeminiStreamToNonStreamResponse(geminiSSEResponse(
		`data: {"candidates":[{"index":0,"content":{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"q":"x"}}}]}}]}`,
		`data: {"candidates":[{"index":0,"content":{"parts":[{"text":"done"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":2,"totalTokenCount":3}}`,
	))

	require.Nil(t, apiErr)
	require.NotNil(t, synthetic)
	body, err := io.ReadAll(synthetic.Body)
	require.NoError(t, err)

	var merged dto.GeminiChatResponse
	require.NoError(t, common.Unmarshal(body, &merged))
	require.Len(t, merged.Candidates, 1)
	parts := merged.Candidates[0].Content.Parts
	require.Len(t, parts, 2, "tool call parts must never be folded into text")
	require.NotNil(t, parts[0].FunctionCall)
	assert.Equal(t, "lookup", parts[0].FunctionCall.FunctionName)
	assert.Equal(t, "done", parts[1].Text)
}

func TestDoResponseUsesPlainHandlerWhenUpstreamIgnoresForcing(t *testing.T) {
	c, w, info := newStreamOnlyGeminiContext(t, relayconstant.RelayModeGemini, types.RelayFormatGemini)
	info.UpstreamStreamForced = true
	payload := `{"candidates":[{"index":0,"content":{"role":"model","parts":[{"text":"plain"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":2,"candidatesTokenCount":1,"totalTokenCount":3}}`
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(payload)),
	}

	usage, apiErr := (&Adaptor{}).DoResponse(c, resp, info)

	require.Nil(t, apiErr)
	require.IsType(t, &dto.Usage{}, usage)
	assert.Contains(t, w.Body.String(), `"text":"plain"`)
}
