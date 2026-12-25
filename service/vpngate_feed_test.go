package service

import (
	"context"
	"encoding/base64"
	"os/exec"
	"testing"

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
