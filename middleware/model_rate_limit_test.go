package middleware

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelRedisRateLimitUsesUTCRegardlessOfLocalTimezone(t *testing.T) {
	redisServer, redisClient := useRateLimitMiniRedis(t)
	previousLocation := time.Local
	time.Local = time.FixedZone("test-utc-plus-eight", 8*60*60)
	t.Cleanup(func() { time.Local = previousLocation })

	ctx := context.Background()
	recordKey := "rateLimit:model-utc-record"
	recordRedisRequest(ctx, redisClient, recordKey, 2)
	recorded, err := redisClient.LIndex(ctx, recordKey, 0).Result()
	require.NoError(t, err)
	recordedAt, err := time.Parse(modelRateLimitTimeFormat, recorded)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().UTC(), recordedAt, 2*time.Second)

	checkKey := "rateLimit:model-utc-check"
	withinWindow := time.Now().UTC().Add(-30 * time.Second).Format(modelRateLimitTimeFormat)
	_, err = redisServer.Push(checkKey, withinWindow, withinWindow)
	require.NoError(t, err)
	allowed, retryAfter, err := checkRedisRateLimit(ctx, redisClient, checkKey, 2, 60)
	require.NoError(t, err)
	assert.False(t, allowed, "an existing UTC timestamp inside the window must remain limited on a non-UTC host")
	assert.Greater(t, retryAfter, int64(0), "a limited request must report the remaining window")
	assert.LessOrEqual(t, retryAfter, int64(60))
}

var fixtureRateLimitUser atomic.Int32

func TestGetUserRateLimitStatusReportsTheStricterWindow(t *testing.T) {
	previousEnabled := setting.ModelRequestRateLimitEnabled
	previousCount := setting.ModelRequestRateLimitCount
	previousSuccessCount := setting.ModelRequestRateLimitSuccessCount
	previousDuration := setting.ModelRequestRateLimitDurationMinutes
	previousGroup := setting.ModelRequestRateLimitGroup
	previousRedisEnabled := common.RedisEnabled
	t.Cleanup(func() {
		setting.ModelRequestRateLimitEnabled = previousEnabled
		setting.ModelRequestRateLimitCount = previousCount
		setting.ModelRequestRateLimitSuccessCount = previousSuccessCount
		setting.ModelRequestRateLimitDurationMinutes = previousDuration
		setting.ModelRequestRateLimitGroup = previousGroup
		common.RedisEnabled = previousRedisEnabled
	})

	common.RedisEnabled = false
	setting.ModelRequestRateLimitEnabled = true
	setting.ModelRequestRateLimitDurationMinutes = 60
	setting.ModelRequestRateLimitCount = 2
	setting.ModelRequestRateLimitSuccessCount = 2
	setting.ModelRequestRateLimitGroup = map[string][2]int{}
	inMemoryRateLimiter.Init(time.Hour)

	userId := 987654 + int(fixtureRateLimitUser.Add(1))
	totalKey := ModelRequestRateLimitCountMark + strconv.Itoa(userId)
	// Two failed attempts fill the total window; the success window is empty.
	require.True(t, inMemoryRateLimiter.Request(totalKey, 2, 3600))
	require.True(t, inMemoryRateLimiter.Request(totalKey, 2, 3600))

	status := GetUserRateLimitStatus(userId, "default")
	assert.True(t, status.Enabled)
	assert.Equal(t, 2, status.Limit)
	assert.Equal(t, 2, status.Used)
	assert.Equal(t, 0, status.Remaining)
	assert.Greater(t, status.ResetAt, int64(0))
	assert.Greater(t, status.ResetInSeconds, int64(0))
}
