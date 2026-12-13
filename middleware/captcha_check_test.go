package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTurnstileCheckRejectsTokenReplay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	useRateLimitMiniRedis(t)
	previousCaptchaType := common.CaptchaType
	previousSiteKey := common.TurnstileSiteKey
	previousSecretKey := common.TurnstileSecretKey
	previousVerifyURL := turnstileSiteVerifyURL
	common.CaptchaType = common.CaptchaTypeTurnstile
	common.TurnstileSiteKey = "site-key"
	common.TurnstileSecretKey = "secret-key"
	defer func() {
		common.CaptchaType = previousCaptchaType
		common.TurnstileSiteKey = previousSiteKey
		common.TurnstileSecretKey = previousSecretKey
		turnstileSiteVerifyURL = previousVerifyURL
	}()

	var verifyCalls atomic.Int32
	verifyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		verifyCalls.Add(1)
		_, _ = fmt.Fprint(w, `{"success":true}`)
	}))
	defer verifyServer.Close()
	turnstileSiteVerifyURL = verifyServer.URL

	var handlerCalls atomic.Int32
	router := gin.New()
	router.POST("/protected", TurnstileCheck(), func(c *gin.Context) {
		handlerCalls.Add(1)
		c.Status(http.StatusNoContent)
	})

	request := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/protected?turnstile=one-time-token", nil)
		router.ServeHTTP(recorder, req)
		return recorder
	}

	assert.Equal(t, http.StatusNoContent, request().Code)
	replayed := request()
	assert.Equal(t, http.StatusOK, replayed.Code)
	var response map[string]any
	require.NoError(t, common.Unmarshal(replayed.Body.Bytes(), &response))
	assert.Equal(t, false, response["success"])
	assert.Equal(t, int32(2), verifyCalls.Load())
	assert.Equal(t, int32(1), handlerCalls.Load())
}

func TestTurnstileCheckFailsClosedWhenReplayStoreUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	previousRedisEnabled := common.RedisEnabled
	previousRedisClient := common.RDB
	common.RedisEnabled = true
	common.RDB = nil
	defer func() {
		common.RedisEnabled = previousRedisEnabled
		common.RDB = previousRedisClient
	}()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/protected", nil)
	assert.False(t, acceptVerifiedCaptcha(ctx, "one-time-token"))
	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
}

func TestConsumeCaptchaTokenBlocksReplayWithoutRedis(t *testing.T) {
	previousRedisEnabled := common.RedisEnabled
	previousRedisClient := common.RDB
	common.RedisEnabled = false
	common.RDB = nil

	usedCaptchaTokens.Lock()
	previousItems := usedCaptchaTokens.items
	usedCaptchaTokens.items = make(map[string]time.Time)
	usedCaptchaTokens.Unlock()
	t.Cleanup(func() {
		usedCaptchaTokens.Lock()
		usedCaptchaTokens.items = previousItems
		usedCaptchaTokens.Unlock()
		common.RedisEnabled = previousRedisEnabled
		common.RDB = previousRedisClient
	})

	accepted, err := consumeCaptchaToken("local-one-time-token")
	require.NoError(t, err)
	assert.True(t, accepted)

	accepted, err = consumeCaptchaToken("local-one-time-token")
	require.NoError(t, err)
	assert.False(t, accepted)
}

func TestConsumeCaptchaTokenRejectsOversizedTokens(t *testing.T) {
	accepted, err := consumeCaptchaToken(string(make([]byte, captchaTokenMaxLength+1)))
	require.Error(t, err)
	assert.False(t, accepted)
}

func TestTurnstileCheckRejectsIncompleteConfigurationBeforeNetwork(t *testing.T) {
	require.NoError(t, i18n.Init())
	oldType, oldSite, oldSecret, oldURL := common.CaptchaType, common.TurnstileSiteKey, common.TurnstileSecretKey, turnstileSiteVerifyURL
	common.CaptchaType, common.TurnstileSiteKey, common.TurnstileSecretKey = common.CaptchaTypeTurnstile, "", "secret"
	t.Cleanup(func() {
		common.CaptchaType, common.TurnstileSiteKey, common.TurnstileSecretKey, turnstileSiteVerifyURL = oldType, oldSite, oldSecret, oldURL
	})
	useRateLimitMiniRedis(t)
	var networkCalls, handlerCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		networkCalls.Add(1)
		_, _ = fmt.Fprint(w, `{"success":true}`)
	}))
	t.Cleanup(server.Close)
	turnstileSiteVerifyURL = server.URL
	engine := gin.New()
	engine.POST("/protected", TurnstileCheck(), func(c *gin.Context) { handlerCalls.Add(1); c.Status(http.StatusNoContent) })
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/protected?turnstile=incomplete-config", nil))
	assert.Contains(t, response.Body.String(), `"success":false`)
	assert.Zero(t, networkCalls.Load())
	assert.Zero(t, handlerCalls.Load())
}

func TestCaptchaSiteverifyRejectsOversizedJSONResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, strings.Repeat(" ", 64<<10)+`{"success":true}`)
	}))
	t.Cleanup(server.Close)
	verified, err := verifyCaptchaToken(server.URL, "secret", "token", "192.0.2.1")
	require.Error(t, err)
	assert.False(t, verified)
}
