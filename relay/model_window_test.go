package relay

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelWindowFinalWireBudget(t *testing.T) {
	for _, tc := range []struct {
		format            types.RelayFormat
		model, body, want string
	}{
		{types.RelayFormatOpenAI, "gpt-5", `{"temperature":0}`, `{"temperature":0,"max_completion_tokens":9}`},
		{types.RelayFormatOpenAI, "chat", `{"n":2,"max_tokens":60}`, `{"n":2,"max_tokens":4}`},
		{types.RelayFormatOpenAI, "chat", `{"max_tokens":0}`, `{"max_tokens":0}`},
		{types.RelayFormatOpenAI, "chat", `{"max_completion_tokens":3}`, `{"max_completion_tokens":3}`},
		{types.RelayFormatClaude, "claude", `{"max_tokens":4096}`, `{"max_tokens":9}`},
		{types.RelayFormatOpenAIResponses, "chat", `{}`, `{"max_output_tokens":9}`},
		{types.RelayFormatGemini, "gemini", `{}`, `{"generationConfig":{"maxOutputTokens":9}}`},
		{types.RelayFormatGemini, "gemini", `{"generation_config":{"candidate_count":2,"max_output_tokens":20}}`, `{"generation_config":{"candidate_count":2,"max_output_tokens":4}}`},
	} {
		info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: tc.model}, WindowOutputBudget: 9}
		info.AppendRequestConversion(tc.format)
		got, err := capWindowOutput(info, []byte(tc.body))
		require.NoError(t, err)
		assert.JSONEq(t, tc.want, string(got))
	}
}
