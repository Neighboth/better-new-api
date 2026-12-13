package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type publicAuthRule struct {
	key     string
	maximum int
	window  int64
}

type publicAuthWindow struct {
	count   int
	expires time.Time
}

// The local store is bounded and used only when Redis is explicitly disabled,
// never as an outage fallback. Redis-backed limits span application instances.
var publicAuthMemory = struct {
	sync.Mutex
	windows map[string]publicAuthWindow
}{windows: make(map[string]publicAuthWindow)}

var publicAuthSlots = make(chan struct{}, 8)

// Validate all windows before incrementing any. Hash-tagged keys share one Redis
// slot. Denied requests do not consume the other windows in this atomic check.
const publicAuthBudgetScript = `
local wait = 0
for i,key in ipairs(KEYS) do
  local count = tonumber(redis.call('GET', key) or '0')
  if count >= tonumber(ARGV[2*i-1]) then
    local ttl = redis.call('TTL', key)
    if ttl < 0 then ttl = tonumber(ARGV[2*i]); redis.call('EXPIRE', key, ttl) end
    if ttl == 0 then ttl = 1 end
    if ttl > wait then wait = ttl end
  end
end
if wait > 0 then return wait end
for i,key in ipairs(KEYS) do
  local count = redis.call('INCR', key)
  if count == 1 or redis.call('TTL', key) < 0 then redis.call('EXPIRE', key, ARGV[2*i]) end
end
return 0
`

const publicAuthLeaseScript = `
local now = redis.call('TIME')
local millis = tonumber(now[1])*1000 + math.floor(tonumber(now[2])/1000)
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', millis)
if redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[2]) then return 0 end
redis.call('ZADD', KEYS[1], millis+120000, ARGV[1])
redis.call('EXPIRE', KEYS[1], 120)
return 1
`

func publicAuthPositiveEnv(name string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil || value <= 0 || value > 1000000 {
		return fallback
	}
	return value
}

func publicAuthKey(kind, value string) string {
	sum := sha256.Sum256([]byte(value))
	return "rateLimit:{public-auth}:" + kind + ":" + hex.EncodeToString(sum[:])
}

// A client must not get a new daily allowance by rotating IPv6 addresses in its
// own /64. Unmap IPv4-in-IPv6 too; forwarding headers remain Gin's responsibility.
func publicAuthIPKey(raw string) string {
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		return "unknown"
	}
	ip = ip.Unmap()
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

func takePublicAuthBudget(ctx context.Context, rules []publicAuthRule) (int64, error) {
	if common.RedisEnabled {
		if common.RDB == nil {
			return 0, errors.New("public auth budget store is unavailable")
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		keys := make([]string, 0, len(rules))
		args := make([]interface{}, 0, len(rules)*2)
		for _, rule := range rules {
			keys = append(keys, rule.key)
			args = append(args, rule.maximum, rule.window)
		}
		return common.RDB.Eval(ctx, publicAuthBudgetScript, keys, args...).Int64()
	}
	publicAuthMemory.Lock()
	defer publicAuthMemory.Unlock()
	now := time.Now()
	for key, window := range publicAuthMemory.windows {
		if !now.Before(window.expires) {
			delete(publicAuthMemory.windows, key)
		}
	}
	newKeys := 0
	for _, rule := range rules {
		if _, exists := publicAuthMemory.windows[rule.key]; !exists {
			newKeys++
		}
	}
	if len(publicAuthMemory.windows)+newKeys > 20000 {
		return 0, errors.New("public auth budget store is full")
	}
	var retryAfter int64
	for _, rule := range rules {
		window := publicAuthMemory.windows[rule.key]
		if window.count >= rule.maximum {
			remaining := int64((window.expires.Sub(now) + time.Second - 1) / time.Second)
			if remaining > retryAfter {
				retryAfter = remaining
			}
		}
	}
	if retryAfter > 0 {
		return retryAfter, nil
	}
	for _, rule := range rules {
		window := publicAuthMemory.windows[rule.key]
		if window.count == 0 {
			window.expires = now.Add(time.Duration(rule.window) * time.Second)
		}
		window.count++
		publicAuthMemory.windows[rule.key] = window
	}
	return 0, nil
}

func abortPublicAuthLimit(c *gin.Context, retryAfter int64, err error) bool {
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "code": "PUBLIC_AUTH_UNAVAILABLE", "message": i18n.T(c, i18n.MsgRetryLater)})
		c.Abort()
		return true
	}
	if retryAfter > 0 {
		c.Header("Retry-After", strconv.FormatInt(retryAfter, 10))
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "code": "PUBLIC_AUTH_LIMIT", "message": "Too many requests, please try again later.", "retry_after": retryAfter})
		c.Abort()
		return true
	}
	return false
}

// PublicAuthRateLimit is always enabled on mail and password registration routes,
// including when generic API/critical throttles are disabled. It also bounds
// simultaneous Siteverify, SMTP and password-hash work without queueing goroutines.
func PublicAuthRateLimit(scope string) gin.HandlerFunc {
	return func(c *gin.Context) {
		select {
		case publicAuthSlots <- struct{}{}:
			defer func() { <-publicAuthSlots }()
		default:
			abortPublicAuthLimit(c, 1, nil)
			return
		}
		if common.RedisEnabled {
			if common.RDB == nil {
				abortPublicAuthLimit(c, 0, errors.New("missing store"))
				return
			}
			leaseID := uuid.NewString()
			key := "rateLimit:{public-auth}:inflight"
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			accepted, err := common.RDB.Eval(ctx, publicAuthLeaseScript, []string{key}, leaseID, 8).Int64()
			cancel()
			if err != nil {
				abortPublicAuthLimit(c, 0, err)
				return
			}
			if accepted != 1 {
				abortPublicAuthLimit(c, 1, nil)
				return
			}
			client := common.RDB
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = client.ZRem(ctx, key, leaseID).Err()
			}()
		}
		maximum := publicAuthPositiveEnv("PUBLIC_MAIL_GLOBAL_HOURLY_LIMIT", 300)
		ipMaximum := 20
		if scope == "register" {
			maximum = publicAuthPositiveEnv("PUBLIC_REGISTER_GLOBAL_HOURLY_LIMIT", 100)
			ipMaximum = publicAuthPositiveEnv("REGISTER_IP_DAILY_LIMIT", 8)
		}
		retryAfter, err := takePublicAuthBudget(c.Request.Context(), []publicAuthRule{
			{key: publicAuthKey(scope+":global", "all"), maximum: maximum, window: 3600},
			{key: publicAuthKey(scope+":ip", publicAuthIPKey(c.ClientIP())), maximum: ipMaximum, window: 86400},
		})
		if abortPublicAuthLimit(c, retryAfter, err) {
			return
		}
		c.Next()
	}
}

// Both verification and reset share a recipient budget. Only Gmail's documented
// aliases are collapsed; arbitrary domains may assign dots/plus to other users.
func PublicMailRecipientRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		email := strings.ToLower(strings.TrimSpace(c.Query("email")))
		if len(email) == 0 || len(email) > 254 || strings.Count(email, "@") != 1 {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"success": false, "message": i18n.T(c, i18n.MsgInvalidParams)})
			return
		}
		parts := strings.SplitN(email, "@", 2)
		if parts[1] == "gmail.com" || parts[1] == "googlemail.com" {
			email = strings.ReplaceAll(strings.SplitN(parts[0], "+", 2)[0], ".", "") + "@gmail.com"
		}
		retryAfter, err := takePublicAuthBudget(c.Request.Context(), []publicAuthRule{
			{key: publicAuthKey("mail:recipient:cooldown", email), maximum: 1, window: 60},
			{key: publicAuthKey("mail:recipient:daily", email), maximum: 5, window: 86400},
		})
		if abortPublicAuthLimit(c, retryAfter, err) {
			return
		}
		c.Next()
	}
}
