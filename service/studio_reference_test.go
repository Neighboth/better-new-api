package service

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioReferenceLimitResolutionIsBoundedPerKindAndFormat(t *testing.T) {
	limits := operation_setting.ReferenceFileLimits{ImageMaxMiB: 2, AudioMaxMiB: 3, VideoMaxMiB: 24, FormatMaxMiB: map[string]int{"png": 4}}
	for _, test := range []struct {
		format string
		mib    int64
	}{{"PNG", 4}, {"jpg", 2}, {"wav", 3}, {"mp4", 24}} {
		limit, err := StudioReferenceLimitBytes(limits, test.format)
		require.NoError(t, err)
		assert.Equal(t, test.mib<<20, limit)
	}
	_, err := StudioReferenceLimitBytes(operation_setting.ReferenceFileLimits{VideoMaxMiB: 257}, "mp4")
	assert.Error(t, err)
	limit, err := StudioReferenceLimitBytes(operation_setting.ReferenceFileLimits{}, "mp4")
	require.NoError(t, err)
	assert.Equal(t, int64(8<<20), limit)
}

func TestStudioReferenceFetchUsesPublicPinnedSocketAndHonors429Cooldown(t *testing.T) {
	for _, test := range []struct {
		name, retryAfter string
		minimumSeconds   int64
	}{
		{"normal cooldown", "120", 119},
		{"long cooldown is not shortened", "172800", 172799},
		{"unrepresentable cooldown fails closed", "18446744073709551616", 86401},
	} {
		t.Run(test.name, func(t *testing.T) {
			configureSSRFTestFetchSetting(t)
			previous := studioReferenceHTTPClient
			client := newStudioReferenceHTTPClient()
			studioReferenceHTTPClient = client
			t.Cleanup(func() {
				studioReferenceHTTPClient = previous
				client.CloseIdleConnections()
				studioReferenceCooldowns.Lock()
				delete(studioReferenceCooldowns.hosts, "safe.example")
				studioReferenceCooldowns.Unlock()
			})
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				assert.Empty(t, r.Header.Get("Cookie"))
				assert.Empty(t, r.Header.Get("Authorization"))
				if r.URL.Path == "/redirect" {
					w.Header().Set("Location", "http://127.0.0.1/private")
					w.WriteHeader(302)
					return
				}
				w.Header().Set("Retry-After", test.retryAfter)
				w.WriteHeader(429)
			}))
			t.Cleanup(server.Close)
			transport := client.Transport.(*http.Transport)
			assert.Nil(t, transport.Proxy)
			assert.Nil(t, transport.TLSClientConfig)
			dialer := protectedFetchDialer{resolver: staticSSRFResolver{"safe.example": {{IP: net.ParseIP("8.8.8.8")}}}, getProtection: webpageRenderProtection,
				dialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
					assert.Equal(t, "8.8.8.8:80", address)
					return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
				}}
			transport.DialContext = dialer.DialContext
			ctx, cancel := context.WithTimeout(context.Background(), time.Second*5)
			defer cancel()
			_, err := FetchStudioReference(ctx, "http://safe.example/redirect")
			require.Error(t, err, "private redirect must be rejected before connecting")
			response, err := FetchStudioReference(ctx, "http://safe.example/reference.png")
			require.NoError(t, err)
			assert.Equal(t, 429, response.StatusCode)
			require.NoError(t, response.Body.Close())
			response, err = FetchStudioReference(ctx, "http://safe.example/different-reference.png")
			require.NoError(t, err)
			assert.Equal(t, 429, response.StatusCode)
			assert.NotEmpty(t, response.Header.Get("Retry-After"))
			seconds, err := strconv.ParseInt(response.Header.Get("Retry-After"), 10, 64)
			require.NoError(t, err)
			assert.GreaterOrEqual(t, seconds, test.minimumSeconds)
			_, err = io.ReadAll(response.Body)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			assert.Equal(t, 2, calls, "neither private redirects nor active cooldowns may trigger another request")
		})
	}
}
