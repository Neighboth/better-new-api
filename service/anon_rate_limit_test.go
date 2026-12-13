package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRetryAfterCooldownParsesProtocolAndBounds(t *testing.T) {
	now := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		value string
		want  time.Duration
	}{
		{"120", 2 * time.Minute},
		{now.Add(5 * time.Minute).Format(http.TimeFormat), 5 * time.Minute},
		{"", time.Minute}, {"invalid", time.Minute}, {"-1", time.Minute},
		{"0", time.Second}, {now.Add(-time.Minute).Format(http.TimeFormat), time.Second},
		{"999999999999999999999999999999", 9223372036 * time.Second},
		{"8640000", 100 * 24 * time.Hour},
	} {
		t.Run(tc.value, func(t *testing.T) { assert.Equal(t, tc.want, FetchRetryDeadline(tc.value, now).Sub(now)) })
	}
}

func TestAnonymousCooldownPreserves429AndBlocksNewExitSelection(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolEvent{}))
	previousDB := model.DB
	model.DB = db
	const channelID = 902001
	const proxyURL = "http://proxy.example:8080"
	t.Cleanup(func() {
		model.DB = previousDB
		anonymousRateLimits.Delete(channelID)
		proxy429Cooldown.Delete(proxyURL)
	})
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	body := io.NopCloser(strings.NewReader(`{"error":{"message":"slow down"}}`))
	resp := &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"120"}}, Body: body}
	RecordAnonymousChannelRateLimit(c, channelID, proxyURL, resp)
	assert.Equal(t, body, resp.Body)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"error":{"message":"slow down"}}`, string(data))
	assert.Equal(t, "120", resp.Header.Get("Retry-After"))
	assert.Equal(t, "120", c.Writer.Header().Get("Retry-After"))
	assert.True(t, c.GetBool(AnonymousRateLimitContextKey))
	assert.True(t, IsProxyRateLimited(proxyURL))
	next, _ := gin.CreateTestContext(httptest.NewRecorder())
	cached := AnonymousChannelCooldownResponse(next, channelID)
	require.NotNil(t, cached)
	defer cached.Body.Close()
	assert.Equal(t, http.StatusTooManyRequests, cached.StatusCode)
	assert.Equal(t, "120", cached.Header.Get("Retry-After"))
	assert.True(t, next.GetBool(AnonymousRateLimitContextKey))
	assert.Nil(t, AnonymousChannelCooldownResponse(next, channelID+1))
	anonymousRateLimits.Store(channelID, time.Now().Add(-time.Second))
	assert.Nil(t, AnonymousChannelCooldownResponse(next, channelID))
}

func TestAnonymousCooldownNeverShortensLongRetryAfter(t *testing.T) {
	previous := model.DB
	model.DB = nil
	t.Cleanup(func() { model.DB = previous })
	const id = 902411
	const proxy = "https://gateway.example:8080"
	t.Cleanup(func() { anonymousRateLimits.Delete(id); proxy429Cooldown.Delete(proxy) })
	for _, value := range []string{"90001", "1"} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		RecordAnonymousChannelRateLimit(ctx, id, proxy, &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {value}}})
		assert.Equal(t, "90001", ctx.Writer.Header().Get("Retry-After"))
	}
	assert.EqualValues(t, 90001, ProxyCooldownSnapshot([]string{proxy})[proxy])
	resp := AnonymousChannelCooldownResponse(nil, id)
	require.NotNil(t, resp)
	defer resp.Body.Close()
	assert.Equal(t, "90001", resp.Header.Get("Retry-After"))
}
