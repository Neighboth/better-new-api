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
