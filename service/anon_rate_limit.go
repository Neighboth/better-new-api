package service

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

// AnonymousRateLimitContextKey records the original upstream status even when
// channel settings remap the HTTP error code later in the relay pipeline.
const AnonymousRateLimitContextKey = "anonymous_upstream_rate_limited"

var anonymousRateLimits sync.Map // channel ID -> cooldown deadline

func extendCooldown(store *sync.Map, key any, deadline time.Time) time.Time {
	for {
		previous, loaded := store.LoadOrStore(key, deadline)
		if !loaded || !previous.(time.Time).Before(deadline) {
			return previous.(time.Time)
		}
		if store.CompareAndSwap(key, previous, deadline) {
			return deadline
		}
	}
}

// RecordAnonymousChannelRateLimit retains the upstream response and prevents
// subsequent requests from switching exits while this channel is cooling down.
func RecordAnonymousChannelRateLimit(c *gin.Context, channelID int, proxyURL string, resp *http.Response) {
	if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		return
	}
	now := time.Now()
	deadline := FetchRetryDeadline(resp.Header.Get("Retry-After"), now)
	if channelID > 0 {
		deadline = extendCooldown(&anonymousRateLimits, channelID, deadline)
	}
	recordProxyDeadline(proxyURL, channelID, deadline)
	if c != nil {
		c.Set(AnonymousRateLimitContextKey, true)
		c.Header("Retry-After", strconv.FormatInt(webRateLimit(deadline, now).Seconds, 10))
	}
}

// AnonymousChannelCooldownResponse returns a local 429 before any proxy or
// tunnel is selected. No network call or identity change is made during cooldown.
func AnonymousChannelCooldownResponse(c *gin.Context, channelID int) *http.Response {
	value, ok := anonymousRateLimits.Load(channelID)
	if !ok {
		return nil
	}
	now := time.Now()
	if !value.(time.Time).After(now) {
		if anonymousRateLimits.CompareAndDelete(channelID, value) {
			return nil
		}
		return AnonymousChannelCooldownResponse(c, channelID)
	}
	if c != nil {
		c.Set(AnonymousRateLimitContextKey, true)
	}
	return RateLimitResponse(c, webRateLimit(value.(time.Time), now).Seconds)
}

func RateLimitResponse(c *gin.Context, seconds int64, reason ...string) *http.Response {
	retryAfter := strconv.FormatInt(seconds, 10)
	if c != nil {
		c.Header("Retry-After", retryAfter)
	}
	message := "Upstream rate limit cooldown is active"
	if len(reason) > 0 && strings.TrimSpace(reason[0]) != "" {
		// The fallback chain keeps the provider's real error instead of only
		// the local cooldown notice.
		message += " (last upstream error: " + strings.TrimSpace(reason[0]) + ")"
	}
	payload, _ := common.Marshal(map[string]any{
		"error": map[string]any{
			"message": message,
			"type":    "rate_limit_error",
			"code":    "rate_limit_exceeded",
		},
	})
	return &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header:     http.Header{"Retry-After": {retryAfter}, "Content-Type": {"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(payload)),
	}
}
