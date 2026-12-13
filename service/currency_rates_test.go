package service

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupRateProvider(t *testing.T, transport http.RoundTripper) {
	t.Helper()
	oldCache, oldTransport, oldLimits := globalExchangeRates, http.DefaultTransport, providerLimits
	t.Cleanup(func() {
		globalExchangeRates, http.DefaultTransport, providerLimits = oldCache, oldTransport, oldLimits
	})
	globalExchangeRates = &exchangeRateCache{rates: map[string]float64{"USD": 1, "EUR": 0.9}}
	providerLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
	http.DefaultTransport = transport
}

func TestExchangeRateRefreshSharesCooldownAndStopsOn429(t *testing.T) {
	var calls int
	setupRateProvider(t, webpageRenderTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"90001"}}, Body: http.NoBody}, nil
	}))
	for _, force := range []bool{false, true} {
		rates, err := GetExchangeRates(t.Context(), force)
		var limit *WebRateLimitError
		if assert.ErrorAs(t, err, &limit) {
			assert.Greater(t, limit.Seconds, int64(86400))
		}
		assert.Equal(t, 0.9, rates["EUR"])
	}
	assert.Equal(t, 1, calls)
}

func TestExchangeRateSlowRefreshServesLastGoodRates(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	setupRateProvider(t, webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"usd":{"eur":0.95}}`))}, nil
	}))
	done := make(chan error, 1)
	go func() {
		_, err := GetExchangeRates(t.Context(), true)
		done <- err
	}()
	<-started
	rates, err := GetExchangeRates(t.Context(), false)
	close(release)
	require.NoError(t, <-done)
	require.NoError(t, err)
	assert.Equal(t, 0.9, rates["EUR"])
	assert.Equal(t, int32(1), calls.Load())
	rates["EUR"] = 10
	fresh, err := GetExchangeRates(t.Context(), false)
	require.NoError(t, err)
	assert.Equal(t, 0.95, fresh["EUR"])
}

func TestExchangeRateFallbackSharesDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var deadlines []time.Time
		setupRateProvider(t, webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
			deadline, ok := r.Context().Deadline()
			assert.True(t, ok)
			deadlines = append(deadlines, deadline)
			if len(deadlines) == 1 {
				<-time.After(time.Second) // Advance the virtual clock during the primary request.
				return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"rates":{"EUR":0.95}}`))}, nil
		}))
		rates, err := GetExchangeRates(t.Context(), true)
		require.NoError(t, err)
		assert.Equal(t, 0.95, rates["EUR"])
		require.Len(t, deadlines, 2)
		assert.Equal(t, deadlines[0], deadlines[1])
	})
}
