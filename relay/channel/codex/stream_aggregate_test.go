package codex

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newCodexSSEContext(t *testing.T) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	return c, w
}

func codexCompletedSSE() *http.Response {
	body := strings.Join([]string{
		`data: {"type":"response.output_text.delta","delta":"hi"}`,
		`data: {"type":"response.completed","response":{"id":"resp_1","object":"response","created_at":1700000000,"status":"completed","model":"gpt-5-codex","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi"}]}],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}}`,
		`data: [DONE]`,
	}, "\n") + "\n"
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestDoResponseBuffersResponsesStreamForNonStreamClient(t *testing.T) {
	c, w := newCodexSSEContext(t)
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeCodex,
			UpstreamModelName: "gpt-5-codex",
		},
		RelayMode:   relayconstant.RelayModeResponses,
		RelayFormat: types.RelayFormatOpenAIResponses,
		IsStream:    false,
	}
	info.SetEstimatePromptTokens(5)

	usage, apiErr := (&Adaptor{}).DoResponse(c, codexCompletedSSE(), info)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

	var body map[string]any
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "resp_1", body["id"])
	assert.Equal(t, "response", body["object"])
	assert.Equal(t, "completed", body["status"])
	u := usage.(*dto.Usage)
	assert.Equal(t, 5, u.PromptTokens)
	assert.Equal(t, 2, u.CompletionTokens)
}

func TestDoResponseBuffersChatCompletionStreamForNonStreamClient(t *testing.T) {
	c, w := newCodexSSEContext(t)
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeCodex,
			UpstreamModelName: "gpt-5-codex",
		},
		RelayMode:          relayconstant.RelayModeChatCompletions,
		RelayFormat:        types.RelayFormatOpenAI,
		RequestedModelName: "gpt-5-codex",
		OriginModelName:    "gpt-5-codex",
		IsStream:           false,
	}
	info.SetEstimatePromptTokens(5)

	usage, apiErr := (&Adaptor{}).DoResponse(c, codexCompletedSSE(), info)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

	var body map[string]any
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "chat.completion", body["object"])
	choices, ok := body["choices"].([]any)
	require.True(t, ok)
	require.Len(t, choices, 1)
	choice := choices[0].(map[string]any)
	message := choice["message"].(map[string]any)
	assert.Equal(t, "hi", message["content"])
	_ = json.Valid(w.Body.Bytes())
}

func TestIsEventStreamResponse(t *testing.T) {
	assert.True(t, isEventStreamResponse(&http.Response{Header: http.Header{"Content-Type": []string{"text/event-stream; charset=utf-8"}}}))
	assert.False(t, isEventStreamResponse(&http.Response{Header: http.Header{"Content-Type": []string{"application/json"}}}))
	assert.False(t, isEventStreamResponse(nil))
}
