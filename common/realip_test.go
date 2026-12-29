package common

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func withTrustedProxiesEnv(t *testing.T, value string) {
	t.Helper()
	previous := trustedProxyEnv
	trustedProxyEnv = func() string { return value }
	trustedProxyCached = nil
	t.Cleanup(func() {
		trustedProxyEnv = previous
		trustedProxyCached = nil
	})
}

func requestContext(remoteAddr string, headers map[string]string) *gin.Context {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("POST", "https://gateway.example.com/v1/chat/completions", nil)
	ctx.Request.Host = "gateway.example.com"
	ctx.Request.RemoteAddr = remoteAddr
	for key, value := range headers {
		ctx.Request.Header.Set(key, value)
	}
	return ctx
}

func TestRealClientIPIgnoresForwardedHeadersFromPublicPeer(t *testing.T) {
	withTrustedProxiesEnv(t, "")
	ctx := requestContext("203.0.113.5:1234", map[string]string{
		"X-Forwarded-For": "10.0.0.9",
		"CF-Connecting-IP": "10.0.0.10",
		"X-Real-IP":       "10.0.0.11",
	})
	assert.Equal(t, "203.0.113.5", RealClientIP(ctx))
}

func TestRealClientIPWalksForwardedChainFromRightToLeft(t *testing.T) {
	withTrustedProxiesEnv(t, "127.0.0.1,10.0.0.0/8,173.245.48.0/20")
	ctx := requestContext("10.0.0.2:443", map[string]string{
		"X-Forwarded-For": "198.51.100.200, 203.0.113.9, 173.245.48.10",
	})
	assert.Equal(t, "203.0.113.9", RealClientIP(ctx))
}

func TestRealClientIPPrefersCloudflareConnectingIPDirectFromEdge(t *testing.T) {
	withTrustedProxiesEnv(t, "173.245.48.0/20,104.16.0.0/13")
	ctx := requestContext("173.245.48.10:443", map[string]string{
		"X-Forwarded-For":  "173.245.48.10",
		"CF-Connecting-IP": "203.0.113.77",
	})
	assert.Equal(t, "203.0.113.77", RealClientIP(ctx))
}

func TestRealClientIPReplacesCloudflareEdgeInForwardedChain(t *testing.T) {
	withTrustedProxiesEnv(t, "127.0.0.1,173.245.48.0/20")
	ctx := requestContext("127.0.0.1:8080", map[string]string{
		"X-Forwarded-For":  "173.245.48.10",
		"CF-Connecting-IP": "203.0.113.77",
	})
	assert.Equal(t, "203.0.113.77", RealClientIP(ctx))
}

func TestRealClientIPNoneTrustsNoProxy(t *testing.T) {
	withTrustedProxiesEnv(t, "none")
	ctx := requestContext("127.0.0.1:8080", map[string]string{
		"X-Forwarded-For":  "203.0.113.77",
		"CF-Connecting-IP": "203.0.113.78",
	})
	assert.Equal(t, "127.0.0.1", RealClientIP(ctx))
}

func TestClientSiteDomainReportsOnlyThirdPartySites(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{name: "no headers", headers: nil, want: ""},
		{name: "same origin", headers: map[string]string{"Origin": "https://gateway.example.com"}, want: ""},
		{name: "same host referer", headers: map[string]string{"Referer": "https://gateway.example.com/playground"}, want: ""},
		{name: "same site fetch metadata", headers: map[string]string{
			"Origin":          "https://other.example.org",
			"Sec-Fetch-Site":  "same-origin",
		}, want: ""},
		{name: "third party origin", headers: map[string]string{"Origin": "https://customer.example.org"}, want: "customer.example.org"},
		{name: "third party referer", headers: map[string]string{"Referer": "https://customer.example.org/docs/page?x=1"}, want: "customer.example.org"},
		{name: "null origin falls back to referer", headers: map[string]string{
			"Origin":  "null",
			"Referer": "https://customer.example.org/page",
		}, want: "customer.example.org"},
		{name: "malformed origin ignored", headers: map[string]string{"Origin": "javascript:alert(1)"}, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := requestContext("203.0.113.5:1234", tc.headers)
			assert.Equal(t, tc.want, ClientSiteDomain(ctx))
		})
	}
}
