package openai

import (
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

func newStreamOnlyTestContext(t *testing.T) (*gin.Context, *httptest.ResponseRecorder, *relaycommon.RelayInfo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "upstream-model",
			ChannelSetting: dto.ChannelSettings{
				Capabilities: &dto.ChannelCapabilities{StreamOnly: true},
			},
		},
		RelayFormat:        types.RelayFormatOpenAI,
		RelayMode:          relayconstant.RelayModeChatCompletions,
		OriginModelName:    "requested-model",
		RequestedModelName: "requested-model",
	}
	info.SetEstimatePromptTokens(12)
	return c, w, info
}

func sseResponse(lines ...string) *http.Response {
	body := strings.Join(lines, "\n") + "\n"
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestConvertOpenAIRequestForcesStreamOnlyNonStreamChat(t *testing.T) {
	t.Helper()
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "gpt-4o-mini",
			ChannelSetting: dto.ChannelSettings{
				Capabilities: &dto.ChannelCapabilities{StreamOnly: true},
			},
		},
		RelayMode: relayconstant.RelayModeChatCompletions,
		IsStream:  false,
	}
	adaptor := &Adaptor{}
	converted, err := adaptor.ConvertOpenAIRequest(nil, info, &dto.GeneralOpenAIRequest{
		Model:    "gpt-4o-mini",
		Messages: []dto.Message{{Role: "user", Content: "hi"}},
	})
	require.NoError(t, err)
	request, ok := converted.(*dto.GeneralOpenAIRequest)
	require.True(t, ok)
	require.NotNil(t, request.Stream)
	assert.True(t, *request.Stream)
	assert.True(t, info.UpstreamStreamForced)
}

func TestOaiStreamToNonStreamHandlerAggregatesContentChunks(t *testing.T) {
	c, w, info := newStreamOnlyTestContext(t)
	resp := sseResponse(
		`data: {"id":"chatcmpl-agg","object":"chat.completion.chunk","created":1700000000,"model":"upstream-model","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-agg","object":"chat.completion.chunk","created":1700000000,"model":"upstream-model","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-agg","object":"chat.completion.chunk","created":1700000000,"model":"upstream-model","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: {"id":"chatcmpl-agg","object":"chat.completion.chunk","created":1700000000,"model":"upstream-model","choices":[],"usage":{"prompt_tokens":12,"completion_tokens":2,"total_tokens":14}}`,
		`data: [DONE]`,
	)

	usage, apiErr := OaiStreamToNonStreamHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 12, usage.PromptTokens)
	assert.Equal(t, 2, usage.CompletionTokens)

	var body map[string]any
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "chat.completion", body["object"])
	assert.Equal(t, "requested-model", body["model"])
	choices := body["choices"].([]any)
	require.Len(t, choices, 1)
	choice := choices[0].(map[string]any)
	message := choice["message"].(map[string]any)
	assert.Equal(t, "Hello", message["content"])
	assert.Equal(t, "stop", choice["finish_reason"])
}

func TestOaiStreamToNonStreamHandlerAggregatesToolCalls(t *testing.T) {
	c, w, info := newStreamOnlyTestContext(t)
	resp := sseResponse(
		`data: {"id":"chatcmpl-tools","object":"chat.completion.chunk","created":1700000000,"model":"upstream-model","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"q\":"}}]},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-tools","object":"chat.completion.chunk","created":1700000000,"model":"upstream-model","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"weather\"}"}}]},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-tools","object":"chat.completion.chunk","created":1700000000,"model":"upstream-model","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`,
	)

	_, apiErr := OaiStreamToNonStreamHandler(c, info, resp)
	require.Nil(t, apiErr)

	var body struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Choices, 1)
	assert.Equal(t, "tool_calls", body.Choices[0].FinishReason)
	require.Len(t, body.Choices[0].Message.ToolCalls, 1)
	tc := body.Choices[0].Message.ToolCalls[0]
	assert.Equal(t, "call_1", tc.ID)
	assert.Equal(t, "function", tc.Type)
	assert.Equal(t, "lookup", tc.Function.Name)
	assert.JSONEq(t, `{"q":"weather"}`, tc.Function.Arguments)
}

func TestOaiStreamToNonStreamHandlerRejectsEmptyStream(t *testing.T) {
	c, _, info := newStreamOnlyTestContext(t)
	_, apiErr := OaiStreamToNonStreamHandler(c, info, sseResponse(`data: [DONE]`))
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
}

func TestOaiStreamToNonStreamHandlerInfersUsageWhenMissing(t *testing.T) {
	c, _, info := newStreamOnlyTestContext(t)
	resp := sseResponse(
		`data: {"id":"chatcmpl-nousage","object":"chat.completion.chunk","created":1700000000,"model":"upstream-model","choices":[{"index":0,"delta":{"content":"abc"},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
	)
	usage, apiErr := OaiStreamToNonStreamHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 12, usage.PromptTokens)
	assert.Greater(t, usage.CompletionTokens, 0)
}
