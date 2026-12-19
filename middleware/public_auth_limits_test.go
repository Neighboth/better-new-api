package middleware

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublicAuthBudgetAtomicConcurrencyAndExpiration(t *testing.T) {
	server, _ := useRateLimitMiniRedis(t)
	const requests = 4
	results := make(chan int64, requests)
	errors := make(chan error, requests)
	var wg sync.WaitGroup
	for range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wait, err := takePublicAuthBudget(context.Background(), []publicAuthRule{{key: "concurrent-budget", maximum: 1, window: 60}})
			results <- wait
			errors <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	accepted := 0
	for wait := range results {
		if wait == 0 {
			accepted++
		} else {
			assert.Equal(t, int64(60), wait)
		}
	}
	assert.Equal(t, 1, accepted)
	server.FastForward(31 * time.Second)
	wait, err := takePublicAuthBudget(context.Background(), []publicAuthRule{{key: "concurrent-budget", maximum: 1, window: 60}})
	require.NoError(t, err)
	assert.Equal(t, int64(29), wait)
	server.FastForward(29 * time.Second)
	wait, err = takePublicAuthBudget(context.Background(), []publicAuthRule{{key: "concurrent-budget", maximum: 1, window: 60}})
	require.NoError(t, err)
	assert.Zero(t, wait)
}

func TestPublicAuthBudgetDenialDoesNotConsumeUnrelatedWindows(t *testing.T) {
	server, _ := useRateLimitMiniRedis(t)
	_, err := takePublicAuthBudget(context.Background(), []publicAuthRule{{key: "recipient", maximum: 1, window: 60}})
	require.NoError(t, err)
	wait, err := takePublicAuthBudget(context.Background(), []publicAuthRule{
		{key: "global", maximum: 2, window: 3600}, {key: "recipient", maximum: 1, window: 60},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(60), wait)
	assert.False(t, server.Exists("global"))
}

func TestPublicAuthLeaseSaturationRejectsAndReleasesOnReturn(t *testing.T) {
	_, client := useRateLimitMiniRedis(t)
	key := "rateLimit:{public-auth}:inflight"
	for i := range 8 {
		accepted, err := client.Eval(context.Background(), publicAuthLeaseScript, []string{key}, fmt.Sprint(i), 8).Int64()
		require.NoError(t, err)
		require.Equal(t, int64(1), accepted)
	}
	engine := gin.New()
	engine.GET("/register", PublicAuthRateLimit("register"), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	response := performRateLimitRequest(engine, "/register", "192.0.2.10:12345")
	assert.Equal(t, http.StatusTooManyRequests, response.Code)
	require.NoError(t, client.Del(context.Background(), key).Err())
	response = performRateLimitRequest(engine, "/register", "192.0.2.10:12345")
	assert.Equal(t, http.StatusNoContent, response.Code)
	count, err := client.ZCard(context.Background(), key).Result()
	require.NoError(t, err)
	assert.Zero(t, count)
}

func TestPublicAuthWithoutRedisKeepsBudgetsAndFailsClosedAtMemoryCapacity(t *testing.T) {
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	oldWindows := publicAuthMemory.windows
	publicAuthMemory.windows = make(map[string]publicAuthWindow)
	t.Cleanup(func() { common.RedisEnabled = oldRedis; publicAuthMemory.windows = oldWindows })
	rules := []publicAuthRule{{key: "one", maximum: 1, window: 60}}
	wait, err := takePublicAuthBudget(context.Background(), rules)
	require.NoError(t, err)
	assert.Zero(t, wait)
	wait, err = takePublicAuthBudget(context.Background(), rules)
	require.NoError(t, err)
	assert.Equal(t, int64(60), wait)
	for i := range 20000 {
		publicAuthMemory.windows[fmt.Sprint(i)] = publicAuthWindow{count: 1, expires: time.Now().Add(time.Hour)}
	}
	_, err = takePublicAuthBudget(context.Background(), []publicAuthRule{{key: "new", maximum: 1, window: 60}})
	require.Error(t, err)
}

func TestPublicAuthLocalSlotsBoundConcurrentHandlerWork(t *testing.T) {
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedis })
	for range cap(publicAuthSlots) {
		publicAuthSlots <- struct{}{}
	}
	defer func() {
		for range cap(publicAuthSlots) {
			<-publicAuthSlots
		}
	}()
	engine := gin.New()
	engine.GET("/register", PublicAuthRateLimit("register"), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/register", nil))
	assert.Equal(t, http.StatusTooManyRequests, response.Code)
}

func TestPublicAuthIPBudgetGroupsIPv6SubnetAndIPv4MappedAddresses(t *testing.T) {
	for _, pair := range []struct{ name, first, second string }{
		{"IPv6 subnet", "[2001:db8:1234:5678::1]:12345", "[2001:db8:1234:5678::2]:12345"},
		{"IPv4 mapped", "192.0.2.19:12345", "[::ffff:192.0.2.19]:12345"},
	} {
		t.Run(pair.name, func(t *testing.T) {
			useRateLimitMiniRedis(t)
			setting := operation_setting.GetPublicAuthSetting()
			oldEnabled, oldLimit := setting.RegisterIPDailyEnabled, setting.RegisterIPDailyLimit
			setting.RegisterIPDailyEnabled, setting.RegisterIPDailyLimit = true, 1
			t.Cleanup(func() {
				setting.RegisterIPDailyEnabled, setting.RegisterIPDailyLimit = oldEnabled, oldLimit
			})
			engine := gin.New()
			require.NoError(t, engine.SetTrustedProxies(nil))
			engine.GET("/register", PublicAuthRateLimit("register"), func(c *gin.Context) { c.Status(http.StatusNoContent) })
			assert.Equal(t, http.StatusNoContent, performRateLimitRequest(engine, "/register", pair.first).Code)
			assert.Equal(t, http.StatusTooManyRequests, performRateLimitRequest(engine, "/register", pair.second).Code)
		})
	}
}

func TestPublicAuthRateLimitsCanBeDisabledWithoutRemovingInflightSafety(t *testing.T) {
	useRateLimitMiniRedis(t)
	setting := operation_setting.GetPublicAuthSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.RegisterGlobalHourlyEnabled = false
	setting.RegisterIPDailyEnabled = false
	engine := gin.New()
	engine.GET("/register", PublicAuthRateLimit("register"), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	require.NoError(t, engine.SetTrustedProxies(nil))
	assert.Equal(t, http.StatusNoContent, performRateLimitRequest(engine, "/register", "192.0.2.20:12345").Code)
	assert.Equal(t, http.StatusNoContent, performRateLimitRequest(engine, "/register", "192.0.2.20:12345").Code)
}
