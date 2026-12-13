package oauth

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type discordTestHTTP func(*http.Request) (*http.Response, error)

func (f discordTestHTTP) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDiscordOAuthExchangeUsesCanonicalCallbackAndRejectsHTTPFailures(t *testing.T) {
	old, base := http.DefaultTransport, system_setting.ServerAddress
	t.Cleanup(func() { http.DefaultTransport = old; system_setting.ServerAddress = base })
	system_setting.ServerAddress = "https://dashboard.example/"
	status := http.StatusBadRequest
	http.DefaultTransport = discordTestHTTP(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://dashboard.example/oauth/discord", r.FormValue("redirect_uri"))
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"access_token":"fixture"}`))}, nil
	})
	provider := &DiscordProvider{}
	_, err := provider.ExchangeToken(context.Background(), "fixture", nil)
	require.Error(t, err)
	status = http.StatusOK
	token, err := provider.ExchangeToken(context.Background(), "fixture", nil)
	require.NoError(t, err)
	assert.Equal(t, "fixture", token.AccessToken)
}
