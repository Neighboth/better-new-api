package service

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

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
	m.prober = func(ctx context.Context, proxyURL string) (int64, error) {
		if strings.Contains(proxyURL, "203.0.113.1") {
			return 0, errors.New("relay blackholes traffic")
		}
		return 12, nil
	}

	slot := m.startSlot(0, m.servers[0])

	require.Equal(t, "connected", slot.status)
	require.Equal(t, "203.0.113.2", slot.server.IP)
	require.Equal(t, []string{"203.0.113.1", "203.0.113.2"}, launched)
	require.Empty(t, slot.lastError)
}
