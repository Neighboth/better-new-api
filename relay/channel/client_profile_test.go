package channel

import (
	"net/http"
	"net/http/httptest"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyClientProfileResolvesCustomHeadersAndPlaceholders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("X-Trace-Id", "trace-123")

	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ApiKey: "sk-channel",
			ChannelSetting: dto.ChannelSettings{
				ClientProfile: "codex-windows-v0.55.0",
				ClientHeaders: map[string]string{
					"User-Agent": "My Custom Agent/1.0",
					"X-Trace":    "{client_header:X-Trace-Id}",
					"X-Key-Tag":  "prefix-{api_key}",
					"X-Missing":  "{client_header:X-Absent}",
				},
			},
		},
	}

	header := http.Header{}
	header.Set("User-Agent", "go-test-agent")
	require.NoError(t, applyClientProfile(c, info, header))

	assert.Equal(t, "My Custom Agent/1.0", header.Get("User-Agent"))
	assert.Equal(t, "trace-123", header.Get("X-Trace"))
	assert.Equal(t, "prefix-sk-channel", header.Get("X-Key-Tag"))
	assert.Empty(t, header.Get("X-Missing"))
}

func TestApplyClientProfileUsesPresetWhenNoCustomOverride(t *testing.T) {
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelSetting: dto.ChannelSettings{ClientProfile: "claude-code-v2.0.30"},
		},
	}
	header := http.Header{}
	header.Set("User-Agent", "go-test-agent")
	require.NoError(t, applyClientProfile(nil, info, header))
	assert.Contains(t, header.Get("User-Agent"), "claude-cli/2.0.30")
}

func TestApplyClientProfileKeepsHeaderOverrideHighestPriority(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelSetting: dto.ChannelSettings{
				ClientProfile: "cursor-windows-v2.1.0",
				ClientHeaders: map[string]string{"User-Agent": "Custom/1.0"},
			},
			HeadersOverride: map[string]interface{}{
				"User-Agent": "Override/2.0",
			},
		},
	}
	req := httptest.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", nil)
	require.NoError(t, applyClientProfile(c, info, req.Header))
	override, err := processHeaderOverride(info, c)
	require.NoError(t, err)
	applyHeaderOverrideToRequest(req, override)
	assert.Equal(t, "Override/2.0", req.Header.Get("User-Agent"))
}

func TestApplyClientProfileSkipsWhenUnconfigured(t *testing.T) {
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}
	header := http.Header{}
	header.Set("User-Agent", "go-test-agent")
	require.NoError(t, applyClientProfile(nil, info, header))
	assert.Equal(t, "go-test-agent", header.Get("User-Agent"))
}

func TestGenuineAgentHeadersSurviveProfilesWithoutForwardingCredentials(t *testing.T) {
	for _, profiles := range [][]string{nil, {"codex-windows-v0.55.0", "claude-code-v2.0.30"}} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		c.Request.Header = http.Header{
			"User-Agent": {"codex_cli_rs/1.2.3 (Windows 11.0; x86_64)"},
			"Originator": {"codex_cli_rs"}, "Version": {"1.2.3"},
			"Session_id": {"test-session"}, "Openai-Beta": {"responses=experimental"},
			"Session-Id": {"captured-session"}, "Thread-Id": {"captured-thread"},
			"X-Opencode-Session-Id": {"captured-opencode"}, "X-Session-Affinity": {"captured-affinity"},
			"X-Codex-Turn-Metadata":                  {`{"request_kind":"turn"}`},
			"X-Openai-Internal-Codex-Responses-Lite": {"true"}, "Accept": {"text/event-stream"},
			"X-Goog-Api-Client": {"google-genai-sdk/1.30.0 gl-node/v22.24.0"},
			"X-Stainless-Lang":  {"rust"}, "Authorization": {"Bearer user-secret"},
			"Cookie": {"session=private"}, "X-Api-Key": {"user-key"},
		}
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ClientProfiles: profiles}}}
		header := http.Header{"Authorization": {"Bearer channel-key"}}
		require.NoError(t, applyClientProfile(c, info, header))
		assert.Equal(t, c.Request.UserAgent(), header.Get("User-Agent"))
		assert.Equal(t, "codex_cli_rs", header.Get("Originator"))
		assert.Equal(t, "test-session", header.Get("Session_id"))
		assert.Equal(t, "captured-session", header.Get("Session-Id"))
		assert.Equal(t, "captured-thread", header.Get("Thread-Id"))
		assert.Equal(t, "captured-opencode", header.Get("X-Opencode-Session-Id"))
		assert.Equal(t, "captured-affinity", header.Get("X-Session-Affinity"))
		assert.Equal(t, `{"request_kind":"turn"}`, header.Get("X-Codex-Turn-Metadata"))
		assert.Equal(t, "true", header.Get("X-OpenAI-Internal-Codex-Responses-Lite"))
		assert.Equal(t, "text/event-stream", header.Get("Accept"))
		assert.Equal(t, "responses=experimental", header.Get("OpenAI-Beta"))
		assert.Equal(t, "rust", header.Get("X-Stainless-Lang"))
		assert.Equal(t, "google-genai-sdk/1.30.0 gl-node/v22.24.0", header.Get("X-Goog-Api-Client"))
		assert.Equal(t, "Bearer channel-key", header.Get("Authorization"))
		assert.Empty(t, header.Get("Cookie"))
		assert.Empty(t, header.Get("X-Api-Key"))
	}
}
