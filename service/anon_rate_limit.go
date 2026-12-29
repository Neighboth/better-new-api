package service

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// AnonymousRateLimitContextKey records the original upstream status even when
// channel settings remap the HTTP error code later in the relay pipeline.
const AnonymousRateLimitContextKey = "anonymous_upstream_rate_limited"

// RecordAnonymousChannelRateLimit reports the upstream 429 of this request to
// the caller and keeps the original Retry-After header. It deliberately keeps
// no cross-request channel cooldown: a later request must still reach the
// upstream (and the relay fallback chain must still be able to pick another
// channel/model) instead of receiving a synthetic local 429.
func RecordAnonymousChannelRateLimit(c *gin.Context, channelID int, proxyURL string, resp *http.Response) {
	if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		return
	}
	now := time.Now()
	deadline := FetchRetryDeadline(resp.Header.Get("Retry-After"), now)
	recordProxyDeadline(proxyURL, channelID, deadline)
	if c != nil {
		c.Set(AnonymousRateLimitContextKey, true)
		c.Header("Retry-After", strconv.FormatInt(webRateLimit(deadline, now).Seconds, 10))
	}
}
