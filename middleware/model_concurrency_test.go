package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func modelConcurrencyFixture(t *testing.T, useRedis bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	previousLimits := setting.ModelRequestConcurrencyGroup2JSONString()
	previousGlobal := setting.GetModelRequestConcurrency()
	previousRedisEnabled := common.RedisEnabled
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateModelRequestConcurrencyGroup(previousLimits))
		require.NoError(t, setting.UpdateModelRequestConcurrency(strconv.Itoa(previousGlobal)))
		common.RedisEnabled = previousRedisEnabled
	})
	require.NoError(t, setting.UpdateModelRequestConcurrencyGroup(`{"limited":1,"other":1,"zero":0}`))
	require.NoError(t, setting.UpdateModelRequestConcurrency("0"))
	common.RedisEnabled = false
	if useRedis {
		useRateLimitMiniRedis(t)
	}
}

func TestModelConcurrencyGlobalSpansGroupsAndGroupDenialReleasesGlobalSlot(t *testing.T) {
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			modelConcurrencyFixture(t, backend == "redis")
			require.NoError(t, setting.UpdateModelRequestConcurrency("2"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			globalRelease, allowed, err := takeModelConcurrency(ctx, cancel, "model-concurrency-global:61", 2)
			require.NoError(t, err)
			require.True(t, allowed)
			var releaseOnce sync.Once
			defer releaseOnce.Do(globalRelease)
			groupRelease, allowed, err := takeModelConcurrency(ctx, cancel, "model-concurrency:61:limited", 1)
			require.NoError(t, err)
			require.True(t, allowed)
			defer groupRelease()
			router := modelConcurrencyRouter(func(c *gin.Context) { c.Status(http.StatusNoContent) })
			assert.Equal(t, http.StatusTooManyRequests, performRateLimitRequest(router, "/limited/61", "192.0.2.1:1234").Code)
			assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/other/61", "192.0.2.1:1234").Code, "the group rejection must release its global allowance")
			require.NoError(t, setting.UpdateModelRequestConcurrency("1"))
			assert.Equal(t, http.StatusTooManyRequests, performRateLimitRequest(router, "/zero/61", "192.0.2.1:1234").Code, "global limits apply even to groups without a group limit")
			assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/other/62", "192.0.2.1:1234").Code, "another user has an independent global allowance")
			releaseOnce.Do(globalRelease)
			assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/zero/61", "192.0.2.1:1234").Code)
		})
	}
}

func modelConcurrencyRouter(handler gin.HandlerFunc) *gin.Engine {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		userID, _ := strconv.Atoi(c.Param("user"))
		c.Set("id", userID)
		common.SetContextKey(c, constant.ContextKeyUserGroup, c.Param("group"))
	})
	router.GET("/:group/:user", ModelRequestConcurrencyLimit(), handler)
	return router
}

func waitModelConcurrencyRequest(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent request did not reach its expected lifecycle stage")
	}
}

func TestModelConcurrencyStreamLifetimeAndIsolation(t *testing.T) {
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			modelConcurrencyFixture(t, backend == "redis")
			started, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var finishOnce sync.Once
			router := modelConcurrencyRouter(func(c *gin.Context) {
				if c.Query("stream") != "1" {
					c.Status(http.StatusNoContent)
					return
				}
				c.Header("Content-Type", "text/event-stream")
				_, _ = c.Writer.WriteString("data: started\n\n")
				c.Writer.Flush()
				close(started)
				<-finish
				_, _ = c.Writer.WriteString("data: finished\n\n")
			})
			streamResponse := httptest.NewRecorder()
			go func() {
				defer close(done)
				router.ServeHTTP(streamResponse, httptest.NewRequest(http.MethodGet, "/limited/51?stream=1", nil))
			}()
			t.Cleanup(func() {
				finishOnce.Do(func() { close(finish) })
				waitModelConcurrencyRequest(t, done)
			})
			waitModelConcurrencyRequest(t, started)

			response := performRateLimitRequest(router, "/limited/51", "192.0.2.1:1234")
			assert.Equal(t, http.StatusTooManyRequests, response.Code, "flushing the first stream chunk must not release the slot")
			assert.Equal(t, "1", response.Header().Get("Retry-After"))
			var body struct {
				Code  string `json:"code"`
				Error struct {
					Code  string `json:"code"`
					Limit int    `json:"limit"`
				} `json:"error"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			assert.Equal(t, "MODEL_CONCURRENCY_LIMIT_EXCEEDED", body.Code)
			assert.Equal(t, body.Code, body.Error.Code)
			assert.Equal(t, 1, body.Error.Limit)
			assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/limited/52", "192.0.2.1:1234").Code, "another user has an independent allowance")
			assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/other/51", "192.0.2.1:1234").Code, "another group has an independent allowance")

			finishOnce.Do(func() { close(finish) })
			waitModelConcurrencyRequest(t, done)
			assert.Equal(t, http.StatusOK, streamResponse.Code)
			assert.Contains(t, streamResponse.Body.String(), "data: finished")
			assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/limited/51", "192.0.2.1:1234").Code, "completion must release the allowance")
		})
	}
}

func TestModelConcurrencyCancellationReleasesAfterHandlerReturns(t *testing.T) {
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			modelConcurrencyFixture(t, backend == "redis")
			started, canceled, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
			var finishOnce sync.Once
			router := modelConcurrencyRouter(func(c *gin.Context) {
				if c.Query("wait") == "1" {
					close(started)
					<-c.Request.Context().Done()
					close(canceled)
					<-finish
				}
				c.Status(http.StatusNoContent)
			})
			ctx, cancel := context.WithCancel(context.Background())
			request := httptest.NewRequest(http.MethodGet, "/limited/53?wait=1", nil).WithContext(ctx)
			go func() {
				defer close(done)
				router.ServeHTTP(httptest.NewRecorder(), request)
			}()
			t.Cleanup(func() {
				cancel()
				finishOnce.Do(func() { close(finish) })
				waitModelConcurrencyRequest(t, done)
			})
			waitModelConcurrencyRequest(t, started)
			cancel()
			waitModelConcurrencyRequest(t, canceled)
			assert.Equal(t, http.StatusTooManyRequests, performRateLimitRequest(router, "/limited/53", "192.0.2.1:1234").Code, "a canceled handler still performing cleanup remains active")
			finishOnce.Do(func() { close(finish) })
			waitModelConcurrencyRequest(t, done)
			assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/limited/53", "192.0.2.1:1234").Code)
		})
	}
}

func TestModelConcurrencyCanceledAcquisitionDoesNotConsumeSlot(t *testing.T) {
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			modelConcurrencyFixture(t, backend == "redis")
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			release, allowed, err := takeModelConcurrency(ctx, cancel, "model-concurrency:canceled", 1)
			assert.ErrorIs(t, err, context.Canceled)
			assert.False(t, allowed)
			assert.Nil(t, release)
			ctx, cancel = context.WithCancel(context.Background())
			defer cancel()
			release, allowed, err = takeModelConcurrency(ctx, cancel, "model-concurrency:canceled", 1)
			require.NoError(t, err)
			require.True(t, allowed)
			release()
		})
	}
}

func TestModelConcurrencyGroupSelectionAndExemptions(t *testing.T) {
	modelConcurrencyFixture(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release, allowed, err := takeModelConcurrency(ctx, cancel, "model-concurrency:54:limited", 1)
	require.NoError(t, err)
	require.True(t, allowed)
	defer release()

	for _, tc := range []struct {
		name       string
		userGroup  string
		tokenGroup string
		usingGroup string
		autoGroup  string
		free       bool
		anonymous  bool
		status     int
	}{
		{name: "user group fallback", userGroup: "limited", status: http.StatusTooManyRequests},
		{name: "token group wins", userGroup: "other", tokenGroup: "limited", status: http.StatusTooManyRequests},
		{name: "authenticated request group wins", userGroup: "other", tokenGroup: "other", usingGroup: "limited", status: http.StatusTooManyRequests},
		{name: "selected backend does not change group", userGroup: "limited", usingGroup: "limited", autoGroup: "other", status: http.StatusTooManyRequests},
		{name: "auto request group stays stable", userGroup: "limited", usingGroup: "auto", autoGroup: "limited", status: http.StatusNoContent},
		{name: "token group isolates", userGroup: "limited", tokenGroup: "other", status: http.StatusNoContent},
		{name: "zero is unlimited", userGroup: "limited", usingGroup: "zero", status: http.StatusNoContent},
		{name: "missing is unlimited", userGroup: "limited", usingGroup: "missing", status: http.StatusNoContent},
		{name: "internal free request", userGroup: "limited", free: true, status: http.StatusNoContent},
		{name: "anonymous request", userGroup: "limited", anonymous: true, status: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.GET("/", func(c *gin.Context) {
				c.Set("id", 54)
				c.Set("anonymous_api_request", tc.anonymous)
				common.SetContextKey(c, constant.ContextKeyFreeInternalRequest, tc.free)
				common.SetContextKey(c, constant.ContextKeyUserGroup, tc.userGroup)
				common.SetContextKey(c, constant.ContextKeyTokenGroup, tc.tokenGroup)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, tc.usingGroup)
				common.SetContextKey(c, constant.ContextKeyAutoGroup, tc.autoGroup)
			}, ModelRequestConcurrencyLimit(), func(c *gin.Context) { c.Status(http.StatusNoContent) })
			assert.Equal(t, tc.status, performRateLimitRequest(router, "/", "192.0.2.1:1234").Code)
		})
	}
}

func TestModelConcurrencyDistributorRejectsBeforeRelayDispatch(t *testing.T) {
	modelConcurrencyFixture(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release, allowed, err := takeModelConcurrency(ctx, cancel, "model-concurrency:56:limited", 1)
	require.NoError(t, err)
	require.True(t, allowed)
	defer release()

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 56)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "limited")
	})
	relayCalled := false
	router.POST("/v1/chat/completions", Distribute(), func(c *gin.Context) {
		relayCalled = true
		c.Status(http.StatusNoContent)
	})
	// The gate must run before parsing or dispatching, since hosted fine-tuned,
	// BYOG, and deployment relays can finish inside the distributor itself.
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	assert.Equal(t, http.StatusTooManyRequests, response.Code)
	assert.Contains(t, response.Body.String(), "MODEL_CONCURRENCY_LIMIT_EXCEEDED")
	assert.False(t, relayCalled)
}

func TestModelConcurrencyPlaygroundGroupAuthorizedBeforeDispatch(t *testing.T) {
	modelConcurrencyFixture(t, false)
	require.NoError(t, i18n.Init())
	previousGroups := setting.UserUsableGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(previousGroups)) })
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"limited":"Limited","other":"Other"}`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release, allowed, err := takeModelConcurrency(ctx, cancel, "model-concurrency:57:limited", 1)
	require.NoError(t, err)
	require.True(t, allowed)
	defer release()

	for _, tc := range []struct {
		name       string
		group      string
		body       string
		distribute bool
		status     int
	}{
		{name: "selected limited group cannot use unlimited default", group: "zero", body: `{"group":"limited"}`, distribute: true, status: http.StatusTooManyRequests},
		{name: "unauthorized group is rejected before dispatch", group: "zero", body: `{"group":"private"}`, distribute: true, status: http.StatusForbidden},
		{name: "invalid playground body is rejected", group: "zero", body: `{`, distribute: true, status: http.StatusBadRequest},
		{name: "direct relay uses selected group instead of occupied default", group: "limited", body: `{"group":"other"}`, status: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set("id", 57)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, tc.group)
			})
			dispatched := false
			handler := modelRequestConcurrencyHandler(func(c *gin.Context) {
				dispatched = true
				assert.Equal(t, "other", common.GetContextKeyString(c, constant.ContextKeyUsingGroup))
				var request ModelRequest
				require.NoError(t, common.UnmarshalBodyReusable(c, &request))
				assert.Equal(t, "other", request.Group, "group selection must preserve the relay request body")
				c.Status(http.StatusNoContent)
			})
			if tc.distribute {
				handler = Distribute()
			}
			router.POST("/pg/chat/completions", handler)
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/pg/chat/completions", strings.NewReader(tc.body))
			request.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(response, request)
			assert.Equal(t, tc.status, response.Code, response.Body.String())
			assert.Equal(t, tc.status == http.StatusNoContent, dispatched)
		})
	}
}

func TestModelConcurrencyRedisLeaseRenewalAndCrashRecovery(t *testing.T) {
	server, client := useRateLimitMiniRedis(t)
	ctx := context.Background()
	const key = "model-concurrency:lease-recovery"
	initialTime := time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC)
	server.SetTime(initialTime)
	for _, id := range []string{"stream", "crashed"} {
		allowed, err := acquireModelLease.Run(ctx, client, []string{key}, 2, id).Int()
		require.NoError(t, err)
		require.Equal(t, 1, allowed)
	}
	allowed, err := acquireModelLease.Run(ctx, client, []string{key}, 2, "replacement").Int()
	require.NoError(t, err)
	assert.Zero(t, allowed)
	assert.Equal(t, 2*time.Minute, server.TTL(key))

	server.SetTime(initialTime.Add(time.Minute))
	renewed, err := renewModelLease.Run(ctx, client, []string{key}, "stream").Int()
	require.NoError(t, err)
	assert.Equal(t, 1, renewed)
	server.SetTime(initialTime.Add(2 * time.Minute))
	allowed, err = acquireModelLease.Run(ctx, client, []string{key}, 2, "replacement").Int()
	require.NoError(t, err)
	assert.Equal(t, 1, allowed, "a crashed request is reclaimed while the renewed stream remains active")
	members, err := client.ZRange(ctx, key, 0, -1).Result()
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"stream", "replacement"}, members)
	renewed, err = renewModelLease.Run(ctx, client, []string{key}, "crashed").Int()
	require.NoError(t, err)
	assert.Zero(t, renewed, "renewal must not recreate a lost lease")

	server.SetTime(initialTime.Add(3 * time.Minute))
	renewed, err = renewModelLease.Run(ctx, client, []string{key}, "stream").Int()
	require.NoError(t, err)
	assert.Zero(t, renewed, "an expired lease must not be revived by a delayed heartbeat")
	server.FastForward(2 * time.Minute)
	assert.False(t, server.Exists(key), "the lease key eventually expires after a node stops heartbeating")
}

func TestModelConcurrencyRedisUnavailableFailsClosed(t *testing.T) {
	modelConcurrencyFixture(t, false)
	previousClient := common.RDB
	common.RedisEnabled = true
	common.RDB = nil
	t.Cleanup(func() { common.RDB = previousClient })
	called := false
	router := modelConcurrencyRouter(func(c *gin.Context) {
		called = true
		c.Status(http.StatusNoContent)
	})
	response := performRateLimitRequest(router, "/limited/55", "192.0.2.1:1234")
	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	assert.False(t, called)
	assert.Contains(t, response.Body.String(), "concurrency_limit_check_failed")
}
