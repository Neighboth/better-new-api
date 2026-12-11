package service

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// AnonymousRateLimitContextKey records the original upstream status even when
// channel settings remap the HTTP error code later in the relay pipeline.
const AnonymousRateLimitContextKey = "anonymous_upstream_rate_limited"

var anonymousRateLimits sync.Map // channel ID -> cooldown deadline

// retryAfterCooldown accepts both HTTP Retry-After forms without overflowing.
// Cooldown state is bounded to one day; absent/invalid values use one minute.
func retryAfterCooldown(value string, now time.Time) time.Duration {
	const maximum = 24 * time.Hour
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Minute
	}
	digits := true
	for _, r := range value {
		if r < '0' || r > '9' {
			digits = false
			break
		}
	}
	if digits {
		seconds, err := strconv.ParseUint(value, 10, 64)
		if err != nil || seconds > uint64(maximum/time.Second) {
			return maximum
		}
		if seconds == 0 {
			return time.Second
		}
		return time.Duration(seconds) * time.Second
	}
	if deadline, err := http.ParseTime(value); err == nil {
		duration := deadline.Sub(now)
		if duration < time.Second {
			return time.Second
		}
		if duration > maximum {
			return maximum
		}
		return duration
	}
	return time.Minute
}

// RecordAnonymousChannelRateLimit retains the upstream response and prevents
// subsequent requests from switching exits while this channel is cooling down.
func RecordAnonymousChannelRateLimit(c *gin.Context, channelID int, proxyURL string, resp *http.Response) {
	if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		return
	}
	now := time.Now()
	cooldown := retryAfterCooldown(resp.Header.Get("Retry-After"), now)
	if channelID > 0 {
		deadline := now.Add(cooldown)
		for {
			previous, loaded := anonymousRateLimits.LoadOrStore(channelID, deadline)
			if !loaded || !previous.(time.Time).Before(deadline) {
				break
			}
			if anonymousRateLimits.CompareAndSwap(channelID, previous, deadline) {
				break
			}
		}
	}
	RecordProxyRateLimitedWithChannel(proxyURL, channelID, cooldown)
	if c != nil {
		c.Set(AnonymousRateLimitContextKey, true)
		c.Header("Retry-After", strconv.FormatInt(int64((cooldown+time.Second-1)/time.Second), 10))
	}
}

// AnonymousChannelCooldownResponse returns a local 429 before any proxy or
// tunnel is selected. No network call or identity change is made during cooldown.
func AnonymousChannelCooldownResponse(c *gin.Context, channelID int) *http.Response {
	value, ok := anonymousRateLimits.Load(channelID)
	if !ok {
		return nil
	}
	remaining := time.Until(value.(time.Time))
	if remaining <= 0 {
		anonymousRateLimits.CompareAndDelete(channelID, value)
		return nil
	}
	retryAfter := strconv.FormatInt(int64((remaining+time.Second-1)/time.Second), 10)
	if c != nil {
		c.Set(AnonymousRateLimitContextKey, true)
		c.Header("Retry-After", retryAfter)
	}
	return &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header:     http.Header{"Retry-After": {retryAfter}, "Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"Upstream rate limit cooldown is active","type":"rate_limit_error","code":"rate_limit_exceeded"}}`)),
	}
}
