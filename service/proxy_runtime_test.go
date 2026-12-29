package service

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVPNGateReadinessRequiresTrafficProbeAndIgnoresProxyCooldown(t *testing.T) {
	m := NewVPNGateManager()
	m.slots = map[int]*vpngateTunnelSlot{
		0: {index: 0, status: "connected", proxyURL: "vpngate://unprobed", latencyMs: 1},
		1: {index: 1, status: "connected", proxyURL: "vpngate://ready", egressIP: "198.51.100.1", latencyMs: 50, lastProbed: time.Now()},
		2: {index: 2, status: "connected", proxyURL: "vpngate://cooled", egressIP: "198.51.100.2", latencyMs: 20, lastProbed: time.Now()},
	}
	proxy429Cooldown.Store("vpngate://cooled", time.Now().Add(time.Minute))
	t.Cleanup(func() { proxy429Cooldown.Delete("vpngate://cooled") })
	st := m.Status()
	assert.Equal(t, 2, st.ActiveSlots, "an observed 429 must not hide a probed slot from the active count")
	assert.Equal(t, int64(0), st.Slots[0].CooldownSec)
	sel, ok := m.AcquireTunnel(nil)
	require.True(t, ok)
	assert.Equal(t, "vpngate://cooled", sel.ProxyURL)
	sel.Release()
}

func TestVPNGateWatchdogProbesAssignedAnonymousChannelsAndReplacesOn429(t *testing.T) {
	healthTestDB(t)
	m := NewVPNGateManager()
	m.targetSlots = 1
	m.servers = []VPNGateServer{
		{IP: "203.0.113.2", HostName: "old", NumVpnSessions: 1, Ping: 10},
		{IP: "203.0.113.3", HostName: "fresh", NumVpnSessions: 1, Ping: 20},
	}
	m.slots = map[int]*vpngateTunnelSlot{
		0: {
			index: 0, status: "connected", proxyURL: "vpngate://slot-0",
			egressIP: "198.51.100.10", latencyMs: 20, lastProbed: time.Now().Add(-2 * time.Minute),
			server: m.servers[0],
		},
	}
	m.prober = func(_ context.Context, proxyURL string) (int64, string, error) {
		if proxyURL == "vpngate://slot-0" {
			return 20, "198.51.100.10", nil
		}
		return 25, "198.51.100.11", nil
	}
	var launches []string
	m.launcher = func(_ context.Context, _ int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
		launches = append(launches, srv.IP)
		return "vpngate://new-" + srv.IP, 0, nil, nil
	}
	var anonProbes atomic.Int32
	m.unified429Prober = func(_ context.Context, proxyURL string) (int, time.Time) {
		anonProbes.Add(1)
		if proxyURL == "vpngate://slot-0" {
			return 77, time.Now().Add(time.Minute)
		}
		return 0, time.Time{}
	}

	m.RunHealthWatchdog(context.Background())

	assert.EqualValues(t, 1, anonProbes.Load())
	require.Equal(t, []string{"203.0.113.3"}, launches, "a slot whose anonymous target returns 429 must rotate to another relay")
	assert.Equal(t, 1, m.Status().ActiveSlots)
	events, err := model.ListProxyPoolEvents(77, 5)
	require.NoError(t, err)
	require.NotEmpty(t, events)
	assert.Equal(t, "switch_429", events[0].Kind)
}

func TestPsiphonStatusOnlyReportsLiveObservations(t *testing.T) {
	const id = 98201
	inst := &psiphonTunnelInstance{status: "connected", tunnelCount: 3, egressIP: "192.0.2.7"}
	psiphonMu.Lock()
	psiphonInstances[id] = inst
	psiphonMu.Unlock()
	t.Cleanup(func() {
		psiphonMu.Lock()
		delete(psiphonInstances, id)
		psiphonMu.Unlock()
	})
	st := GetPsiphonStatus(id)
	assert.Equal(t, 3, st.TunnelCount)
	assert.Equal(t, "192.0.2.7", st.EgressIP)
	for _, status := range []string{"error", "reconnecting", "starting"} {
		psiphonMu.Lock()
		inst.status = status
		psiphonMu.Unlock()
		st = GetPsiphonStatus(id)
		assert.Zero(t, st.TunnelCount)
		assert.Empty(t, st.EgressIP)
	}
}

func TestVPNGateSlotsUseMeasuredLatencyOrderWithUnknownLast(t *testing.T) {
	m := NewVPNGateManager()
	m.slots = map[int]*vpngateTunnelSlot{
		0: {index: 0, status: "connected", proxyURL: "vpngate://slow", egressIP: "198.51.100.3", latencyMs: 80, lastProbed: time.Now()},
		1: {index: 1, status: "warming", latencyMs: 1},
		2: {index: 2, status: "connected", proxyURL: "vpngate://fast", egressIP: "198.51.100.4", latencyMs: 20, lastProbed: time.Now()},
	}
	st := m.Status()
	require.Len(t, st.Slots, 3)
	assert.Equal(t, []int{2, 0, 1}, []int{st.Slots[0].SlotIndex, st.Slots[1].SlotIndex, st.Slots[2].SlotIndex})
	assert.Zero(t, st.Slots[2].LatencyMs)
}

func TestVPNGateCapacityLeaseIsIdempotent(t *testing.T) {
	m := NewVPNGateManager()
	m.slots[0] = &vpngateTunnelSlot{status: "connected", proxyURL: "vpngate://capacity", egressIP: "198.51.100.5", latencyMs: 20, lastProbed: time.Now(), inflight: 3}
	sel, ok := m.AcquireTunnel(nil)
	require.True(t, ok)
	_, ok = m.AcquireTunnel(nil)
	assert.False(t, ok)
	sel.Release()
	sel.Release()
	assert.Equal(t, 3, m.Status().Slots[0].Inflight)
}

func TestPsiphonStatusReportsOnlyObservedDistinctExits(t *testing.T) {
	const id = 98202
	inst := &psiphonTunnelInstance{
		status:      "connected",
		tunnelCount: 3,
		egressIPs:   []string{"192.0.2.7", "198.51.100.4", "203.0.113.9"},
	}
	psiphonMu.Lock()
	psiphonInstances[id] = inst
	psiphonMu.Unlock()
	t.Cleanup(func() {
		psiphonMu.Lock()
		delete(psiphonInstances, id)
		psiphonMu.Unlock()
	})
	st := GetPsiphonStatus(id)
	require.Len(t, st.Exits, 3)
	assert.Equal(t, "192.0.2.7", st.EgressIP)
	assert.Equal(t, "198.51.100.4", st.Exits[1].EgressIP)
	assert.Equal(t, "203.0.113.9", st.Exits[2].EgressIP)
	assert.Equal(t, 2, st.Exits[2].Index)

	psiphonMu.Lock()
	recordPsiphonExitLocked(inst, "203.0.113.9", 45)
	recordPsiphonExitLocked(inst, "192.0.2.99", 78)
	require.Len(t, inst.egressIPs, 3)
	psiphonMu.Unlock()

	psiphonMu.Lock()
	inst.tunnelCount = 2
	status := inst.runtimeStatusLocked()
	psiphonMu.Unlock()
	require.Len(t, status.Exits, 2)
	assert.Equal(t, 2, status.TunnelCount)
}

func TestVPNGateWatchdogProbesConnectedSlotsInBoundedBatches(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 8
	m.slots = map[int]*vpngateTunnelSlot{}
	staleAt := time.Now().Add(-2 * time.Minute)
	for i := 0; i < 8; i++ {
		m.slots[i] = &vpngateTunnelSlot{
			index: i, status: "connected", proxyURL: fmt.Sprintf("vpngate://slot-%d", i),
			egressIP: fmt.Sprintf("198.51.100.%d", 10+i), latencyMs: 20,
			lastProbed: staleAt, server: VPNGateServer{IP: fmt.Sprintf("203.0.113.%d", 10+i)},
		}
	}
	var inFlight, maxInFlight, probed atomic.Int32
	m.prober = func(_ context.Context, proxyURL string) (int64, string, error) {
		current := inFlight.Add(1)
		for {
			peak := maxInFlight.Load()
			if current <= peak || maxInFlight.CompareAndSwap(peak, current) {
				break
			}
		}
		probed.Add(1)
		inFlight.Add(-1)
		var idx int
		idx, err := strconv.Atoi(strings.TrimPrefix(proxyURL, "vpngate://slot-"))
		if err != nil {
			return 0, "", err
		}
		return 24, fmt.Sprintf("198.51.100.%d", 10+idx), nil
	}

	m.RunHealthWatchdog(context.Background())

	assert.EqualValues(t, 8, probed.Load())
	assert.LessOrEqual(t, maxInFlight.Load(), int32(vpngateMaxConcurrentProbes))
	assert.Equal(t, 8, m.Status().ActiveSlots)
}

func TestVPNGateWatchdogCapsSlotReplacementsPerPass(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 8
	m.servers = make([]VPNGateServer, 0, 16)
	for i := 0; i < 16; i++ {
		m.servers = append(m.servers, VPNGateServer{
			IP: fmt.Sprintf("203.0.113.%d", 10+i), HostName: fmt.Sprintf("node-%d", i),
			NumVpnSessions: 1, Ping: 10, OVPNConfig: "x",
		})
	}
	staleAt := time.Now().Add(-2 * time.Minute)
	m.slots = map[int]*vpngateTunnelSlot{}
	for i := 0; i < 8; i++ {
		m.slots[i] = &vpngateTunnelSlot{
			index: i, status: "connected", proxyURL: fmt.Sprintf("vpngate://old-%d", i),
			egressIP: fmt.Sprintf("198.51.100.%d", 10+i), latencyMs: 20,
			lastProbed: staleAt, probeFailures: 1, server: m.servers[i],
		}
	}
	var launches atomic.Int32
	m.launcher = func(_ context.Context, _ int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
		launches.Add(1)
		return "vpngate://new-" + srv.IP, 0, nil, nil
	}
	m.prober = func(_ context.Context, proxyURL string) (int64, string, error) {
		if strings.HasPrefix(proxyURL, "vpngate://new-") {
			octet, err := strconv.Atoi(strings.TrimPrefix(proxyURL, "vpngate://new-203.0.113."))
			if err != nil {
				return 0, "", err
			}
			return 25, fmt.Sprintf("198.51.100.%d", 100+octet), nil
		}
		return 0, "", context.DeadlineExceeded
	}

	m.RunHealthWatchdog(context.Background())
	assert.EqualValues(t, vpngateMaxReplacementsPerWatchdog, launches.Load(), "one watchdog pass must not replace the whole pool at once")
	assert.Equal(t, 8, m.Status().ActiveSlots)

	m.RunHealthWatchdog(context.Background())
	assert.EqualValues(t, 2*vpngateMaxReplacementsPerWatchdog, launches.Load())
	assert.Equal(t, 8, m.Status().ActiveSlots)
}

func TestVPNGateWatchdogToleratesOneProbeErrorBeforeReplacing(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 1
	m.servers = []VPNGateServer{
		{IP: "203.0.113.1", HostName: "one", NumVpnSessions: 1, Ping: 10, OVPNConfig: "x"},
		{IP: "203.0.113.2", HostName: "two", NumVpnSessions: 2, Ping: 20, OVPNConfig: "y"},
	}
	var launches []string
	m.launcher = func(_ context.Context, _ int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
		launches = append(launches, srv.IP)
		return "vpngate://" + srv.IP, 0, nil, nil
	}
	m.prober = func(_ context.Context, proxyURL string) (int64, string, error) {
		return 20, "198.51.100.1", nil
	}
	slot := m.startSlot(0, m.servers[0])
	require.Equal(t, "connected", slot.status)

	m.prober = func(_ context.Context, proxyURL string) (int64, string, error) {
		if strings.Contains(proxyURL, "203.0.113.1") {
			return 0, "", context.DeadlineExceeded
		}
		return 25, "198.51.100.2", nil
	}
	m.mu.Lock()
	slot.lastProbed = time.Now().Add(-2 * time.Minute)
	m.mu.Unlock()
	m.RunHealthWatchdog(context.Background())
	st := m.Status()
	require.Equal(t, 1, st.ActiveSlots)
	require.Len(t, launches, 1, "first probe error must keep the live slot")

	m.RunHealthWatchdog(context.Background())
	st = m.Status()
	require.Equal(t, 1, st.ActiveSlots)
	require.Len(t, launches, 2, "second consecutive error replaces only this slot")
	assert.Equal(t, "203.0.113.2", m.slots[0].server.IP)
}

func TestVPNGateReplaceWithoutCandidateDoesNotDegradeLiveSlot(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 1
	m.servers = nil
	m.slots[0] = &vpngateTunnelSlot{
		index: 0, status: "connected", proxyURL: "vpngate://only", egressIP: "198.51.100.7", latencyMs: 20,
		lastProbed: time.Now(), server: VPNGateServer{IP: "203.0.113.1"},
	}
	replaced := m.ReplaceSlot(0, "test")
	assert.Nil(t, replaced)
	m.mu.Lock()
	slot := m.slots[0]
	m.mu.Unlock()
	require.NotNil(t, slot)
	assert.Equal(t, "connected", slot.status)
	assert.False(t, slot.replacing)
	assert.Equal(t, "vpngate://only", slot.proxyURL)
	assert.Equal(t, 1, m.Status().ActiveSlots)
}

func TestPauseUnifiedTunnelRemovesLiveInstance(t *testing.T) {
	const id = 98203
	psiphonMu.Lock()
	psiphonInstances[id] = &psiphonTunnelInstance{status: "connected", tunnelCount: 1, socksPort: 12345}
	psiphonMu.Unlock()
	PauseUnifiedTunnelForChannel(id)
	psiphonMu.Lock()
	_, exists := psiphonInstances[id]
	psiphonMu.Unlock()
	assert.False(t, exists)
}

func TestVPNGateFreshSlotLeaseIsIdempotent(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 1
	m.servers = []VPNGateServer{{IP: "192.0.2.1"}}
	m.launcher = func(context.Context, int, VPNGateServer) (string, int, *exec.Cmd, error) {
		return "vpngate://fresh-lease", 0, nil, nil
	}
	m.prober = func(context.Context, string) (int64, string, error) { return 20, "198.51.100.20", nil }
	fresh, ok := m.SpinUpFreshUntestedTunnel(nil)
	require.True(t, ok)
	another, ok := m.AcquireTunnel(nil)
	require.True(t, ok)
	defer another.Release()
	fresh.Release()
	fresh.Release()
	assert.Equal(t, 1, m.Status().Slots[0].Inflight)
}

func TestVPNGateFreshTunnelDoesNotReplaceLeasedSlot(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 1
	m.servers = []VPNGateServer{{IP: "192.0.2.2"}}
	m.slots[0] = &vpngateTunnelSlot{
		index: 0, status: "connected", proxyURL: "vpngate://busy", inflight: vpngateMaxInflightPerSlot,
		lastProbed: time.Now(), egressIP: "198.51.100.8",
	}
	m.launcher = func(context.Context, int, VPNGateServer) (string, int, *exec.Cmd, error) {
		return "vpngate://replacement", 0, nil, nil
	}
	m.prober = func(context.Context, string) (int64, string, error) { return 10, "198.51.100.10", nil }

	selection, ok := m.SpinUpFreshUntestedTunnel(map[string]bool{"vpngate://busy": true})
	assert.False(t, ok)
	assert.Nil(t, selection)
	status := m.Status()
	require.Len(t, status.Slots, 1)
	assert.Equal(t, "vpngate://busy", status.Slots[0].ProxyURL)
	assert.Equal(t, vpngateMaxInflightPerSlot, status.Slots[0].Inflight)
}
