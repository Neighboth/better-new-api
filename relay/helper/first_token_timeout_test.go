package helper

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsFirstStreamTokenRecognizesTextThinkingAndToolCalls(t *testing.T) {
	tests := []struct {
		name string
		data string
		want bool
	}{
		{name: "openai content delta", data: `{"choices":[{"delta":{"content":"hello"}}]}`, want: true},
		{name: "openai reasoning content", data: `{"choices":[{"delta":{"reasoning_content":"thinking"}}]}`, want: true},
		{name: "openai reasoning alias", data: `{"choices":[{"delta":{"reasoning":"thinking"}}]}`, want: true},
		{name: "openai thinking alias", data: `{"choices":[{"delta":{"thinking":"thinking"}}]}`, want: true},
		{name: "openai tool call delta", data: `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1"}]}}]}`, want: true},
		{name: "responses reasoning summary delta", data: `{"type":"response.reasoning_summary_text.delta","delta":"step"}`, want: true},
		{name: "claude thinking delta", data: `{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"reason"}}`, want: true},
		{name: "claude text delta", data: `{"type":"content_block_delta","delta":{"type":"text_delta","text":"hi"}}`, want: true},
		{name: "claude tool input json delta", data: `{"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{}"}}`, want: true},
		{name: "gemini thought text", data: `{"candidates":[{"content":{"parts":[{"text":"thinking","thought":true}]}}]}`, want: true},
		{name: "gemini function call", data: `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup"}}]}}]}`, want: true},
		{name: "plain text sse frame", data: `not-json-token`, want: true},
		{name: "openai role only", data: `{"choices":[{"delta":{"role":"assistant","content":""}}]}`, want: false},
		{name: "openai usage only", data: `{"choices":[],"usage":{"prompt_tokens":1}}`, want: false},
		{name: "responses created metadata", data: `{"type":"response.created","response":{"id":"resp_1","status":"in_progress"}}`, want: false},
		{name: "claude message start", data: `{"type":"message_start","message":{"id":"msg_1","content":[]}}`, want: false},
		{name: "gemini empty candidate", data: `{"candidates":[{"content":{"parts":[{"text":""}]}}]}`, want: false},
		{name: "empty", data: ``, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, isFirstStreamToken(tc.data))
		})
	}
}

func withFirstTokenTimeout(t *testing.T, seconds int) {
	t.Helper()
	setting := operation_setting.GetRelayFallbackSetting()
	old := *setting
	setting.FirstTokenTimeoutSeconds = seconds
	t.Cleanup(func() { *setting = old })
}

func TestStreamScannerFirstTokenTimeoutIgnoresMetadataOnlyFrames(t *testing.T) {
	withFirstTokenTimeout(t, 1)
	gin.SetMode(gin.TestMode)
	pr, pw := io.Pipe()
	t.Cleanup(func() {
		_ = pr.Close()
		_ = pw.Close()
	})
	go func() {
		_, _ = io.WriteString(pw, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n")
	}()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}
	done := make(chan struct{})
	go func() {
		StreamScannerHandler(c, &http.Response{Body: pr}, info, func(data string, sr *StreamResult) {})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("scanner did not enforce first token timeout")
	}
	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonTimeout, info.StreamStatus.EndReason)
}

func TestStreamScannerFirstTokenTimeoutStopsOnReasoningToken(t *testing.T) {
	withFirstTokenTimeout(t, 1)
	gin.SetMode(gin.TestMode)
	pr, pw := io.Pipe()
	t.Cleanup(func() {
		_ = pr.Close()
		_ = pw.Close()
	})
	go func() {
		_, _ = io.WriteString(pw, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"step\"}}]}\n")
		time.Sleep(1200 * time.Millisecond)
		_, _ = io.WriteString(pw, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n")
		_, _ = io.WriteString(pw, "data: [DONE]\n")
		_ = pw.Close()
	}()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}
	var received []string
	StreamScannerHandler(c, &http.Response{Body: pr}, info, func(data string, sr *StreamResult) {
		received = append(received, data)
	})
	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	require.Len(t, received, 2)
	assert.True(t, strings.Contains(received[0], "reasoning_content"), fmt.Sprintf("first received chunk: %s", received[0]))
}
