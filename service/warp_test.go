package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseEgressProbeBodySupportsJSONTraceAndRejectsPrivateAddresses(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"ipify json", `{"ip":" 198.51.100.24 "}`, "198.51.100.24"},
		{"cloudflare trace", "fl=1f2\nip=203.0.113.9\nts=1\n", "203.0.113.9"},
		{"bare address", "198.51.100.7\n", "198.51.100.7"},
		{"private address", `{"ip":"10.0.0.1"}`, ""},
		{"loopback", "ip=127.0.0.1", ""},
		{"invalid", "not-json", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, parseEgressProbeBody(tc.body))
		})
	}
}

func TestProbeTunnelEgressFallsBackToTraceAfterRateLimitedOracle(t *testing.T) {
	var firstCalls, secondCalls atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case "oracle-1.invalid":
			firstCalls.Add(1)
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		case "oracle-2.invalid":
			secondCalls.Add(1)
			_, _ = io.WriteString(w, "fl=fixture\nip=198.51.100.44\nts=1\n")
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer proxy.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ip, latency, limited, err := probeTunnelEgressTargets(ctx, proxy.URL, []string{
		"http://oracle-1.invalid/",
		"http://oracle-2.invalid/",
	})
	require.NoError(t, err)
	assert.Nil(t, limited, "a successful fallback oracle clears the 429 from the first oracle")
	assert.Equal(t, "198.51.100.44", ip)
	assert.Positive(t, latency)
	assert.EqualValues(t, 1, firstCalls.Load())
	assert.EqualValues(t, 1, secondCalls.Load())
	assert.Zero(t, ProxyCooldownSeconds(proxy.URL), "probe observation must not create a proxy cooldown")
}

func TestProbeTunnelEgressReturnsExplicit429WithoutProxyCooldown(t *testing.T) {
	var calls atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer proxy.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ip, _, limited, err := probeTunnelEgressTargets(ctx, proxy.URL, []string{
		"http://oracle-1.invalid/",
		"http://oracle-2.invalid/",
	})
	require.NoError(t, err)
	assert.Empty(t, ip)
	require.NotNil(t, limited)
	assert.GreaterOrEqual(t, limited.Seconds, int64(120))
	assert.False(t, limited.observedDeadline.IsZero())
	assert.EqualValues(t, 2, calls.Load())
	assert.Zero(t, ProxyCooldownSeconds(proxy.URL))
	assert.False(t, IsProxyRateLimited(proxy.URL))
}

func TestProbeWarpEgressIPFlowUsesFallbackOracleAndParsesTrace(t *testing.T) {
	previousTargets := warpEgressProbeTargets
	warpEgressProbeTargets = []string{"http://warp-oracle-1.invalid/", "http://warp-oracle-2.invalid/"}
	t.Cleanup(func() { warpEgressProbeTargets = previousTargets })
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case "warp-oracle-1.invalid":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "warp-oracle-2.invalid":
			_, _ = io.WriteString(w, "fl=fixture\nip=203.0.113.61\nwarp=on\n")
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer proxy.Close()
	assert.Equal(t, "203.0.113.61", probeWarpEgressIP(t.Context(), 99, proxy.URL))
	assert.Zero(t, ProxyCooldownSeconds(proxy.URL))
}

func TestProbeWarpEgressIPReportsEmptyWhenAllOraclesRateLimit(t *testing.T) {
	healthTestDB(t)
	previousTargets := warpEgressProbeTargets
	warpEgressProbeTargets = []string{"http://warp-oracle-1.invalid/"}
	t.Cleanup(func() { warpEgressProbeTargets = previousTargets })
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer proxy.Close()
	assert.Equal(t, "", probeWarpEgressIP(t.Context(), 99, proxy.URL))
	assert.Zero(t, ProxyCooldownSeconds(proxy.URL))
	assert.False(t, IsProxyRateLimited(proxy.URL), strings.TrimSpace(proxy.URL))
}
