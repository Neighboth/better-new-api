package service

import (
	"context"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVPNGateWarmingSlotSurvivesRefillAndFreshSelection(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 1
	m.servers = []VPNGateServer{{IP: "203.0.113.1", NumVpnSessions: 1}, {IP: "203.0.113.2", NumVpnSessions: 1}}
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m.launcher = func(ctx context.Context, _ int, _ VPNGateServer) (string, int, *exec.Cmd, error) {
		close(started)
		select {
		case <-release:
			return "vpngate://fixture", 0, nil, nil
		case <-ctx.Done():
			return "", 0, nil, ctx.Err()
		}
	}
	m.prober = nil
	go func() { m.startSlot(0, m.servers[0]); close(finished) }()
	<-started
	t.Cleanup(func() { close(release); <-finished })
	m.mu.Lock()
	warming := m.slots[0]
	m.mu.Unlock()
	m.EnsureWarmSlots()
	assert.Same(t, warming, m.ReplaceSlot(0, "concurrent refill"))
	selection, ok := m.SpinUpFreshUntestedTunnel(nil)
	assert.False(t, ok)
	assert.Nil(t, selection)
	m.mu.Lock()
	assert.Same(t, warming, m.slots[0])
	m.mu.Unlock()
}

func TestVPNGateStaleFailureCannotReplaceCurrentOccupant(t *testing.T) {
	m := NewVPNGateManager()
	stale := &vpngateTunnelSlot{index: 0, status: "error"}
	current := &vpngateTunnelSlot{index: 0, status: "connected", proxyURL: "vpngate://current"}
	m.slots[0] = current
	assert.Same(t, current, m.replaceSlot(0, "late watchdog failure", stale))
	assert.Same(t, current, m.slots[0])
}

func TestVPNGateStoppedFeedCannotPublishOrLaunchSlots(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 1
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m.fetcher = func(context.Context) ([]VPNGateServer, error) {
		close(started)
		<-release
		return []VPNGateServer{{IP: "203.0.113.1", NumVpnSessions: 1}}, nil
	}
	m.mu.Lock()
	m.running = true
	m.activeChannels[1] = true
	m.stopCh = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	m.runCancel = cancel
	stopCh := m.stopCh
	m.mu.Unlock()
	go func() { m.runLoop(ctx, stopCh); close(finished) }()
	<-started
	m.StopChannel(1)
	close(release)
	<-finished
	m.EnsureWarmSlots()
	assert.Empty(t, m.servers)
	assert.Empty(t, m.slots)
	assert.True(t, m.lastRefreshedAt.IsZero())
}

func TestPsiphonObsoleteNoticesCannotMutateReplacedInstance(t *testing.T) {
	const channelID = -91234
	old := &psiphonTunnelInstance{channelID: channelID, status: "starting", socksPort: 1000, connectedCh: make(chan struct{})}
	current := &psiphonTunnelInstance{channelID: channelID, status: "connected", tunnelCount: 2, egressIP: "198.51.100.1"}
	psiphonMu.Lock()
	prior := psiphonInstances[channelID]
	psiphonInstances[channelID] = current
	psiphonMu.Unlock()
	t.Cleanup(func() {
		psiphonMu.Lock()
		if prior == nil {
			delete(psiphonInstances, channelID)
		} else {
			psiphonInstances[channelID] = prior
		}
		psiphonMu.Unlock()
	})
	for _, notice := range []struct {
		kind string
		data map[string]any
	}{
		{"ListeningSocksProxyPort", map[string]any{"port": float64(2000)}},
		{"Tunnels", map[string]any{"count": float64(0)}},
		{"ClientRegion", map[string]any{"region": "US"}},
		{"EstablishTunnelTimeout", nil},
		{"Alert", map[string]any{"message": "obsolete error"}},
	} {
		old.handleNotice(notice.kind, notice.data)
	}
	assert.Equal(t, 1000, old.socksPort)
	assert.Equal(t, "starting", old.status)
	assert.Empty(t, old.region)
	assert.Empty(t, old.lastError)
	assert.Equal(t, "connected", current.status)
	assert.Equal(t, "198.51.100.1", current.egressIP)
	current.handleNotice("EstablishTunnelTimeout", nil)
	assert.Equal(t, "connected", current.status)
	schedulePsiphonAutoRecovery(channelID, current)
	assert.False(t, current.recoveryQueued)
	select {
	case <-old.connectedCh:
		require.Fail(t, "obsolete instance signaled readiness")
	default:
	}
}
