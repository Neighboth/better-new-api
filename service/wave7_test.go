package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeFakeOVPN(ip string) string {
	raw := fmt.Sprintf("client\ndev tun\nproto tcp\nremote %s 443\n<ca>\nCERT\n</ca>\n", ip)
	return base64.StdEncoding.EncodeToString([]byte(raw))
}

func TestWave7VPNGateCSVParsingAndSessionTierExpansion(t *testing.T) {
	csvPayload := strings.Join([]string{
		"*vpn_servers",
		"#HostName,IP,Score,Ping,Speed,CountryLong,CountryShort,NumVpnSessions,Uptime,TotalUsers,TotalTraffic,LogType,Operator,Message,OpenVPN_ConfigData_Base64",
		fmt.Sprintf("vpn-low-1,1.1.1.1,500000,25,80000000,Japan,JP,2,10000,50,1000,2weeks,op1,,%s", makeFakeOVPN("1.1.1.1")),
		fmt.Sprintf("vpn-low-2,1.1.1.2,400000,40,60000000,Japan,JP,5,10000,50,1000,2weeks,op2,,%s", makeFakeOVPN("1.1.1.2")),
		fmt.Sprintf("vpn-med-6,1.1.1.3,300000,30,90000000,Korea,KR,6,10000,50,1000,2weeks,op3,,%s", makeFakeOVPN("1.1.1.3")),
		fmt.Sprintf("vpn-med-7,1.1.1.4,250000,20,95000000,US,US,7,10000,50,1000,2weeks,op4,,%s", makeFakeOVPN("1.1.1.4")),
		fmt.Sprintf("vpn-high-12,1.1.1.5,200000,15,99000000,DE,DE,12,10000,50,1000,2weeks,op5,,%s", makeFakeOVPN("1.1.1.5")),
		"bad-row,not-an-ip,100,10,1000,US,US,1,1,1,1,2weeks,op,,invalidbase64",
		"*",
	}, "\n")

	parsed := ParseVPNGateCSV([]byte(csvPayload))
	require.Len(t, parsed, 5)

	// Target 2: should only select <= 5 sessions tier
	tierOnly, lowCount, maxSess := SelectVPNGateCandidates(parsed, 2, nil)
	assert.Equal(t, 2, lowCount)
	assert.Equal(t, 5, maxSess)
	require.Len(t, tierOnly, 2)
	assert.Equal(t, "1.1.1.1", tierOnly[0].IP)
	assert.Equal(t, "1.1.1.2", tierOnly[1].IP)

	// Target 4: only 2 servers have <= 5 sessions -> automatically expands ascending to 6, then 7!
	expanded, lowCount2, maxSess2 := SelectVPNGateCandidates(parsed, 4, nil)
	assert.Equal(t, 2, lowCount2)
	assert.Equal(t, 7, maxSess2)
	require.Len(t, expanded, 4)
	assert.Equal(t, []string{"1.1.1.1", "1.1.1.2", "1.1.1.3", "1.1.1.4"}, []string{
		expanded[0].IP, expanded[1].IP, expanded[2].IP, expanded[3].IP,
	})
}

func TestWave7VPNGateWeightedLoadBalancingAndIsolatedSlotReplacement(t *testing.T) {
	mgr := NewVPNGateManager()
	mgr.targetSlots = 3
	mgr.maxLatencyMs = 2000

	var nextPort int32 = 31000
	mgr.fetcher = func(ctx context.Context) ([]VPNGateServer, error) {
		return []VPNGateServer{
			{HostName: "s1", IP: "10.0.0.1", NumVpnSessions: 1, Ping: 30, Speed: 100, CountryShort: "JP", OVPNConfig: "remote 10.0.0.1 443"},
			{HostName: "s2", IP: "10.0.0.2", NumVpnSessions: 2, Ping: 40, Speed: 100, CountryShort: "KR", OVPNConfig: "remote 10.0.0.2 443"},
			{HostName: "s3", IP: "10.0.0.3", NumVpnSessions: 3, Ping: 50, Speed: 100, CountryShort: "US", OVPNConfig: "remote 10.0.0.3 443"},
			{HostName: "s4-fresh", IP: "10.0.0.4", NumVpnSessions: 4, Ping: 60, Speed: 200, CountryShort: "DE", OVPNConfig: "remote 10.0.0.4 443"},
		}, nil
	}
	mgr.launcher = func(ctx context.Context, slotIdx int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
		p := int(atomic.AddInt32(&nextPort, 1))
		return fmt.Sprintf("socks5://127.0.0.1:%d", p), p, nil, nil
	}
	mgr.prober = func(ctx context.Context, proxyURL string) (int64, string, error) {
		return 50, proxyURL, nil
	}

	require.NoError(t, mgr.RefreshServerList(context.Background()))
	mgr.EnsureWarmSlots()
	require.Eventually(t, func() bool {
		return mgr.Status().ActiveSlots == 3
	}, 2*time.Second, 20*time.Millisecond)

	// Acquire 3 concurrent tunnels -> must spread across all 3 distinct slots (never piling onto 1 server!)
	sel1, ok1 := mgr.AcquireTunnel(nil)
	require.True(t, ok1)
	sel2, ok2 := mgr.AcquireTunnel(nil)
	require.True(t, ok2)
	sel3, ok3 := mgr.AcquireTunnel(nil)
	require.True(t, ok3)

	assert.NotEqual(t, sel1.ProxyURL, sel2.ProxyURL)
	assert.NotEqual(t, sel2.ProxyURL, sel3.ProxyURL)
	assert.NotEqual(t, sel1.ProxyURL, sel3.ProxyURL)

	sel1.Release()
	sel2.Release()
	sel3.Release()

	// Simulate slot 1 degrading (> maxLatencyMs) -> watchdog replaces ONLY slot 1 with 10.0.0.4, keeping slots 0 & 2 intact!
	before := mgr.Status()
	slot0Before := before.Slots[0].ProxyURL
	slot1Before := before.Slots[1].ProxyURL
	slot2Before := before.Slots[2].ProxyURL

	mgr.prober = func(ctx context.Context, proxyURL string) (int64, string, error) {
		if proxyURL == slot1Before {
			return 5500, proxyURL, nil // exceeds 2000ms threshold
		}
		return 80, proxyURL, nil
	}
	// Two consecutive failing probes are required before an isolated slot is
	// replaced (churn guard), so run the watchdog twice.
	for range 2 {
		mgr.mu.Lock()
		for _, s := range mgr.slots {
			s.lastProbed = time.Time{}
		}
		mgr.mu.Unlock()
		mgr.RunHealthWatchdog(context.Background())
	}

	after := mgr.Status()
	assert.Equal(t, slot0Before, after.Slots[0].ProxyURL, "healthy slot 0 must not be touched")
	assert.Equal(t, slot2Before, after.Slots[2].ProxyURL, "healthy slot 2 must not be touched")
	assert.NotEqual(t, slot1Before, after.Slots[1].ProxyURL, "degraded slot 1 must be replaced")
	assert.Equal(t, "10.0.0.4", after.Slots[1].IP, "slot 1 must mount fresh server 10.0.0.4")
}

func TestWave7VPNGateSpinUpFreshUntestedServerWhenExcluded(t *testing.T) {
	mgr := NewVPNGateManager()
	mgr.targetSlots = 1
	var nextPort int32 = 32000

	mgr.fetcher = func(ctx context.Context) ([]VPNGateServer, error) {
		return []VPNGateServer{
			{HostName: "s1", IP: "10.1.0.1", NumVpnSessions: 1, Ping: 20, CountryShort: "JP", OVPNConfig: "remote 10.1.0.1 443"},
			{HostName: "s2", IP: "10.1.0.2", NumVpnSessions: 2, Ping: 30, CountryShort: "SG", OVPNConfig: "remote 10.1.0.2 443"},
		}, nil
	}
	mgr.launcher = func(ctx context.Context, slotIdx int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
		p := int(atomic.AddInt32(&nextPort, 1))
		return fmt.Sprintf("socks5://127.0.0.1:%d", p), p, nil, nil
	}
	mgr.prober = func(ctx context.Context, proxyURL string) (int64, string, error) {
		return 50, proxyURL, nil
	}

	require.NoError(t, mgr.RefreshServerList(context.Background()))
	mgr.EnsureWarmSlots()
	require.Eventually(t, func() bool {
		return mgr.Status().ActiveSlots == 1
	}, 2*time.Second, 20*time.Millisecond)

	first, ok := mgr.AcquireTunnel(nil)
	require.True(t, ok)
	first.Release()

	// Exclude first slot (e.g. 429) -> AcquireTunnel returns false, HasUntestedServers is true, SpinUpFreshUntestedTunnel succeeds!
	excluded := map[string]bool{first.ProxyURL: true}
	_, ok2 := mgr.AcquireTunnel(excluded)
	assert.False(t, ok2)
	assert.True(t, mgr.HasUntestedServers())

	fresh, ok3 := mgr.SpinUpFreshUntestedTunnel(excluded)
	require.True(t, ok3)
	assert.Equal(t, fresh.ProxyURL, fresh.EgressIP)
	assert.NotEqual(t, first.ProxyURL, fresh.ProxyURL)
	fresh.Release()
}
