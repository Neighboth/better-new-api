package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type webpageRenderTransport func(*http.Request) (*http.Response, error)

func (f webpageRenderTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebpageRenderBlocksPrivateURLsEvenWithPermissiveFetchSettings(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = false
	setting.AllowPrivateIp = true
	setting.ApplyIPFilterForDomain = false
	for _, target := range []string{"http://127.0.0.1/", "http://169.254.169.254/latest/meta-data", "http://10.0.0.1/", "http://[::1]/", "http://[::ffff:127.0.0.1]/", "http://[64:ff9b::7f00:1]/", "https://user:secret@public.example/", "file:///etc/passwd", "https://public.example:8443/"} {
		t.Run(target, func(t *testing.T) { assert.Error(t, validateWebpageRenderURL(target)) })
	}
	require.NoError(t, validateWebpageRenderURL("https://public.example/page"))
	setting.EnableSSRFProtection = true
	setting.DomainFilterMode = true
	setting.DomainList = []string{"allowed.example"}
	setting.AllowedPorts = []string{"443"}
	require.NoError(t, validateWebpageRenderURL("https://allowed.example/"))
	assert.Error(t, validateWebpageRenderURL("https://other.example/"))
	assert.Error(t, validateWebpageRenderURL("http://allowed.example/"))
}

func TestWebpageRenderDialPinsPublicDNSAndRejectsMixedRebinding(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	configureSSRFTestFetchSetting(t)
	for _, tc := range []struct {
		name      string
		addresses []net.IPAddr
		allowed   bool
	}{
		{"public", []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}}, true},
		{"private rebinding", []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, false},
		{"mixed", []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}, {IP: net.ParseIP("10.0.0.1")}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dialed []string
			dialer := protectedFetchDialer{resolver: staticSSRFResolver{"safe.example": tc.addresses}, getProtection: webpageRenderProtection,
				dialContext: func(_ context.Context, _, address string) (net.Conn, error) {
					dialed = append(dialed, address)
					return testConn(t), nil
				},
			}
			conn, err := dialer.DialContext(context.Background(), "tcp", "safe.example:443")
			if tc.allowed {
				require.NoError(t, err)
				require.NotNil(t, conn)
				assert.Equal(t, []string{"8.8.8.8:443"}, dialed)
			} else {
				require.Error(t, err)
				assert.Empty(t, dialed)
			}
		})
	}
}

func TestWebpageRenderBrokerStripsCredentialsAndDoesNotFollowRedirects(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	var received http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		w.Header().Set("Location", "http://127.0.0.1/private")
		w.Header().Set("Set-Cookie", "secret=value")
		w.Header().Set("WWW-Authenticate", "Basic realm=private")
		w.WriteHeader(http.StatusFound)
		_, _ = w.Write([]byte("redirect"))
	}))
	t.Cleanup(server.Close)
	client := newWebpageRenderHTTPClient()
	t.Cleanup(client.CloseIdleConnections)
	transport := client.Transport.(*http.Transport)
	assert.Nil(t, transport.Proxy, "the broker must ignore environment proxies")
	assert.Nil(t, transport.TLSClientConfig, "the broker must not inherit insecure TLS")
	// Only the final socket boundary maps a verified public IP to our local fixture.
	dialer := protectedFetchDialer{resolver: staticSSRFResolver{"safe.example": {{IP: net.ParseIP("8.8.8.8")}}}, getProtection: webpageRenderProtection,
		dialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			require.Equal(t, "8.8.8.8:80", address)
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
	transport.DialContext = dialer.DialContext
	broker := webpageResourceBroker{client: client}
	response := broker.fetch(context.Background(), webpageRenderMessage{ID: 1, URL: "http://safe.example/"})
	require.Empty(t, response.Error)
	assert.Equal(t, http.StatusFound, response.Status)
	assert.Equal(t, "http://127.0.0.1/private", response.Headers["Location"])
	assert.NotContains(t, response.Headers, "Set-Cookie")
	assert.NotContains(t, response.Headers, "WWW-Authenticate")
	assert.Empty(t, received.Get("Cookie"))
	assert.Empty(t, received.Get("Authorization"))
	assert.Empty(t, received.Get("Referer"))
	response = broker.fetch(context.Background(), webpageRenderMessage{ID: 2, URL: response.Headers["Location"]})
	assert.NotEmpty(t, response.Error, "a browser redirect must be checked as a new resource")
}

func TestWebpageRenderBrokerEnforcesNetworkBudgets(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	for _, tc := range []struct {
		name                                      string
		bodySize, previousBytes, previousRequests int
		blocked                                   bool
	}{
		{"readable page", 24, 0, 0, false},
		{"large decoded response", webpageResourceLimit + 1, 0, 0, true},
		{"aggregate overflow", 20, webpageNetworkLimit - 10, 0, true},
		{"aggregate exhausted", 1, webpageNetworkLimit, 0, true},
		{"request limit", 1, 0, webpageRequestLimit, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", tc.bodySize)))}, nil
			})}
			broker := webpageResourceBroker{client: client, bytes: tc.previousBytes, requests: tc.previousRequests}
			result := broker.fetch(context.Background(), webpageRenderMessage{ID: 1, URL: "https://safe.example/"})
			if tc.blocked {
				assert.NotEmpty(t, result.Error)
				assert.Empty(t, result.Body)
			} else {
				require.Empty(t, result.Error)
				body, err := base64.StdEncoding.DecodeString(result.Body)
				require.NoError(t, err)
				assert.Equal(t, strings.Repeat("x", tc.bodySize), string(body))
			}
			if tc.previousBytes >= webpageNetworkLimit || tc.previousRequests >= webpageRequestLimit {
				assert.Zero(t, calls)
			}
		})
	}
}

func TestWebpageRenderRespectsProviderCooldownAcrossRenderJobs(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	calls := 0
	client := &http.Client{Transport: webpageRenderTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"172800"}}, Body: io.NopCloser(strings.NewReader("provider diagnostics"))}, nil
	})}
	limits := &webRequestLimits{hosts: make(map[string]*webHostState)}
	for _, target := range []string{"https://busy.example/spa", "https://BUSY.example/data"} {
		broker := webpageResourceBroker{client: client, limits: limits}
		input := fmt.Sprintf(`{"type":"request","id":1,"url":%q}`+"\n"+`{"type":"done","markdown":"wrong"}`+"\n", target)
		page, err := broker.serve(context.Background(), strings.NewReader(input), io.Discard)
		var limited *WebRateLimitError
		require.ErrorAs(t, err, &limited)
		assert.Greater(t, limited.Seconds, int64(86400))
		assert.Nil(t, page)
		assert.ErrorContains(t, err, "429")
		assert.NotContains(t, err.Error(), "provider diagnostics")
	}
	assert.Equal(t, 1, calls, "second render must not send another request during Retry-After")
}

func TestWebpageRenderProtocolReturnsRenderedTextAndRejectsMalformedOutput(t *testing.T) {
	configureSSRFTestFetchSetting(t)
	input := strings.NewReader("{\"type\":\"request\",\"id\":1,\"url\":\"https://safe.example/\"}\n{\"type\":\"done\",\"title\":\"JS page\",\"markdown\":\"Hydrated content\"}\n")
	output := new(bytes.Buffer)
	broker := webpageResourceBroker{client: &http.Client{Transport: webpageRenderTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("<script>hydrate()</script>"))}, nil
	})}}
	page, err := broker.serve(context.Background(), input, output)
	require.NoError(t, err)
	assert.Equal(t, "JS page", page.Title)
	assert.Equal(t, "Hydrated content", page.Markdown)
	assert.Equal(t, len("<script>hydrate()</script>"), page.Bytes)
	var response webpageRenderMessage
	require.NoError(t, common.Unmarshal(bytes.TrimSpace(output.Bytes()), &response))
	assert.Equal(t, "response", response.Type)
	assert.Equal(t, 1, response.ID)
	for _, malformed := range []string{"not JSON\n", "{\"type\":\"execute\"}\n", strings.Repeat("x", 256<<10), fmt.Sprintf("{\"type\":\"done\",\"markdown\":\"%s\"}\n", strings.Repeat("x", 96001))} {
		_, err = broker.serve(context.Background(), strings.NewReader(malformed), io.Discard)
		assert.Error(t, err)
	}
}

func TestWebpageRenderWithoutIsolationConfigurationFailsClosed(t *testing.T) {
	t.Setenv("WEBPAGE_RENDERER_IMAGE", "")
	_, err := RenderWebpage(context.Background(), "https://safe.example/")
	assert.ErrorIs(t, err, ErrWebpageRendererUnavailable)
	t.Setenv("WEBPAGE_RENDERER_IMAGE", "configured-image")
	t.Setenv("WEBPAGE_RENDERER_SECCOMP", "")
	_, err = RenderWebpage(context.Background(), "https://safe.example/")
	assert.ErrorIs(t, err, ErrWebpageRendererUnavailable)
}

func TestWebpageRenderRejectsEmptyDOMAndPreservesWorkerFailureClass(t *testing.T) {
	for _, tc := range []struct{ input, message string }{
		{`{"type":"done","title":"Metadata only","markdown":" "}`, "readable DOM"},
		{`{"type":"error","error":"navigation_timeout"}`, "timed out"},
		{`{"type":"error","error":"upstream_http","status":403}`, "403"},
		{`{"type":"error","error":"access_challenge"}`, "access challenge"},
	} {
		t.Run(tc.message, func(t *testing.T) {
			broker := webpageResourceBroker{}
			page, err := broker.serve(context.Background(), strings.NewReader(tc.input+"\n"), io.Discard)
			require.ErrorContains(t, err, tc.message)
			assert.Nil(t, page)
		})
	}
}
