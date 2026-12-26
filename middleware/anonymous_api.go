package middleware

import (
	"bytes"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
)

const maxAnonymousAPIBodyBytes = 4 << 20

type anonymousRateWindow struct {
	start int64
	count int
}

type anonymousRateEntry struct {
	minute anonymousRateWindow
	hour   anonymousRateWindow
	day    anonymousRateWindow
}

var anonymousAPIRateTable = struct {
	sync.Mutex
	entries map[string]*anonymousRateEntry
}{entries: map[string]*anonymousRateEntry{}}

func resetAnonymousWindow(window *anonymousRateWindow, start int64) {
	if window.start != start {
		window.start = start
		window.count = 0
	}
}

func anonymousRetryAfter(now time.Time, unit time.Duration, start int64) time.Duration {
	remaining := time.Unix(start, 0).Add(unit).Sub(now)
	if remaining < time.Second {
		return time.Second
	}
	return remaining
}

// checkAnonymousAPIRateLimit enforces the per-IP minute, hour and day limits.
// A limit <= 0 disables that window. Windows are fixed UTC boundaries.
func checkAnonymousAPIRateLimit(ip string, now time.Time, setting *operation_setting.AnonymousAPISetting) (bool, time.Duration) {
	if setting == nil {
		return true, 0
	}
	utc := now.UTC()
	minuteStart := utc.Truncate(time.Minute).Unix()
	hourStart := utc.Truncate(time.Hour).Unix()
	dayStart := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC).Unix()

	anonymousAPIRateTable.Lock()
	defer anonymousAPIRateTable.Unlock()
	if len(anonymousAPIRateTable.entries) > 4096 {
		for key, entry := range anonymousAPIRateTable.entries {
			if entry == nil || entry.day.start != dayStart {
				delete(anonymousAPIRateTable.entries, key)
			}
		}
	}
	entry := anonymousAPIRateTable.entries[ip]
	if entry == nil {
		entry = &anonymousRateEntry{}
		anonymousAPIRateTable.entries[ip] = entry
	}
	resetAnonymousWindow(&entry.minute, minuteStart)
	resetAnonymousWindow(&entry.hour, hourStart)
	resetAnonymousWindow(&entry.day, dayStart)

	var wait time.Duration
	if setting.MinuteLimit > 0 && entry.minute.count >= setting.MinuteLimit {
		wait = anonymousRetryAfter(utc, time.Minute, minuteStart)
	}
	if setting.HourLimit > 0 && entry.hour.count >= setting.HourLimit {
		candidate := anonymousRetryAfter(utc, time.Hour, hourStart)
		if wait == 0 || candidate < wait {
			wait = candidate
		}
	}
	if setting.DayLimit > 0 && entry.day.count >= setting.DayLimit {
		candidate := anonymousRetryAfter(utc, 24*time.Hour, dayStart)
		if wait == 0 || candidate < wait {
			wait = candidate
		}
	}
	if wait > 0 {
		return false, wait
	}
	entry.minute.count++
	entry.hour.count++
	entry.day.count++
	return true, 0
}

func abortAnonymousAPI(c *gin.Context, status int, code string, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"success": false,
		"message": message,
		"error": gin.H{
			"message": message,
			"type":    "invalid_request_error",
			"code":    code,
		},
	})
}

// TokenAuthOrAnonymousAPI keeps the regular API-key authentication and adds the
// optional keyless lane of the Anonymous API setting. A request without any key
// is served anonymously only when the setting is enabled, the requested model
// is selected by the administrator and the per-IP minute/hour/day limits allow
// it. Requests that carry a key never fall back to the anonymous lane.
func TokenAuthOrAnonymousAPI() func(c *gin.Context) {
	return func(c *gin.Context) {
		if requestCarriesModelKey(c) || c.GetHeader("Sec-WebSocket-Protocol") != "" {
			TokenAuth()(c)
			return
		}
		setting := operation_setting.GetAnonymousAPISetting()
		if setting == nil || !setting.Enabled {
			TokenAuth()(c)
			return
		}

		path := c.Request.URL.Path
		isReadOnlyModelList := c.Request.Method == http.MethodGet &&
			(path == "/v1/models" || strings.HasPrefix(path, "/v1/models/") ||
				strings.HasPrefix(path, "/v1beta/models") || strings.HasPrefix(path, "/v1beta/openai/models"))
		if !isReadOnlyModelList {
			if c.Request.Body == nil {
				abortAnonymousAPI(c, http.StatusBadRequest, "anonymous_api_invalid_body", "The Anonymous API accepts JSON requests with a model field.")
				return
			}
			body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxAnonymousAPIBodyBytes+1))
			_ = c.Request.Body.Close()
			if err != nil || len(body) > maxAnonymousAPIBodyBytes {
				abortAnonymousAPI(c, http.StatusRequestEntityTooLarge, "anonymous_api_body_too_large", "The request body is too large for the Anonymous API.")
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
			c.Request.ContentLength = int64(len(body))
			var payload struct {
				Model string `json:"model"`
			}
			if common.Unmarshal(body, &payload) != nil {
				abortAnonymousAPI(c, http.StatusBadRequest, "anonymous_api_invalid_body", "The Anonymous API accepts JSON requests only.")
				return
			}
			modelName := strings.TrimSpace(payload.Model)
			if modelName == "" || !setting.AllowsModel(modelName) {
				abortAnonymousAPI(c, http.StatusForbidden, "anonymous_api_model_not_allowed", "This model is not available without an API key.")
				return
			}
			c.Set("anonymous_api_model", modelName)
		}

		if allowed, wait := checkAnonymousAPIRateLimit(c.ClientIP(), time.Now(), setting); !allowed {
			seconds := int(math.Ceil(wait.Seconds()))
			c.Header("Retry-After", strconv.Itoa(seconds))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"success": false,
				"message": "Anonymous API rate limit exceeded.",
				"error": gin.H{
					"message":     "Anonymous API rate limit exceeded.",
					"type":        "rate_limit_error",
					"code":        "anonymous_api_rate_limit_exceeded",
					"retry_after": seconds,
				},
			})
			return
		}

		c.Header("X-Anonymous-Request", "true")
		c.Set("internal_free_relay", true)
		c.Set("anonymous_api_request", true)
		c.Set("id", 0)
		c.Set("username", "anonymous")
		c.Set("role", common.RoleCommonUser)
		c.Set("token_id", 0)
		c.Set("token_name", "anonymous")
		c.Set("token_key", "")
		c.Set("token_unlimited_quota", true)
		c.Set("group", "default")
		c.Set("user_group", "default")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserQuota, 0)
		common.SetContextKey(c, constant.ContextKeyUserStatus, common.UserStatusEnabled)
		common.SetContextKey(c, constant.ContextKeyUserName, "anonymous")
		c.Next()
	}
}

// IsAnonymousAPIRequest reports whether the current request uses the keyless lane.
func IsAnonymousAPIRequest(c *gin.Context) bool {
	return c != nil && c.GetBool("anonymous_api_request")
}
