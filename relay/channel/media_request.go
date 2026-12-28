package channel

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const ProviderRateLimited = "provider_rate_limited"

// The name comes from the authenticated token, not a request header.
func DiscordRelay(c *gin.Context) bool {
	name := c.GetString("token_name")
	return name == "discord-bot" || strings.HasPrefix(name, "discord-bot:")
}

// DiscordRelayMayFallBack reports whether a Discord-linked request can safely
// try another channel of the same model. A 429 or 503 capacity rejection
// happens before any paid submission was accepted, and the authenticated
// billing identity stays identical across channels. Ambiguous transport
// failures (for example a cancel after sending the payload) must never replay
// a submission through a different provider.
func DiscordRelayMayFallBack(c *gin.Context, statusCode int) bool {
	if !DiscordRelay(c) {
		return false
	}
	return statusCode == http.StatusTooManyRequests || statusCode == http.StatusServiceUnavailable
}

// Record the original status before a converter or channel can remap it.
func DoMediaRequest(c *gin.Context, client *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := service.DoProviderRequest(client, req)
	var limited *service.WebRateLimitError
	if c != nil && errors.As(err, &limited) {
		c.Set(ProviderRateLimited, true)
		c.Header("Retry-After", strconv.FormatInt(limited.Seconds, 10))
	}
	return resp, err
}
