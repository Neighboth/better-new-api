package claude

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

func newStreamOnlyClaudeContext(t *testing.T, format types.RelayFormat) (*gin.Context, *httptest.ResponseRecorder, *relaycommon.RelayInfo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeAnthropic,
			UpstreamModelName: "claude-sonnet-4-5",
			ChannelSetting: dto.ChannelSettings{
				Capabilities: &dto.ChannelCapabilities{StreamOnly: true},
			},
		},
		RelayFormat:        format,
		RelayMode:          relayconstant.RelayModeChatCompletions,
		OriginModelName:    "requested-model",
		RequestedModelName: "requested-model",
	}
	info.SetEstimatePromptTokens(12)
	return c, w, info
}

func claudeSSEResponse(lines ...string) *http.Response {
	body := strings.Join(lines, "\n") + "\n"
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func claudeStreamFixture() []string {
	return []string{
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[],"usage":{"input_tokens":25,"output_tokens":1}}}`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}`,
		`data: {"type":"content_block_stop","index":0}`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"lookup","input":{}}}`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"q\":"}}`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"weather\"}"}}`,
		`data: {"type":"content_block_stop","index":1}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":17}}`,
		`data: {"type":"message_stop"}`,
	}
}

func TestConvertClaudeRequestForcesStreamOnlyNonStreamChat(t *testing.T) {
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeAnthropic,
			UpstreamModelName: "claude-sonnet-4-5",
			ChannelSetting: dto.ChannelSettings{
				Capabilities: &dto.ChannelCapabilities{StreamOnly: true},
			},
		},
		RelayMode: relayconstant.RelayModeChatCompletions,
		IsStream:  false,
	}
	adaptor := &Adaptor{}
	converted, err := adaptor.ConvertClaudeRequest(nil, info, &dto.ClaudeRequest{
		Model:    "claude-sonnet-4-5",
		Messages: []dto.ClaudeMessage{{Role: "user", Content: "hi"}},
	})
	require.NoError(t, err)
	request, ok := converted.(*dto.ClaudeRequest)
	require.True(t, ok)
	require.NotNil(t, request.Stream)
	assert.True(t, *request.Stream)
	assert.True(t, info.UpstreamStreamForced)
}

func TestConvertClaudeRequestKeepsNonStreamUpstreamWhenChannelStreams(t *testing.T) {
	adaptor := &Adaptor{}

	streamClient := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeAnthropic,
			ChannelSetting: dto.ChannelSettings{
				Capabilities: &dto.ChannelCapabilities{StreamOnly: true},
			},
		},
		IsStream: true,
	}
	converted, err := adaptor.ConvertClaudeRequest(nil, streamClient, &dto.ClaudeRequest{Model: "claude-sonnet-4-5"})
	require.NoError(t, err)
	request := converted.(*dto.ClaudeRequest)
	assert.Nil(t, request.Stream)
	assert.False(t, streamClient.UpstreamStreamForced)

	plainChannel := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeAnthropic},
		IsStream:    false,
	}
	converted, err = adaptor.ConvertClaudeRequest(nil, plainChannel, &dto.ClaudeRequest{Model: "claude-sonnet-4-5"})
	require.NoError(t, err)
	assert.Nil(t, converted.(*dto.ClaudeRequest).Stream)
	assert.False(t, plainChannel.UpstreamStreamForced)
}

func TestClaudeStreamToNonStreamHandlerAggregatesMessage(t *testing.T) {
	c, w, info := newStreamOnlyClaudeContext(t, types.RelayFormatClaude)

	usage, apiErr := ClaudeStreamToNonStreamHandler(c, claudeSSEResponse(claudeStreamFixture()...), info)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 25, usage.PromptTokens)
	assert.Equal(t, 17, usage.CompletionTokens)
	assert.Equal(t, 42, usage.TotalTokens)

	var body struct {
		Id         string `json:"id"`
		Type       string `json:"type"`
		Role       string `json:"role"`
		Model      string `json:"model"`
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type  string `json:"type"`
			Text  string `json:"text"`
			Id    string `json:"id"`
			Name  string `json:"name"`
			Input any    `json:"input"`
		} `json:"content"`
		Usage dto.ClaudeUsage `json:"usage"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "msg_1", body.Id)
	assert.Equal(t, "message", body.Type)
	assert.Equal(t, "assistant", body.Role)
	assert.Equal(t, "requested-model", body.Model)
	assert.Equal(t, "tool_use", body.StopReason)
	require.Len(t, body.Content, 2)
	assert.Equal(t, "text", body.Content[0].Type)
	assert.Equal(t, "Hello world", body.Content[0].Text)
	assert.Equal(t, "tool_use", body.Content[1].Type)
	assert.Equal(t, "toolu_1", body.Content[1].Id)
	assert.Equal(t, "lookup", body.Content[1].Name)
	assert.Equal(t, map[string]any{"q": "weather"}, body.Content[1].Input)
	assert.Equal(t, 25, body.Usage.InputTokens)
	assert.Equal(t, 17, body.Usage.OutputTokens)
}

func TestClaudeStreamToNonStreamHandlerConvertsToOpenAIFormat(t *testing.T) {
	c, w, info := newStreamOnlyClaudeContext(t, types.RelayFormatOpenAI)

	_, apiErr := ClaudeStreamToNonStreamHandler(c, claudeSSEResponse(claudeStreamFixture()...), info)
	require.Nil(t, apiErr)

	var body struct {
		Object  string `json:"object"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "chat.completion", body.Object)
	assert.Equal(t, "requested-model", body.Model)
	require.Len(t, body.Choices, 1)
	assert.Equal(t, "assistant", body.Choices[0].Message.Role)
	assert.Equal(t, "Hello world", body.Choices[0].Message.Content)
}

func TestClaudeStreamToNonStreamHandlerRejectsIncompleteStream(t *testing.T) {
	c, w, info := newStreamOnlyClaudeContext(t, types.RelayFormatClaude)
	_, apiErr := ClaudeStreamToNonStreamHandler(c, claudeSSEResponse(
		`data: {"type":"message_start","message":{"id":"msg_cut","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[],"usage":{"input_tokens":25,"output_tokens":1}}}`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}`,
	), info)
	require.NotNil(t, apiErr)
	assert.Zero(t, w.Body.Len(), "an incomplete stream never reaches the client")
}

func TestClaudeStreamToNonStreamHandlerSurfacesUpstreamError(t *testing.T) {
	c, w, info := newStreamOnlyClaudeContext(t, types.RelayFormatClaude)
	_, apiErr := ClaudeStreamToNonStreamHandler(c, claudeSSEResponse(
		`data: {"type":"error","error":{"type":"overloaded_error","message":"try again later"}}`,
	), info)
	require.NotNil(t, apiErr)
	assert.Zero(t, w.Body.Len())
}

func TestDoResponseAggregatesForcedStreamForNonStreamClient(t *testing.T) {
	c, w, info := newStreamOnlyClaudeContext(t, types.RelayFormatClaude)
	info.IsStream = false
	info.UpstreamStreamForced = true

	adaptor := &Adaptor{}
	usage, apiErr := adaptor.DoResponse(c, claudeSSEResponse(claudeStreamFixture()...), info)
	require.Nil(t, apiErr)
	require.IsType(t, &dto.Usage{}, usage)
	assert.Equal(t, 17, usage.(*dto.Usage).CompletionTokens)
	assert.Contains(t, w.Body.String(), `"stop_reason":"tool_use"`)
}

func TestDoResponseUsesPlainHandlerWhenUpstreamIgnoresStream(t *testing.T) {
	c, w, info := newStreamOnlyClaudeContext(t, types.RelayFormatClaude)
	info.IsStream = false
	info.UpstreamStreamForced = true
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body: io.NopCloser(strings.NewReader(
			`{"id":"msg_json","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"plain"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`,
		)),
	}

	adaptor := &Adaptor{}
	usage, apiErr := adaptor.DoResponse(c, resp, info)
	require.Nil(t, apiErr)
	require.IsType(t, &dto.Usage{}, usage)
	assert.Equal(t, 2, usage.(*dto.Usage).CompletionTokens)
	assert.Contains(t, w.Body.String(), `"text":"plain"`)
}
