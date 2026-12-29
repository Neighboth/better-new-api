package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestAnonymousRateLimitReportKeepsUpstreamResponseWithoutBlockingLaterRequests(t *testing.T) {
	const channelID = 902001
	const proxyURL = "http://proxy.example:8080"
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
}

func TestUpstream429DoesNotBlockLaterProviderRequests(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90")
		w.Header().Set("X-Upstream-Limit", "preserved")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	client := server.Client()

	for i := 0; i < 2; i++ {
		req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("{}"))
		require.NoError(t, err)
		resp, err := DoRelayRequest(client, req, target)
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
		assert.Equal(t, "90", resp.Header.Get("Retry-After"))
		assert.Equal(t, "preserved", resp.Header.Get("X-Upstream-Limit"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.JSONEq(t, `{"error":{"message":"slow down"}}`, string(body))
		require.NoError(t, resp.Body.Close())
	}
	assert.EqualValues(t, 2, calls.Load(), "previous upstream 429s must never block later relay requests")
}
