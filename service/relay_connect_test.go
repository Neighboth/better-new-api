package service

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayProxyConnectDefaultTransportHonorsLimit(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodConnect, r.Method)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(429)
	}))
	defer proxy.Close()
	u, err := url.Parse(proxy.URL)
	require.NoError(t, err)
	tr := newRelayHTTPTransport()
	defer tr.CloseIdleConnections()
	tr.Proxy = http.ProxyURL(u)
	req, err := http.NewRequest(http.MethodGet, "https://fixture.invalid:"+u.Port(), nil)
	require.NoError(t, err)
	_, err = DoProviderRequest(&http.Client{Transport: tr}, req)
	var limited *WebRateLimitError
	require.ErrorAs(t, err, &limited)
	assert.EqualValues(t, 90001, limited.Seconds)
}
