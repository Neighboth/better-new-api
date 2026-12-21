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
