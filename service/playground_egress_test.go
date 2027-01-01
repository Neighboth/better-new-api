package service

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxHTTPRejectsCredentialsAndNonWebPortsBeforeDNS(t *testing.T) {
	for _, tc := range []struct{ url, message string }{
		{"https://user:secret@127.0.0.1/", "credentials"},
		{"http://127.0.0.1:25/", "port"},
		{"https://127.0.0.1:2375/", "port"},
	} {
		t.Run(tc.url, func(t *testing.T) {
			_, _, _, err := sandboxSafeHTTPFetch(context.Background(), "GET", tc.url, nil, nil)
			require.ErrorContains(t, err, tc.message)
			require.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestSandboxEgressPinsOnlyFullyPublicDNSAnswersAndDeniesSiteAliases(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	for _, tc := range []struct {
		name, target, site, message string
		answers                     staticSSRFResolver
	}{
		{"public pinned", "public.example:443", "site.example", "", staticSSRFResolver{"public.example": {{IP: net.ParseIP("8.8.8.8")}}, "site.example": {{IP: net.ParseIP("1.1.1.1")}}}},
		{"mixed private answer", "public.example:443", "site.example", "private or reserved", staticSSRFResolver{"public.example": {{IP: net.ParseIP("8.8.8.8")}, {IP: net.ParseIP("10.0.0.1")}}}},
		{"metadata", "public.example:80", "site.example", "private or reserved", staticSSRFResolver{"public.example": {{IP: net.ParseIP("169.254.169.254")}}}},
		{"site name", "site.example:443", "site.example", "application site", nil},
		{"site public IP alias", "alias.example:443", "site.example", "application or host IP", staticSSRFResolver{"alias.example": {{IP: net.ParseIP("8.8.8.8")}}, "site.example": {{IP: net.ParseIP("8.8.8.8")}}}},
		{"unavailable site DNS", "public.example:443", "site.example", "address check is unavailable", staticSSRFResolver{"public.example": {{IP: net.ParseIP("8.8.8.8")}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dialed []string
			d := &sandboxEgressDialer{resolver: tc.answers, sites: []string{tc.site}, dial: func(_ context.Context, network, address string) (net.Conn, error) {
				dialed = append(dialed, address)
				return testConn(t), nil
			}}
			conn, err := d.DialContext(context.Background(), "tcp", tc.target)
			if tc.message != "" {
				require.ErrorContains(t, err, tc.message)
				assert.Empty(t, dialed)
				assert.Nil(t, conn)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{"8.8.8.8:443"}, dialed)
			require.NoError(t, conn.Close())
		})
	}
}

func TestSandboxEgressRedirectsAndConnectionReuseCannotBypassPolicy(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	var redirect string
	var headers http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", redirect)
			w.WriteHeader(http.StatusFound)
			return
		}
		headers = r.Header.Clone()
		_, _ = io.WriteString(w, "public page")
	}))
	defer upstream.Close()
	dials := 0
	d := &sandboxEgressDialer{sites: []string{"site.example"}, resolver: staticSSRFResolver{
		"public.example": {{IP: net.ParseIP("8.8.8.8")}}, "other.example": {{IP: net.ParseIP("8.8.4.4")}},
		"site.example": {{IP: net.ParseIP("1.1.1.1")}}, "private.example": {{IP: net.ParseIP("127.0.0.1")}},
	}, dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		dials++
		require.Contains(t, []string{"8.8.8.8:80", "8.8.4.4:80"}, address)
		return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
	}}
	client := newSandboxHTTPClient(context.Background(), d)
	defer client.CloseIdleConnections()
	for _, target := range []string{"http://private.example/", "http://site.example/", "http://public.example:25/", "http://user:secret@public.example/"} {
		redirect = target
		res, err := client.Get("http://public.example/redirect")
		require.Error(t, err)
		if res != nil {
			res.Body.Close()
		}
	}
	assert.Equal(t, 1, dials, "blocked redirects must never open a destination socket")
	redirect = "http://other.example/page"
	req, err := http.NewRequest(http.MethodGet, "http://public.example/redirect", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer guest-supplied")
	req.Header.Set("Cookie", "guest=1")
	res, err := client.Do(req)
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, res.Body)
	require.NoError(t, err)
	require.NoError(t, res.Body.Close())
	assert.Empty(t, headers.Get("Authorization"))
	assert.Empty(t, headers.Get("Cookie"))
	// Reclassifying an already-connected hostname must also fail before reuse.
	d.sites = append(d.sites, "other.example")
	_, err = client.Get("http://other.example/page")
	require.ErrorContains(t, err, "application site")
	assert.Equal(t, 2, dials)
}

func TestSandboxEgressReservesTimeForAnotherPublicAddress(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	var attempts []string
	d := &sandboxEgressDialer{resolver: staticSSRFResolver{
		"public.example": {{IP: net.ParseIP("1.1.1.1")}, {IP: net.ParseIP("8.8.8.8")}},
	}, dial: func(ctx context.Context, _, address string) (net.Conn, error) {
		attempts = append(attempts, address)
		deadline, ok := ctx.Deadline()
		require.True(t, ok, "each inspected address must have a connection deadline")
		assert.LessOrEqual(t, time.Until(deadline), 2*time.Second, "one unreachable address must not consume the whole connection budget")
		if len(attempts) == 1 {
			return nil, context.DeadlineExceeded
		}
		require.NoError(t, ctx.Err(), "a failed address must not cancel the next attempt")
		return testConn(t), nil
	}}
	conn, err := d.DialContext(context.Background(), "tcp", "public.example:443")
	require.NoError(t, err)
	require.NotNil(t, conn)
	assert.Equal(t, []string{"1.1.1.1:443", "8.8.8.8:443"}, attempts)
	require.NoError(t, conn.Close())
}

func TestSandboxEgressAddressFamilyOrder(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	for _, tc := range []struct {
		name, network, reachable string
		want                     []string
	}{
		{"IPv4 within short budget", "tcp", "1.1.1.1:443", []string{"1.1.1.1:443"}},
		{"IPv6 fallback", "tcp", "[2606:4700::1111]:443", []string{"1.1.1.1:443", "8.8.8.8:443", "[2606:4700::1111]:443"}},
		{"explicit IPv6", "tcp6", "[2606:4700::1111]:443", []string{"[2606:4700::1111]:443"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			var attempts []string
			d := &sandboxEgressDialer{
				resolver: staticSSRFResolver{"public.example": {
					{IP: net.ParseIP("2606:4700::1111")},
					{IP: net.ParseIP("2606:4700::1001")},
					{IP: net.ParseIP("1.1.1.1")},
					{IP: net.ParseIP("8.8.8.8")},
				}},
				dial: func(ctx context.Context, network, address string) (net.Conn, error) {
					attempts = append(attempts, address)
					assert.Equal(t, tc.network, network)
					require.NoError(t, ctx.Err())
					if address != tc.reachable {
						return nil, context.DeadlineExceeded
					}
					return testConn(t), nil
				},
			}
			conn, err := d.DialContext(ctx, tc.network, "public.example:443")
			require.NoError(t, err)
			require.NotNil(t, conn)
			assert.Equal(t, tc.want, attempts)
			require.NoError(t, conn.Close())
		})
	}
}

func TestSandboxRendererSubresourcesUseSandboxSitePolicy(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	d := &sandboxEgressDialer{sites: []string{"site.example"}}
	client := newSandboxHTTPClient(context.Background(), d)
	defer client.CloseIdleConnections()
	broker := webpageResourceBroker{client: client}
	response := broker.fetch(context.Background(), webpageRenderMessage{ID: 1, URL: "https://site.example/private-api"})
	assert.Equal(t, "page resource fetch failed", response.Error)
	assert.Empty(t, response.Body)
}

func TestSandboxCONNECTRejectsNonWebPort(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	require.NoError(t, client.SetDeadline(time.Now().Add(3*time.Second)))
	done := make(chan struct{})
	go func() { defer close(done); brokerSandboxTunnel(context.Background(), server) }()
	request, err := common.Marshal(sandboxTunnelRequest{HostPort: "127.0.0.1:25"})
	require.NoError(t, err)
	require.NoError(t, writeSandboxBrokerFrame(client, request))
	data, err := readSandboxBrokerFrame(client)
	require.NoError(t, err)
	var response sandboxHTTPBrokerResponse
	require.NoError(t, common.Unmarshal(data, &response))
	assert.Contains(t, response.Error, "port")
	<-done
}

func TestSandboxReaderHonorsExplicitApplicationDenyBeforeNetwork(t *testing.T) {
	previous := system_setting.ServerAddress
	system_setting.ServerAddress = "https://8.8.8.8"
	t.Setenv("PLAYGROUND_SANDBOX_DENY_HOSTS", "8.8.8.8")
	t.Cleanup(func() { system_setting.ServerAddress = previous })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, _, err := sandboxReadPageResponse(ctx, "https://8.8.8.8/article")
	require.ErrorContains(t, err, "application site")
}

func TestSandboxEgressAllowsPublicApplicationAndSharedCDNByDefault(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	previous := system_setting.ServerAddress
	system_setting.ServerAddress = "https://gateway.example"
	t.Cleanup(func() { system_setting.ServerAddress = previous })
	t.Setenv("PLAYGROUND_SANDBOX_DENY_HOSTS", "")
	d := newSandboxEgressDialer()
	d.resolver = staticSSRFResolver{
		"gateway.example":    {{IP: net.ParseIP("1.1.1.1")}},
		"other-site.example": {{IP: net.ParseIP("1.1.1.1")}},
	}
	var dialed []string
	d.dial = func(_ context.Context, _, address string) (net.Conn, error) {
		dialed = append(dialed, address)
		return testConn(t), nil
	}
	for _, host := range []string{"gateway.example:443", "other-site.example:443"} {
		conn, err := d.DialContext(context.Background(), "tcp", host)
		require.NoError(t, err)
		require.NoError(t, conn.Close())
	}
	assert.Equal(t, []string{"1.1.1.1:443", "1.1.1.1:443"}, dialed)
}
