package middleware

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withAnonymousAPISetting(t *testing.T, enabled bool, minute, hour, day int, models string) {
	t.Helper()
	setting := operation_setting.GetAnonymousAPISetting()
	previous := *setting
	setting.Enabled = enabled
	setting.MinuteLimit = minute
	setting.HourLimit = hour
	setting.DayLimit = day
	setting.Models = models
	anonymousAPIRateTable.Lock()
	anonymousAPIRateTable.entries = map[string]*anonymousRateEntry{}
	anonymousAPIRateTable.Unlock()
	t.Cleanup(func() { *setting = previous })
}

func anonymousTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(TokenAuthOrAnonymousAPI())
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		body, _ := io.ReadAll(c.Request.Body)
		c.JSON(http.StatusOK, gin.H{
			"anonymous":  c.GetBool("anonymous_api_request"),
			"free":       c.GetBool("internal_free_relay"),
			"model":      c.GetString("anonymous_api_model"),
			"body_model": string(body),
		})
	})
	return router
}

func anonymousRequest(router *gin.Engine, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.RemoteAddr = "198.51.100.20:4321"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestAnonymousAPIAllowsOnlySelectedModelsWithoutKey(t *testing.T) {
	withAnonymousAPISetting(t, true, 10, 100, 1000, `["gpt-4o-mini"]`)
	router := anonymousTestRouter()

	ok := anonymousRequest(router, `{"model":"gpt-4o-mini","stream":true}`)
	require.Equal(t, http.StatusOK, ok.Code, ok.Body.String())
	var response map[string]any
	require.NoError(t, json.Unmarshal(ok.Body.Bytes(), &response))
	assert.Equal(t, true, response["anonymous"])
	assert.Equal(t, true, response["free"])
	assert.Equal(t, "gpt-4o-mini", response["model"])
	assert.Contains(t, response["body_model"], `"stream":true`)

	denied := anonymousRequest(router, `{"model":"gpt-5"}`)
	assert.Equal(t, http.StatusForbidden, denied.Code)
	assert.Contains(t, denied.Body.String(), "anonymous_api_model_not_allowed")

	invalid := anonymousRequest(router, `not-json`)
	assert.Equal(t, http.StatusBadRequest, invalid.Code)
}

func TestAnonymousAPIRateLimitsMinuteHourAndDay(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 20, 30, 0, time.UTC)
	setting := &operation_setting.AnonymousAPISetting{Enabled: true, MinuteLimit: 2, HourLimit: 3, DayLimit: 4}
	ip := "198.51.100.21"
	for i := 0; i < 2; i++ {
		ok, wait := checkAnonymousAPIRateLimit(ip, now, setting)
		require.True(t, ok)
		assert.Zero(t, wait)
	}
	ok, wait := checkAnonymousAPIRateLimit(ip, now, setting)
	assert.False(t, ok, "minute limit must stop the third request")
	assert.Positive(t, wait)
	assert.LessOrEqual(t, wait, time.Minute)

	// Next minute: minute window resets but the hour window still counts.
	nextMinute := now.Add(time.Minute)
	ok, wait = checkAnonymousAPIRateLimit(ip, nextMinute, setting)
	require.True(t, ok)
	assert.Zero(t, wait)
	ok, _ = checkAnonymousAPIRateLimit(ip, nextMinute.Add(2*time.Minute), setting)
	assert.False(t, ok, "hour limit must stop after three requests")

	// Next hour: hour window resets, day count reaches its limit.
	nextHour := now.Add(time.Hour)
	for i := 0; i < 1; i++ {
		ok, _ = checkAnonymousAPIRateLimit(ip, nextHour, setting)
		require.True(t, ok)
	}
	ok, _ = checkAnonymousAPIRateLimit(ip, nextHour.Add(time.Minute), setting)
	assert.False(t, ok, "day limit must stop after four requests")

	// Next UTC day: day window resets.
	nextDay := now.Add(24 * time.Hour)
	ok, wait = checkAnonymousAPIRateLimit(ip, nextDay, setting)
	require.True(t, ok)
	assert.Zero(t, wait)
}

func TestAnonymousAPIDisabledFallsBackToAuthentication(t *testing.T) {
	withAnonymousAPISetting(t, false, 10, 100, 1000, `["gpt-4o-mini"]`)
	router := anonymousTestRouter()
	w := anonymousRequest(router, `{"model":"gpt-4o-mini"}`)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}
