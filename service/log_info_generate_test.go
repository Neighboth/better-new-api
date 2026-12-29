package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAttachRequestOriginUsesIncomingClientAndHost(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "https://gateway.example.com:8443/v1/chat/completions", nil)
	ctx.Request.RemoteAddr = "203.0.113.42:54321"
	ctx.Request.Host = "gateway.example.com:8443"
	ctx.Set("upstream_domain", "integrate.api.nvidia.com")
	ctx.Set("upstream_remote_ip", "198.51.100.9")

	other := make(map[string]interface{})
	AttachRequestOrigin(ctx, other)

	// A server-side call has no requesting site; the gateway host is not a
	// client domain.
	assert.NotContains(t, other, "request_domain")
	assert.Equal(t, "203.0.113.42", other["request_ip"])
	adminInfo, ok := other["admin_info"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "integrate.api.nvidia.com", adminInfo["upstream_domain"])
	assert.Equal(t, "198.51.100.9", adminInfo["upstream_ip"])
	assert.NotContains(t, other, "upstream_domain")
	assert.NotContains(t, other, "upstream_ip")
}

func TestAttachRequestOriginReportsThirdPartySiteAndCloudflareClientIP(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "https://gateway.example.com/v1/chat/completions", nil)
	ctx.Request.Host = "gateway.example.com"
	// Loopback proxy peer is trusted by default; the real client arrives in
	// CF-Connecting-IP while X-Forwarded-For only carries the edge address.
	ctx.Request.RemoteAddr = "127.0.0.1:4444"
	ctx.Request.Header.Set("CF-Connecting-IP", "203.0.113.77")
	ctx.Request.Header.Set("Referer", "https://customer.example.org/app")

	other := make(map[string]interface{})
	AttachRequestOrigin(ctx, other)

	assert.Equal(t, "customer.example.org", other["request_domain"])
	assert.Equal(t, "203.0.113.77", other["request_ip"])
}

func TestAttachRequestOriginOmitsSameSiteDomain(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "https://gateway.example.com/v1/chat/completions", nil)
	ctx.Request.Host = "gateway.example.com"
	ctx.Request.RemoteAddr = "203.0.113.42:54321"
	ctx.Request.Header.Set("Origin", "https://gateway.example.com")

	other := make(map[string]interface{})
	AttachRequestOrigin(ctx, other)

	assert.NotContains(t, other, "request_domain")
}
