package middleware

import (
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"

	"github.com/gin-gonic/gin"
)

const (
	EmailVerificationRateLimitMark      = "EV"
	EmailVerificationDailyRateLimitMark = "EVD"
	EmailVerificationMaxRequests        = 2     // 30秒内最多2次
	EmailVerificationDuration           = 30    // 30秒时间窗口
	EmailVerificationDailyMaxRequests   = 20    // 同一IP每天最多20封注册验证邮件
	EmailVerificationDailyDuration      = 86400 // 24小时时间窗口
)

func checkDailyEmailVerificationLimit(c *gin.Context) bool {
	ip := c.ClientIP()
	if common.RedisEnabled {
		allowed, _, _, err := redisFixedWindowTake(
			c.Request.Context(),
			redisIPRateLimitKey(EmailVerificationDailyRateLimitMark, ip),
			EmailVerificationDailyMaxRequests,
			EmailVerificationDailyDuration,
		)
		if err == nil {
			return allowed
		}
	}
	key := EmailVerificationDailyRateLimitMark + ":" + ip
	return inMemoryRateLimiter.Request(key, EmailVerificationDailyMaxRequests, EmailVerificationDailyDuration)
}

func abortDailyEmailVerificationLimit(c *gin.Context) {
	c.JSON(http.StatusTooManyRequests, gin.H{
		"success": false,
		"code":    "EMAIL_VERIFICATION_DAILY_LIMIT",
		"message": "Daily email verification limit reached for this IP address (max 20 per day). Please try again tomorrow.",
	})
	c.Abort()
}

func redisEmailVerificationRateLimiter(c *gin.Context) {
	allowed, _, ttlSeconds, err := redisFixedWindowTake(
		c.Request.Context(),
		redisIPRateLimitKey(EmailVerificationRateLimitMark, c.ClientIP()),
		EmailVerificationMaxRequests,
		EmailVerificationDuration,
	)
	if err != nil {
		memoryEmailVerificationRateLimiter(c)
		return
	}
	if !allowed {
		waitSeconds := int64(EmailVerificationDuration)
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
	if !checkDailyEmailVerificationLimit(c) {
		abortDailyEmailVerificationLimit(c)
		return
	}
	c.Next()
}

func memoryEmailVerificationRateLimiter(c *gin.Context) {
	key := EmailVerificationRateLimitMark + ":" + c.ClientIP()

	if !inMemoryRateLimiter.Request(key, EmailVerificationMaxRequests, EmailVerificationDuration) {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"success": false,
			"message": "发送过于频繁，请稍后再试",
		})
		c.Abort()
		return
	}
	if !checkDailyEmailVerificationLimit(c) {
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
