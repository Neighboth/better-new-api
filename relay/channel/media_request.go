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

// The name comes from the authenticated token, not a request header. For
// these keys do not replay paid submissions under a different identity.
func DiscordRelay(c *gin.Context) bool {
	name := c.GetString("token_name")
	return name == "discord-bot" || strings.HasPrefix(name, "discord-bot:")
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
