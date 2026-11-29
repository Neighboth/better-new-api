package service

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	minivpnconfig "github.com/ooni/minivpn/pkg/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseVPNGateOVPNOptionsInMemory(t *testing.T) {
	sample := `
client
dev tun
proto tcp-client
remote 203.0.113.10 443
cipher AES-128-CBC
auth SHA1
comp-lzo no
<ca>
-----BEGIN CERTIFICATE-----
MIIBFAKECA
-----END CERTIFICATE-----
</ca>
<cert>
-----BEGIN CERTIFICATE-----
MIIBFAKECERT
-----END CERTIFICATE-----
</cert>
<key>
-----BEGIN PRIVATE KEY-----
MIIBFAKEKEY
-----END PRIVATE KEY-----
</key>
`
	opts, err := ParseVPNGateOVPNOptions(sample)
	require.NoError(t, err)
	assert.Equal(t, "203.0.113.10", opts.Remote)
	assert.Equal(t, "443", opts.Port)
	assert.Equal(t, minivpnconfig.ProtoTCP, opts.Proto)
	assert.Equal(t, "AES-128-CBC", opts.Cipher)
	assert.Equal(t, "SHA1", opts.Auth)
	assert.Equal(t, minivpnconfig.CompressionLZONo, opts.Compress)
	assert.Contains(t, string(opts.CA), "MIIBFAKECA")
	assert.Contains(t, string(opts.Cert), "MIIBFAKECERT")
	assert.Contains(t, string(opts.Key), "MIIBFAKEKEY")
}

func TestEmbeddedVPNGateHTTPClientZeroHostPorts(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok-via-embedded-dialer"))
	}))
	defer ts.Close()

	dialed := false
	proxyURI := "vpngate://slot-test-999"
	RegisterEmbeddedVPNGateDialer(proxyURI, func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = true
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	})
	defer CloseEmbeddedVPNGateSlot(proxyURI)

	client, err := GetHttpClientWithProxy(proxyURI)
	require.NoError(t, err)
	resp, err := client.Get(ts.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.True(t, dialed, "request must dial directly through registered vpngate:// in-memory dialer")

	CloseEmbeddedVPNGateSlot(proxyURI)
	_, ok := GetEmbeddedVPNGateDialer(proxyURI)
	assert.False(t, ok, "closing slot must unregister dialer cleanly")
}
