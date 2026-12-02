package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/common/limiter"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const (
	ModelRequestRateLimitCountMark        = "MRRL"
	ModelRequestRateLimitSuccessCountMark = "MRRLS"
	modelRateLimitTimeFormat              = "2006-01-02T15:04:05.000Z"
)

// 检查Redis中的请求限制
func checkRedisRateLimit(ctx context.Context, rdb *redis.Client, key string, maxCount int, duration int64) (bool, error) {
	// 如果maxCount为0，表示不限制
	if maxCount == 0 {
		return true, nil
	}

	// 获取当前计数
	length, err := rdb.LLen(ctx, key).Result()
	if err != nil {
		return false, err
	}

	// 如果未达到限制，允许请求
	if length < int64(maxCount) {
		return true, nil
	}

	// 检查时间窗口
	oldTimeStr, _ := rdb.LIndex(ctx, key, -1).Result()
	oldTime, err := time.Parse(modelRateLimitTimeFormat, oldTimeStr)
	if err != nil {
		return false, err
	}

	nowTimeStr := time.Now().UTC().Format(modelRateLimitTimeFormat)
	nowTime, err := time.Parse(modelRateLimitTimeFormat, nowTimeStr)
	if err != nil {
		return false, err
	}
	// 如果在时间窗口内已达到限制，拒绝请求
	subTime := nowTime.Sub(oldTime).Seconds()
	if int64(subTime) < duration {
		rdb.Expire(ctx, key, time.Duration(setting.ModelRequestRateLimitDurationMinutes)*time.Minute)
		return false, nil
	}

	return true, nil
}

// 记录Redis请求
func recordRedisRequest(ctx context.Context, rdb *redis.Client, key string, maxCount int) {
	// 如果maxCount为0，不记录请求
	if maxCount == 0 {
		return
	}

	now := time.Now().UTC().Format(modelRateLimitTimeFormat)
	rdb.LPush(ctx, key, now)
	rdb.LTrim(ctx, key, 0, int64(maxCount-1))
	rdb.Expire(ctx, key, time.Duration(setting.ModelRequestRateLimitDurationMinutes)*time.Minute)
}

func abortWithRateLimitError(c *gin.Context, code string, message string, limit int, windowMinutes int) {
	c.JSON(http.StatusTooManyRequests, gin.H{
		"success": false,
		"code":    code,
		"message": message,
		"error": gin.H{
			"message":        message,
			"type":           "rate_limit_error",
			"code":           code,
			"limit":          limit,
			"window_minutes": windowMinutes,
		},
	})
	c.Abort()
}

// Redis限流处理器
func redisRateLimitHandler(duration int64, totalMaxCount, successMaxCount int) gin.HandlerFunc {
	return func(c *gin.Context) {
		userId := strconv.Itoa(c.GetInt("id"))
		ctx := context.Background()
		rdb := common.RDB

		// 1. 检查成功请求数限制
		successKey := fmt.Sprintf("rateLimit:%s:%s", ModelRequestRateLimitSuccessCountMark, userId)
		allowed, err := checkRedisRateLimit(ctx, rdb, successKey, successMaxCount, duration)
		if err != nil {
			fmt.Println("检查成功请求数限制失败:", err.Error())
			abortWithOpenAiMessage(c, http.StatusInternalServerError, "rate_limit_check_failed")
			return
		}
		if !allowed {
			abortWithRateLimitError(
				c,
				"MODEL_RATE_LIMIT_EXCEEDED",
				fmt.Sprintf("Rate limit exceeded: at most %d requests per %d minutes", successMaxCount, setting.ModelRequestRateLimitDurationMinutes),
				successMaxCount,
				setting.ModelRequestRateLimitDurationMinutes,
			)
			return
		}

		// 2. 检查总请求数限制（当totalMaxCount为0时自动跳过）。
		// The bucket holds one window's worth of requests and refills at
		// totalMaxCount/duration requests per second, so the sustained rate is
		// exactly the configured limit instead of totalMaxCount per second.
		if totalMaxCount > 0 {
			totalKey := fmt.Sprintf("rateLimit:%s", userId)
			capacity := int64(totalMaxCount)
			rate := capacity / duration
			if rate < 1 {
				rate = 1
			}
			// 初始化
			tb := limiter.New(ctx, rdb)
			allowed, err = tb.Allow(
				ctx,
				totalKey,
				limiter.WithCapacity(capacity),
				limiter.WithRate(rate),
				limiter.WithRequested(1),
			)

			if err != nil {
				fmt.Println("检查总请求数限制失败:", err.Error())
				abortWithOpenAiMessage(c, http.StatusInternalServerError, "rate_limit_check_failed")
				return
			}

			if !allowed {
				abortWithRateLimitError(
					c,
					"MODEL_TOTAL_RATE_LIMIT_EXCEEDED",
					fmt.Sprintf("Total request rate limit exceeded: at most %d requests (including failed requests) per %d minutes", totalMaxCount, setting.ModelRequestRateLimitDurationMinutes),
					totalMaxCount,
					setting.ModelRequestRateLimitDurationMinutes,
				)
				return
			}
		}

		// 4. 处理请求
		c.Next()

		// 5. 如果请求成功，记录成功请求
		if c.Writer.Status() < 400 {
			recordRedisRequest(ctx, rdb, successKey, successMaxCount)
		}
	}
}

// 内存限流处理器
func memoryRateLimitHandler(duration int64, totalMaxCount, successMaxCount int) gin.HandlerFunc {
	inMemoryRateLimiter.Init(time.Duration(setting.ModelRequestRateLimitDurationMinutes) * time.Minute)

	return func(c *gin.Context) {
		userId := strconv.Itoa(c.GetInt("id"))
		totalKey := ModelRequestRateLimitCountMark + userId
		successKey := ModelRequestRateLimitSuccessCountMark + userId

		// 1. 检查总请求数限制（当totalMaxCount为0时跳过）
		if totalMaxCount > 0 && !inMemoryRateLimiter.Request(totalKey, totalMaxCount, duration) {
			abortWithRateLimitError(
				c,
				"MODEL_TOTAL_RATE_LIMIT_EXCEEDED",
				fmt.Sprintf("Total request rate limit exceeded: at most %d requests (including failed requests) per %d minutes", totalMaxCount, setting.ModelRequestRateLimitDurationMinutes),
				totalMaxCount,
				setting.ModelRequestRateLimitDurationMinutes,
			)
			return
		}

		// 2. 检查成功请求数限制（0 表示不限制）
		// 使用一个临时key来检查限制，这样可以避免实际记录
		checkKey := successKey + "_check"
		if successMaxCount > 0 && !inMemoryRateLimiter.Request(checkKey, successMaxCount, duration) {
			abortWithRateLimitError(
				c,
				"MODEL_RATE_LIMIT_EXCEEDED",
				fmt.Sprintf("Rate limit exceeded: at most %d requests per %d minutes", successMaxCount, setting.ModelRequestRateLimitDurationMinutes),
				successMaxCount,
				setting.ModelRequestRateLimitDurationMinutes,
			)
			return
		}

		// 3. 处理请求
		c.Next()

		// 4. 如果请求成功，记录到实际的成功请求计数中
		if successMaxCount > 0 && c.Writer.Status() < 400 {
			inMemoryRateLimiter.Request(successKey, successMaxCount, duration)
		}
	}
}

// ModelRequestRateLimit 模型请求限流中间件
func ModelRequestRateLimit() func(c *gin.Context) {
	return func(c *gin.Context) {
		if common.GetContextKeyBool(c, constant.ContextKeyFreeInternalRequest) {
			c.Next()
			return
		}
		// 在每个请求时检查是否启用限流
		if !setting.ModelRequestRateLimitEnabled {
			c.Next()
			return
		}

		// 计算限流参数
		duration := int64(setting.ModelRequestRateLimitDurationMinutes * 60)
		if duration <= 0 {
			duration = 60
		}
		totalMaxCount := setting.ModelRequestRateLimitCount
		successMaxCount := setting.ModelRequestRateLimitSuccessCount

		// 获取分组
		group := common.GetContextKeyString(c, constant.ContextKeyTokenGroup)
		if group == "" {
			group = common.GetContextKeyString(c, constant.ContextKeyUserGroup)
		}

		//获取分组的限流配置
		groupTotalCount, groupSuccessCount, found := setting.GetGroupRateLimit(group)
		if found {
			totalMaxCount = groupTotalCount
			successMaxCount = groupSuccessCount
		}

		// 根据存储类型选择并执行限流处理器
		if common.RedisEnabled {
			redisRateLimitHandler(duration, totalMaxCount, successMaxCount)(c)
		} else {
			memoryRateLimitHandler(duration, totalMaxCount, successMaxCount)(c)
		}
	}
}

type UserRateLimitStatus struct {
	Enabled        bool   `json:"enabled"`
	Group          string `json:"group"`
	Limit          int    `json:"limit"`
	Used           int    `json:"used"`
	Remaining      int    `json:"remaining"`
	WindowMinutes  int    `json:"window_minutes"`
	ResetAt        int64  `json:"reset_at"`
	ResetInSeconds int64  `json:"reset_in_seconds"`
}

// GetUserRateLimitStatus returns the user's current request rate-limit usage
// for their active group (using the active sliding window).
func GetUserRateLimitStatus(userId int, group string) UserRateLimitStatus {
	status := UserRateLimitStatus{
		Enabled:       setting.ModelRequestRateLimitEnabled,
		Group:         group,
		WindowMinutes: setting.ModelRequestRateLimitDurationMinutes,
	}
	if !setting.ModelRequestRateLimitEnabled || userId <= 0 {
		return status
	}

	limit := setting.ModelRequestRateLimitSuccessCount
	totalLimit := setting.ModelRequestRateLimitCount
	if groupTotal, groupSuccess, found := setting.GetGroupRateLimit(group); found {
		totalLimit = groupTotal
		limit = groupSuccess
	}
	useTotalKey := false
	if limit <= 0 && totalLimit > 0 {
		limit = totalLimit
		useTotalKey = true
	}
	status.Limit = limit
	if limit <= 0 {
		return status
	}

	duration := int64(setting.ModelRequestRateLimitDurationMinutes * 60)
	if duration <= 0 {
		duration = 60
	}

	nowUnix := time.Now().Unix()
	if common.RedisEnabled && common.RDB != nil {
		ctx := context.Background()
		mark := ModelRequestRateLimitSuccessCountMark
		if useTotalKey {
			mark = ModelRequestRateLimitCountMark
		}
		key := fmt.Sprintf("rateLimit:%s:%d", mark, userId)
		used := 0
		var resetAt int64
		if items, err := common.RDB.LRange(ctx, key, 0, -1).Result(); err == nil {
			cutoff := time.Now().UTC().Add(-time.Duration(duration) * time.Second)
			var oldest time.Time
			for _, tsStr := range items {
				if parsed, parseErr := time.Parse(modelRateLimitTimeFormat, tsStr); parseErr == nil {
					if parsed.After(cutoff) {
						used++
						if oldest.IsZero() || parsed.Before(oldest) {
							oldest = parsed
						}
					}
				}
			}
			if !oldest.IsZero() {
				resetAt = oldest.Add(time.Duration(duration) * time.Second).Unix()
			}
		}
		status.Used = used
		status.ResetAt = resetAt
	} else {
		mark := ModelRequestRateLimitSuccessCountMark
		if useTotalKey {
			mark = ModelRequestRateLimitCountMark
		}
		key := mark + strconv.Itoa(userId)
		used, resetAt := inMemoryRateLimiter.GetUsage(key, duration)
		status.Used = used
		status.ResetAt = resetAt
	}

	if status.ResetAt > nowUnix {
		status.ResetInSeconds = status.ResetAt - nowUnix
	}

	if status.Used < status.Limit {
		status.Remaining = status.Limit - status.Used
	} else {
		status.Remaining = 0
	}
	return status
}
