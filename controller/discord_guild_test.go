package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type discordGuildTransport func(*http.Request) (*http.Response, error)

func (f discordGuildTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDiscordResourcePermissionContract(t *testing.T) {
	common.OptionMapRWMutex.Lock()
	previous := common.OptionMap
	common.OptionMap = map[string]string{"discord_bot.token": "fixture-token"}
	common.OptionMapRWMutex.Unlock()
	transport := http.DefaultTransport
	t.Cleanup(func() {
		http.DefaultTransport = transport
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previous
		common.OptionMapRWMutex.Unlock()
	})
	http.DefaultTransport = discordGuildTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "discord.com", r.URL.Host)
		return &http.Response{StatusCode: http.StatusForbidden, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":50001}`)), Request: r}, nil
	})
	for _, handler := range []gin.HandlerFunc{GetDiscordBotChannels, GetDiscordBotRoles} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("GET", "/?guild_id=123456789012345678", nil)
		handler(c)
		var body struct {
			Success bool   `json:"success"`
			Code    string `json:"code"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &body))
		assert.False(t, body.Success)
		assert.Equal(t, "DISCORD_PERMISSION_DENIED", body.Code)
		assert.NotContains(t, recorder.Body.String(), "fixture-token")
	}
}
