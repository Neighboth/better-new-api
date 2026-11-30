package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/setting"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const (
	ModelRequestRateLimitCountMark        = "MRRL"
	ModelRequestRateLimitSuccessCountMark = "MRRLS"
	modelRateLimitTimeFormat              = "2006-01-02T15:04:05.000Z"
)

// checkRedisRateLimit checks a sliding window stored as a Redis list of
// timestamps (newest first). It returns the number of seconds the caller has
// to wait before the oldest entry leaves the window, so the HTTP layer can
// send a meaningful Retry-After header.
func checkRedisRateLimit(ctx context.Context, rdb *redis.Client, key string, maxCount int, duration int64) (bool, int64, error) {
	// 如果maxCount为0，表示不限制
	if maxCount <= 0 {
		return true, 0, nil
	}

	length, err := rdb.LLen(ctx, key).Result()
	if err != nil {
		return false, 0, err
	}
	if length < int64(maxCount) {
		return true, 0, nil
	}

	oldTimeStr, err := rdb.LIndex(ctx, key, -1).Result()
	if err != nil || oldTimeStr == "" {
		// A malformed/empty window must not lock the user out permanently;
		// the next recorded request trims the list back to its capacity.
		return true, 0, nil
	}
	oldTime, err := time.Parse(modelRateLimitTimeFormat, oldTimeStr)
	if err != nil {
		return true, 0, nil
	}
	retryAfter := int64(oldTime.Add(time.Duration(duration) * time.Second).Sub(time.Now().UTC()).Seconds())
	if retryAfter <= 0 {
		return true, 0, nil
	}
	rdb.Expire(ctx, key, time.Duration(setting.ModelRequestRateLimitDurationMinutes)*time.Minute)
	return false, retryAfter, nil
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

// Redis限流处理器
func redisRateLimitHandler(duration int64, totalMaxCount, successMaxCount int) gin.HandlerFunc {
	return func(c *gin.Context) {
		userId := strconv.Itoa(c.GetInt("id"))
		ctx := context.Background()
		rdb := common.RDB

		// 1. 检查成功请求数限制（只统计成功请求，失败请求不占用成功额度）
		successKey := fmt.Sprintf("rateLimit:%s:%s", ModelRequestRateLimitSuccessCountMark, userId)
		allowed, retryAfter, err := checkRedisRateLimit(ctx, rdb, successKey, successMaxCount, duration)
		if err != nil {
			fmt.Println("检查成功请求数限制失败:", err.Error())
			abortWithOpenAiMessage(c, http.StatusInternalServerError, "rate_limit_check_failed")
			return
		}
		if !allowed {
			c.Header("Retry-After", strconv.FormatInt(retryAfter, 10))
			abortWithOpenAiMessage(c, http.StatusTooManyRequests, common.TranslateMessage(c, i18n.MsgRateLimitReached, map[string]any{
				"Max":     successMaxCount,
				"Minutes": setting.ModelRequestRateLimitDurationMinutes,
			}))
			return
		}

		// 2. 检查总请求数限制（当totalMaxCount为0时自动跳过）。
		// A sliding window list is used instead of a token bucket: the bucket
		// refilled at max(1, totalMaxCount/duration) requests per second, so a
		// "60 per hour" rule silently allowed one request per second (3600/h).
		if totalMaxCount > 0 {
			totalKey := fmt.Sprintf("rateLimit:%s:%s", ModelRequestRateLimitCountMark, userId)
			allowed, retryAfter, err = checkRedisRateLimit(ctx, rdb, totalKey, totalMaxCount, duration)
			if err != nil {
				fmt.Println("检查总请求数限制失败:", err.Error())
				abortWithOpenAiMessage(c, http.StatusInternalServerError, "rate_limit_check_failed")
				return
			}
			if !allowed {
				c.Header("Retry-After", strconv.FormatInt(retryAfter, 10))
				abortWithOpenAiMessage(c, http.StatusTooManyRequests, common.TranslateMessage(c, i18n.MsgRateLimitTotalReached, map[string]any{
					"Max":     totalMaxCount,
					"Minutes": setting.ModelRequestRateLimitDurationMinutes,
				}))
				return
			}
			// The total window counts every attempt, including failures.
			recordRedisRequest(ctx, rdb, totalKey, totalMaxCount)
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
			_, resetAt := inMemoryRateLimiter.GetUsage(totalKey, duration)
			writeRateLimitResponse(c, resetAt, totalMaxCount, true)
			return
		}

		// 2. 检查成功请求数限制（0 表示不限制）。The success window is only
		// read here; a request is recorded after it finishes successfully.
		if successMaxCount > 0 {
			used, resetAt := inMemoryRateLimiter.GetUsage(successKey, duration)
			if used >= successMaxCount {
				writeRateLimitResponse(c, resetAt, successMaxCount, false)
				return
			}
		}

		// 3. 处理请求
		c.Next()

		// 4. 如果请求成功，记录到实际的成功请求计数中
		if successMaxCount > 0 && c.Writer.Status() < 400 {
			inMemoryRateLimiter.Request(successKey, successMaxCount, duration)
		}
	}
}

func writeRateLimitResponse(c *gin.Context, resetAt int64, maxCount int, total bool) {
	retryAfter := resetAt - time.Now().Unix()
	if retryAfter < 1 {
		retryAfter = 1
	}
	key := i18n.MsgRateLimitReached
	if total {
		key = i18n.MsgRateLimitTotalReached
	}
	c.Header("Retry-After", strconv.FormatInt(retryAfter, 10))
	abortWithOpenAiMessage(c, http.StatusTooManyRequests, common.TranslateMessage(c, key, map[string]any{
		"Max":     maxCount,
		"Minutes": setting.ModelRequestRateLimitDurationMinutes,
	}))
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
