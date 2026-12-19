package middleware

import (
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
)

const (
	EmailVerificationRateLimitMark      = "EV"
	EmailVerificationDailyRateLimitMark = "EVD"
	EmailVerificationDailyDuration      = 86400 // 24小时时间窗口
)

func checkDailyEmailVerificationLimit(c *gin.Context) bool {
	limit := operation_setting.GetPublicAuthSetting().EmailVerificationDailyMax
	if limit <= 0 {
		return true
	}
	ip := c.ClientIP()
	if common.RedisEnabled {
		allowed, _, _, err := redisFixedWindowTake(
			c.Request.Context(),
			redisIPRateLimitKey(EmailVerificationDailyRateLimitMark, ip),
			limit,
			EmailVerificationDailyDuration,
		)
		if err == nil {
			return allowed
		}
	}
	key := EmailVerificationDailyRateLimitMark + ":" + ip
	return inMemoryRateLimiter.Request(key, limit, EmailVerificationDailyDuration)
}

func abortDailyEmailVerificationLimit(c *gin.Context) {
	c.JSON(http.StatusTooManyRequests, gin.H{
		"success": false,
		"code":    "EMAIL_VERIFICATION_DAILY_LIMIT",
		"message": "Daily email verification limit reached for this IP address. Please try again tomorrow.",
	})
	c.Abort()
}

func redisEmailVerificationRateLimiter(c *gin.Context) {
	setting := operation_setting.GetPublicAuthSetting()
	if !setting.EmailVerificationRateEnabled || setting.EmailVerificationRateMax <= 0 || setting.EmailVerificationRateWindowSec <= 0 {
		if !setting.EmailVerificationDailyEnabled || setting.EmailVerificationDailyMax <= 0 || checkDailyEmailVerificationLimit(c) {
			c.Next()
		} else {
			abortDailyEmailVerificationLimit(c)
		}
		return
	}
	allowed, _, ttlSeconds, err := redisFixedWindowTake(
		c.Request.Context(),
		redisIPRateLimitKey(EmailVerificationRateLimitMark, c.ClientIP()),
		setting.EmailVerificationRateMax,
		int64(setting.EmailVerificationRateWindowSec),
	)
	if err != nil {
		memoryEmailVerificationRateLimiter(c)
		return
	}
	if !allowed {
		waitSeconds := int64(setting.EmailVerificationRateWindowSec)
		if ttlSeconds > 0 {
			waitSeconds = ttlSeconds
		}

		c.JSON(http.StatusTooManyRequests, gin.H{
			"success": false,
			"message": fmt.Sprintf("发送过于频繁，请等待 %d 秒后再试", waitSeconds),
		})
		c.Abort()
		return
	}
	if setting.EmailVerificationDailyEnabled && setting.EmailVerificationDailyMax > 0 && !checkDailyEmailVerificationLimit(c) {
		abortDailyEmailVerificationLimit(c)
		return
	}
	c.Next()
}

func memoryEmailVerificationRateLimiter(c *gin.Context) {
	setting := operation_setting.GetPublicAuthSetting()
	if !setting.EmailVerificationRateEnabled || setting.EmailVerificationRateMax <= 0 || setting.EmailVerificationRateWindowSec <= 0 {
		if !setting.EmailVerificationDailyEnabled || setting.EmailVerificationDailyMax <= 0 || checkDailyEmailVerificationLimit(c) {
			c.Next()
		} else {
			abortDailyEmailVerificationLimit(c)
		}
		return
	}
	key := EmailVerificationRateLimitMark + ":" + c.ClientIP()

	if !inMemoryRateLimiter.Request(key, setting.EmailVerificationRateMax, int64(setting.EmailVerificationRateWindowSec)) {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"success": false,
			"message": "发送过于频繁，请稍后再试",
		})
		c.Abort()
		return
	}
	if setting.EmailVerificationDailyEnabled && setting.EmailVerificationDailyMax > 0 && !checkDailyEmailVerificationLimit(c) {
		abortDailyEmailVerificationLimit(c)
		return
	}

	c.Next()
}

func EmailVerificationRateLimit() gin.HandlerFunc {
	// Keep the fallback ready before requests arrive so a concurrent Redis
	// outage cannot race the in-memory limiter's first initialization.
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	return func(c *gin.Context) {
		if common.RedisEnabled {
			redisEmailVerificationRateLimiter(c)
		} else {
			memoryEmailVerificationRateLimiter(c)
		}
	}
}
