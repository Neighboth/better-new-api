package service

import (
	"context"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"os/exec"
	"testing"
	"time"
)

func TestVPNGateReadinessRequiresTrafficProbeAndRespectsCooldown(t *testing.T) {
	m := NewVPNGateManager()
	m.slots = map[int]*vpngateTunnelSlot{
		0: {index: 0, status: "connected", proxyURL: "vpngate://unprobed", latencyMs: 1},
		1: {index: 1, status: "connected", proxyURL: "vpngate://ready", latencyMs: 50, lastProbed: time.Now()},
		2: {index: 2, status: "connected", proxyURL: "vpngate://cooled", latencyMs: 20, lastProbed: time.Now()},
	}
	proxy429Cooldown.Store("vpngate://cooled", time.Now().Add(time.Minute))
	t.Cleanup(func() { proxy429Cooldown.Delete("vpngate://cooled") })
	st := m.Status()
	assert.Equal(t, 1, st.ActiveSlots)
	sel, ok := m.AcquireTunnel(nil)
	require.True(t, ok)
	assert.Equal(t, "vpngate://ready", sel.ProxyURL)
	sel.Release()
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
		0: {index: 0, status: "connected", proxyURL: "vpngate://slow", latencyMs: 80, lastProbed: time.Now()},
		1: {index: 1, status: "warming", latencyMs: 1},
		2: {index: 2, status: "connected", proxyURL: "vpngate://fast", latencyMs: 20, lastProbed: time.Now()},
	}
	st := m.Status()
	require.Len(t, st.Slots, 3)
	assert.Equal(t, []int{2, 0, 1}, []int{st.Slots[0].SlotIndex, st.Slots[1].SlotIndex, st.Slots[2].SlotIndex})
	assert.Zero(t, st.Slots[2].LatencyMs)
}

func TestVPNGateCapacityLeaseIsIdempotent(t *testing.T) {
	m := NewVPNGateManager()
	m.slots[0] = &vpngateTunnelSlot{status: "connected", proxyURL: "vpngate://capacity", latencyMs: 20, lastProbed: time.Now(), inflight: 3}
	sel, ok := m.AcquireTunnel(nil)
	require.True(t, ok)
	_, ok = m.AcquireTunnel(nil)
	assert.False(t, ok)
	sel.Release()
	sel.Release()
	assert.Equal(t, 3, m.Status().Slots[0].Inflight)
}

func TestVPNGateFreshSlotLeaseIsIdempotent(t *testing.T) {
	m := NewVPNGateManager()
	m.targetSlots = 1
	m.servers = []VPNGateServer{{IP: "192.0.2.1"}}
	m.launcher = func(context.Context, int, VPNGateServer) (string, int, *exec.Cmd, error) {
		return "vpngate://fresh-lease", 0, nil, nil
	}
	m.prober = func(context.Context, string) (int64, error) { return 20, nil }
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
		lastProbed: time.Now(),
	}
	m.launcher = func(context.Context, int, VPNGateServer) (string, int, *exec.Cmd, error) {
		return "vpngate://replacement", 0, nil, nil
	}
	m.prober = func(context.Context, string) (int64, error) { return 10, nil }

	selection, ok := m.SpinUpFreshUntestedTunnel(map[string]bool{"vpngate://busy": true})
	assert.False(t, ok)
	assert.Nil(t, selection)
	status := m.Status()
	require.Len(t, status.Slots, 1)
	assert.Equal(t, "vpngate://busy", status.Slots[0].ProxyURL)
	assert.Equal(t, vpngateMaxInflightPerSlot, status.Slots[0].Inflight)
}
