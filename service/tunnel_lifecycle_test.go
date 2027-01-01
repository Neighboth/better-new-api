package service

import (
	"context"
	"errors"
	"os/exec"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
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

func TestPsiphonUnexpectedProcessExitClearsTunnelStateAndBacksOffRecovery(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	const channelID = 98706
	require.NoError(t, db.Create(&model.Channel{Id: channelID, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusEnabled}).Error)
	require.NoError(t, model.SetChannelPsiphon(channelID, true, "US", "connected", "198.51.100.6", ""))
	inst := &psiphonTunnelInstance{
		channelID: channelID, region: "US", status: "connected", tunnelCount: 2,
		egressIP: "198.51.100.6", egressIPs: []string{"198.51.100.6", "198.51.100.7"},
		egressLatency: map[string]int64{"198.51.100.6": 10}, connectedCh: make(chan struct{}),
	}
	psiphonMu.Lock()
	psiphonInstances[channelID] = inst
	psiphonMu.Unlock()
	t.Cleanup(func() {
		PauseUnifiedTunnelForChannel(channelID)
		psiphonRecoveryMu.Lock()
		delete(psiphonRecoveryAttempts, channelID)
		psiphonRecoveryMu.Unlock()
	})
	priorProvision := provisionPsiphonRuntime
	t.Cleanup(func() { provisionPsiphonRuntime = priorProvision })
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		provisionPsiphonRuntime = func(context.Context) (string, error) {
			calls++
			return "", errors.New("fixture unavailable")
		}
		inst.handleProcessExit(t.Context(), errors.New("fixture process exited"))
		// Buffered telemetry can arrive after Wait returns for this same process.
		inst.handleNotice("Tunnels", map[string]any{"count": float64(2)})
		status := GetPsiphonStatus(channelID)
		assert.Equal(t, "error", status.Status)
		assert.Zero(t, status.TunnelCount)
		assert.Empty(t, status.EgressIP)
		assert.Empty(t, status.Exits)
		assert.Zero(t, inst.tunnelCount)
		assert.Empty(t, inst.egressIP)
		assert.Empty(t, inst.egressIPs)
		assert.Empty(t, inst.egressLatency)
		stored, err := model.GetChannelPsiphon(channelID)
		require.NoError(t, err)
		require.NotNil(t, stored)
		assert.Equal(t, "error", stored.Status)
		assert.Empty(t, stored.EgressIP)
		warmPsiphonForChannel(channelID)
		synctest.Wait()
		assert.Zero(t, calls, "an exited connected process must enter recovery backoff before maintenance retries")
		time.Sleep(5 * time.Second)
		warmPsiphonForChannel(channelID)
		synctest.Wait()
		assert.Equal(t, 1, calls, "the assigned channel must recover after its retry delay")
	})
}

func TestPsiphonExpectedOrObsoleteProcessExitPreservesCurrentTunnel(t *testing.T) {
	for _, scenario := range []string{"cancelled", "replaced", "removed"} {
		t.Run(scenario, func(t *testing.T) {
			const channelID = -91235
			inst := &psiphonTunnelInstance{
				channelID: channelID, status: "connected", tunnelCount: 2,
				egressIP: "198.51.100.8", egressIPs: []string{"198.51.100.8"},
				connectedCh: make(chan struct{}),
			}
			current := inst
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			switch scenario {
			case "cancelled":
				cancel()
			case "replaced":
				current = &psiphonTunnelInstance{channelID: channelID, status: "connected", tunnelCount: 1, egressIP: "198.51.100.9"}
			case "removed":
				current = nil
			}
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
			inst.handleProcessExit(ctx, errors.New("fixture process exited"))
			assert.Equal(t, "connected", inst.status)
			assert.Equal(t, 2, inst.tunnelCount)
			assert.Equal(t, "198.51.100.8", inst.egressIP)
			assert.False(t, inst.recoveryQueued)
			if current != nil && current != inst {
				assert.Equal(t, "connected", current.status)
				assert.Equal(t, 1, current.tunnelCount)
				assert.Equal(t, "198.51.100.9", current.egressIP)
				assert.False(t, current.recoveryQueued)
			}
		})
	}
}
