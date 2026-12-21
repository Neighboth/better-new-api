package service

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStartSlotRejectsProxyThatFailsTrafficProbe(t *testing.T) {
	m := NewVPNGateManager()
	m.servers = []VPNGateServer{
		{IP: "203.0.113.1", HostName: "dead", NumVpnSessions: 1, Ping: 10},
		{IP: "203.0.113.2", HostName: "healthy", NumVpnSessions: 1, Ping: 20},
	}
	var launched []string
	m.launcher = func(ctx context.Context, slotIdx int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
		launched = append(launched, srv.IP)
		return "vpngate://" + srv.IP, 0, nil, nil
	}
	m.prober = func(ctx context.Context, proxyURL string) (int64, string, error) {
		if strings.Contains(proxyURL, "203.0.113.1") {
			return 0, "", errors.New("relay blackholes traffic")
		}
		return 12, "198.51.100.12", nil
	}

	slot := m.startSlot(0, m.servers[0])

	require.Equal(t, "connected", slot.status)
	require.Equal(t, "203.0.113.2", slot.server.IP)
	require.Equal(t, []string{"203.0.113.1", "203.0.113.2"}, launched)
	require.Empty(t, slot.lastError)
}

func TestStartSlotRejectsDuplicateObservedEgressIPAndTriesAnotherRelay(t *testing.T) {
	m := NewVPNGateManager()
	m.servers = []VPNGateServer{
		{IP: "203.0.113.1", HostName: "existing", NumVpnSessions: 1, Ping: 10},
		{IP: "203.0.113.2", HostName: "duplicate-egress", NumVpnSessions: 1, Ping: 20},
		{IP: "203.0.113.3", HostName: "distinct-egress", NumVpnSessions: 1, Ping: 30},
	}
	m.slots[0] = &vpngateTunnelSlot{
		index: 0, server: m.servers[0], proxyURL: "vpngate://existing",
		status: "connected", egressIP: "198.51.100.10", latencyMs: 100, lastProbed: time.Now(),
	}
	var launched []string
	m.launcher = func(ctx context.Context, slotIdx int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
		launched = append(launched, srv.IP)
		return "vpngate://" + srv.IP, 0, nil, nil
	}
	m.prober = func(_ context.Context, proxyURL string) (int64, string, error) {
		if strings.Contains(proxyURL, "203.0.113.2") {
			return 12, "198.51.100.10", nil
		}
		return 13, "198.51.100.11", nil
	}

	slot := m.startSlot(1, m.servers[1])

	require.Equal(t, "connected", slot.status)
	require.Equal(t, "203.0.113.3", slot.server.IP)
	require.Equal(t, "198.51.100.11", slot.egressIP)
	require.Equal(t, []string{"203.0.113.2", "203.0.113.3"}, launched)

	selection, ok := m.AcquireTunnel(nil)
	require.True(t, ok)
	require.Equal(t, "198.51.100.11", selection.EgressIP)
	require.Equal(t, "vpngate://203.0.113.3", selection.ProxyURL)
	selection.Release()

	status := m.Status()
	require.Len(t, status.Slots, 2)
	require.Equal(t, "203.0.113.3", status.Slots[0].IP)
	require.Equal(t, "198.51.100.11", status.Slots[0].EgressIP)
}

func TestParseVPNGateProbeEgressIPRequiresValidPublicAddress(t *testing.T) {
	ip, err := parseVPNGateProbeEgressIP([]byte(`{"ip":" 198.51.100.24 "}`))
	require.NoError(t, err)
	require.Equal(t, "198.51.100.24", ip)

	for _, body := range [][]byte{
		[]byte(`{"ip":"127.0.0.1"}`),
		[]byte(`{"ip":"10.0.0.1"}`),
		[]byte(`{"ip":"not-an-ip"}`),
		[]byte(`{}`),
		[]byte(`not-json`),
	} {
		_, err := parseVPNGateProbeEgressIP(body)
		require.Error(t, err)
	}
}
