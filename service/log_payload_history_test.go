package service

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogPayloadPreviewKeepsEverySuppliedAgenticTurn(t *testing.T) {
	t.Chdir(t.TempDir())
	before := model.DB
	model.DB = nil
	t.Cleanup(func() { model.DB = before })
	messages := []map[string]any{{"role": "system", "content": "client instruction"}}
	for i := 0; i < 12; i++ {
		messages = append(messages, map[string]any{"role": "user", "content": fmt.Sprintf("turn-%d", i)})
	}
	messages = append(messages,
		map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": "call-a", "function": map[string]any{"name": "lookup", "arguments": `{"query":"a"}`}}}},
		map[string]any{"role": "tool", "tool_call_id": "call-a", "content": "lookup result"},
		map[string]any{"role": "user", "content": strings.Repeat("long history ", 24000)},
	)
	body, err := common.Marshal(map[string]any{"messages": messages})
	require.NoError(t, err)
	SaveRelayLogPayload("full-history", "fixture", body, []byte(`{"choices":[{"message":{"content":"final answer"}}]}`), 200)
	payload, err := LoadRelayLogPayload("full-history")
	require.NoError(t, err)
	require.Len(t, payload.Messages, len(messages))
	_, preview, _, _, _, _ := BuildLogPayloadPreview(payload)
	require.Len(t, preview, len(messages), "preview must not silently remove middle turns")
	assert.Contains(t, preview[13].Content, "lookup")
	assert.Equal(t, "lookup result", preview[14].Content)
	assert.Contains(t, string(payload.RawRequest), "call-a")
}

func TestLogPayloadExcludesCredentialsFromEveryPersistedRepresentation(t *testing.T) {
	t.Chdir(t.TempDir())
	before := model.DB
	model.DB = nil
	t.Cleanup(func() { model.DB = before })
	body := []byte(`{"messages":[{"role":"user","content":"Bearer secret-bearer-value"},{"role":"assistant","tool_calls":[{"function":{"name":"lookup","arguments":"{\"api_key\":\"secret-tool-key\",\"query\":\"safe\"}"}}]}],"Authorization":"secret-header-value","metadata":{"access_token":"secret-access-value","nested":{"password":"secret-password-value"}},"image_url":"https://media.example/image.png?token=secret-query-value"}`)
	SaveRelayLogPayload("safe-history", "fixture", body, []byte(`{"output_text":"Bearer secret-response-value"}`), 200)
	raw, err := os.ReadFile(ResolveLogPayloadFilePath("safe-history"))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "secret-")
	assert.Contains(t, string(raw), "safe")
	payload, err := LoadRelayLogPayload("safe-history")
	require.NoError(t, err)
	assert.NotContains(t, FormatLogPayloadAsText(payload), "secret-")
}
