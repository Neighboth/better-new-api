package service

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVPNGateJSONParserAndWatchdogRetriesEmptyFeed(t *testing.T) {
	ovpn := base64.StdEncoding.EncodeToString([]byte("client\nproto tcp\nremote 203.0.113.10 443\n<ca>\nCERT\n</ca>\n"))
	jsonPayload := []byte(`[{"HostName":"vpn1","IP":"203.0.113.10","Score":500000,"Ping":25,"Speed":100000000,"CountryLong":"Japan","CountryShort":"JP","NumVpnSessions":2,"OpenVPN_ConfigData_Base64":"` + ovpn + `"}]`)

	parsed := ParseVPNGateJSON(jsonPayload)
	require.Len(t, parsed, 1)
	assert.Equal(t, "203.0.113.10", parsed[0].IP)
	assert.Equal(t, "JP", parsed[0].CountryShort)

	// Watchdog must retry fetching server list when m.servers is empty (0 candidates).
	mgr := NewVPNGateManager()
	mgr.targetSlots = 1
	fetchCalls := 0
	mgr.fetcher = func(ctx context.Context) ([]VPNGateServer, error) {
		fetchCalls++
		return parsed, nil
	}
	mgr.launcher = func(ctx context.Context, slotIdx int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
		return "vpngate://slot-test-0", 0, nil, nil
	}
	mgr.prober = func(ctx context.Context, proxyURL string) (int64, string, error) {
		return 5, "198.51.100.10", nil
	}
	// Trigger watchdog with empty servers
	mgr.RunHealthWatchdog(context.Background())
	assert.GreaterOrEqual(t, fetchCalls, 1, "watchdog must retry fetching feed when candidate list is empty")
	assert.Equal(t, 1, mgr.Status().TotalCandidates)
}

// TestVPNGateJSONParserReadsMirrorWrapperShape covers the GitHub mirror feed
// (fdciabdul/Vpngate-Scraper-API): a top-level array containing one object
// with a "servers" array and one with "countries", and lowercase field names.
// This shape previously decoded to zero servers, so the only fallback that
// works when vpngate.net itself is blocked was dead.
func TestVPNGateJSONParserReadsMirrorWrapperShape(t *testing.T) {
	ovpn := base64.StdEncoding.EncodeToString([]byte("client\nproto tcp\nremote 219.100.37.224 443\n<ca>\nCERT\n</ca>\n"))
	payload := []byte(`[{"servers":[{"hostname":"public-vpn-255","ip":"219.100.37.224","score":"2850187","ping":"11","speed":"371239622","countrylong":"Japan","countryshort":"JP","numvpnsessions":"163","uptime":"5350747739","totalusers":"26605264","totaltraffic":"1620957654970752","operator":"Daiyuu Nobori","openvpn_configdata_base64":"` + ovpn + `"}],"countries":[{"name":"Japan"}]},1798177543303]`)

	parsed := ParseVPNGateJSON(payload)
	require.Len(t, parsed, 1)
	assert.Equal(t, "219.100.37.224", parsed[0].IP)
	assert.Equal(t, "public-vpn-255", parsed[0].HostName)
	assert.Equal(t, "Japan", parsed[0].CountryLong)
	assert.Equal(t, "JP", parsed[0].CountryShort)
	assert.Equal(t, 163, parsed[0].NumVpnSessions)
	assert.Equal(t, 11, parsed[0].Ping)
	assert.Contains(t, parsed[0].OVPNConfig, "remote 219.100.37.224 443")
}

func TestVPNGateFeedURLsIncludeOfficialAndBothGitHubMirrors(t *testing.T) {
	t.Setenv("VPNGATE_FEED_URL", "https://mirror.fixture/vpngate.csv")
	urls := vpngateFeedURLs()
	require.NotEmpty(t, urls)
	assert.Equal(t, "https://mirror.fixture/vpngate.csv", urls[0])
	assert.Contains(t, urls, vpngateFeedHTTPSURL)
	assert.Contains(t, urls, vpngateFeedURL)
	assert.Contains(t, urls, vpngateFeedMirrorCSVURL, "the GitHub CSV mirror must be attempted when vpngate.net fails")
	assert.Contains(t, urls, vpngateFeedMirrorJSONURL)
}

func TestVPNGateParsersTolerateBOMAndWrappedBase64(t *testing.T) {
	ovpn := "client\nproto tcp\nremote 203.0.113.10 443\n<ca>\nCERT\n</ca>\n"
	encoded := base64.StdEncoding.EncodeToString([]byte(ovpn))
	var wrapped strings.Builder
	for i := 0; i < len(encoded); i += 16 {
		end := min(i+16, len(encoded))
		wrapped.WriteString(encoded[i:end])
		wrapped.WriteString("\r\n")
	}
	csvPayload := "\xef\xbb\xbf" + strings.Join([]string{
		"*vpn_servers",
		"#HostName,IP,Score,Ping,Speed,CountryLong,CountryShort,NumVpnSessions,Uptime,TotalUsers,TotalTraffic,LogType,Operator,Message,OpenVPN_ConfigData_Base64",
		"vpn1,203.0.113.10,500000,25,100000000,Japan,JP,2,100,200,300,2,Operator,," + encoded,
	}, "\r\n")
	parsedCSV := ParseVPNGateCSV([]byte(csvPayload))
	require.Len(t, parsedCSV, 1)
	assert.Equal(t, "203.0.113.10", parsedCSV[0].IP)
	assert.Contains(t, parsedCSV[0].OVPNConfig, "remote 203.0.113.10 443")

	jsonWrapped := strings.ReplaceAll(strings.TrimRight(wrapped.String(), "\r\n"), "\r\n", `\n`)
	jsonPayload := `[{"HostName":"vpn1","IP":"203.0.113.10","Score":500000,"Ping":25,"Speed":100000000,"CountryLong":"Japan","CountryShort":"JP","NumVpnSessions":2,"OpenVPN_ConfigData_Base64":"` + jsonWrapped + `"}]`
	parsedJSON := ParseVPNGateJSON([]byte("\xef\xbb\xbf" + jsonPayload))
	require.Len(t, parsedJSON, 1)
	assert.Equal(t, "203.0.113.10", parsedJSON[0].IP)
	assert.Contains(t, parsedJSON[0].OVPNConfig, "remote 203.0.113.10 443")
}

func TestVPNGateProbeDetects429AndFallsBackToTrace(t *testing.T) {
	previousTargets := tunnelEgressProbeTargets
	tunnelEgressProbeTargets = []string{"http://vpngate-oracle-1.invalid/", "http://vpngate-oracle-2.invalid/"}
	t.Cleanup(func() { tunnelEgressProbeTargets = previousTargets })
	var first, second atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case "vpngate-oracle-1.invalid":
			first.Add(1)
			w.Header().Set("Retry-After", "90")
			w.WriteHeader(http.StatusTooManyRequests)
		case "vpngate-oracle-2.invalid":
			second.Add(1)
			_, _ = io.WriteString(w, "ip=198.51.100.55\n")
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer proxy.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	latency, ip, err := probeVPNGateSlotLatency(ctx, proxy.URL)
	require.NoError(t, err)
	assert.Equal(t, "198.51.100.55", ip)
	assert.Positive(t, latency)
	assert.EqualValues(t, 1, first.Load())
	assert.EqualValues(t, 1, second.Load())
}

func TestVPNGateProbeReportsRateLimitWhenEveryOracleReturns429(t *testing.T) {
	previousTargets := tunnelEgressProbeTargets
	tunnelEgressProbeTargets = []string{"http://vpngate-oracle-1.invalid/"}
	t.Cleanup(func() { tunnelEgressProbeTargets = previousTargets })
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer proxy.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, ip, err := probeVPNGateSlotLatency(ctx, proxy.URL)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "429")
	assert.Empty(t, ip)
	assert.Zero(t, ProxyCooldownSeconds(proxy.URL))
}
