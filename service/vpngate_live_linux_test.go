//go:build linux

package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVPNGateLiveFeedAndTunnelLinux fetches the real VPNGate server feed,
// handshakes a real volunteer relay with the production embedded pure-Go
// OpenVPN launcher, and verifies a real public egress IP through the tunnel.
// Opt-in because it contacts vpngate.net and volunteer relays:
//
//	VPNGATE_LIVE=1 go test -run TestVPNGateLiveFeedAndTunnelLinux -count=1 -v -timeout 420s
func TestVPNGateLiveFeedAndTunnelLinux(t *testing.T) {
	if os.Getenv("VPNGATE_LIVE") != "1" {
		t.Skip("set VPNGATE_LIVE=1 with working outbound access to verify a live VPNGate tunnel")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
	defer cancel()

	servers, err := fetchVPNGateServersFromAPI(ctx)
	require.NoError(t, err, "the live VPNGate feed must be fetched")
	require.NotEmpty(t, servers, "the feed must list volunteer relays")
	candidates, _, _ := SelectVPNGateCandidates(servers, 18, nil)
	require.NotEmpty(t, candidates)
	t.Logf("live feed: %d servers, %d candidates (top ping %d ms)", len(servers), len(candidates), candidates[0].Ping)

	direct := directPublicIP(t)

	// Mirror the production slot behavior: a completed OpenVPN handshake does
	// not guarantee the relay forwards traffic, so probe each accepted tunnel
	// and move on to the next candidate when the probe fails.
	var connected *VPNGateServer
	var egressIP string
	var latency int64
	deadline := time.Now().Add(6 * time.Minute)
	for _, srv := range candidates {
		if time.Now().After(deadline) {
			break
		}
		slotCtx, slotCancel := context.WithTimeout(ctx, 30*time.Second)
		proxyURL, _, _, launchErr := launchEmbeddedVPNGateSlotCompat(slotCtx, 0, srv)
		slotCancel()
		if launchErr != nil {
			t.Logf("relay %s (%s) rejected: %v", srv.IP, srv.CountryShort, launchErr)
			continue
		}
		probeCtx, probeCancel := context.WithTimeout(ctx, 25*time.Second)
		var probeErr error
		latency, egressIP, probeErr = probeVPNGateSlotLatency(probeCtx, proxyURL)
		probeCancel()
		if probeErr != nil {
			t.Logf("relay %s (%s) handshake accepted but traffic probe failed: %v", srv.IP, srv.CountryShort, probeErr)
			CloseEmbeddedVPNGateSlot(proxyURL)
			continue
		}
		connected = &srv
		break
	}
	require.NotNil(t, connected, "no volunteer relay forwarded traffic through an embedded OpenVPN tunnel")
	require.NotEmpty(t, egressIP)
	assert.NotEqual(t, direct, egressIP, "the relay egress must differ from the direct egress")
	assert.Greater(t, latency, int64(0))
	t.Logf("connected via %s (%s): egress=%s latency=%dms direct=%s",
		connected.IP, connected.CountryShort, egressIP, latency, direct)
}
