package service

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const unifiedTunnelMaintenanceInterval = 30 * time.Second

var unifiedTunnelMaintenanceOnce sync.Once

// StartUnifiedTunnelMaintenance runs throughout the process lifetime, including
// before any dashboard or relay request arrives after a restart.
func StartUnifiedTunnelMaintenance() {
	unifiedTunnelMaintenanceOnce.Do(func() {
		go func() {
			maintainer := &unifiedTunnelMaintainer{batchSize: model.ManagedTunnelStateBatchSize}
			ticker := time.NewTicker(unifiedTunnelMaintenanceInterval)
			defer ticker.Stop()
			for {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				err := maintainer.reconcile(ctx)
				cancel()
				if err != nil {
					common.SysError("managed tunnel background reconciliation failed: " + err.Error())
				}
				<-ticker.C
			}
		}()
	})
}

// unifiedTunnelMaintainer restores persisted assignments without relying on
// requests to the proxy-pool status page. resume starts the network transports.
type unifiedTunnelMaintainer struct {
	afterChannelID int
	batchSize      int
	resume         func(int)
}

func (m *unifiedTunnelMaintainer) reconcile(ctx context.Context) error {
	batchSize := m.batchSize
	if batchSize <= 0 || batchSize > model.ManagedTunnelStateBatchSize {
		batchSize = model.ManagedTunnelStateBatchSize
	}
	// Runtime transports can outlive a deleted channel or removed assignment.
	// Revalidate them every pass, not only when their startup page is visited.
	running := make(map[int]bool)
	psiphonMu.Lock()
	for id := range psiphonInstances {
		running[id] = true
	}
	psiphonMu.Unlock()
	warpMu.Lock()
	for id := range warpInstances {
		running[id] = true
	}
	warpMu.Unlock()
	defaultVPNGateManager.mu.Lock()
	for id := range defaultVPNGateManager.activeChannels {
		running[id] = true
	}
	defaultVPNGateManager.mu.Unlock()
	ids := make([]int, 0, len(running))
	for id := range running {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for start := 0; start < len(ids); start += model.ManagedTunnelStateBatchSize {
		end := min(start+model.ManagedTunnelStateBatchSize, len(ids))
		states, err := model.ManagedTunnelStatesForChannels(ctx, ids[start:end])
		if err != nil {
			return err
		}
		eligible := make(map[int]bool, len(states))
		for _, state := range states {
			eligible[state.ChannelID] = state.Runnable()
		}
		for _, id := range ids[start:end] {
			if !eligible[id] {
				PauseUnifiedTunnelForChannel(id)
			}
		}
	}

	states, err := model.ListManagedTunnelStates(ctx, m.afterChannelID, batchSize)
	if err != nil {
		return err
	}
	for _, state := range states {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !state.Runnable() {
			PauseUnifiedTunnelForChannel(state.ChannelID)
		} else if m.resume != nil {
			m.resume(state.ChannelID)
		} else {
			defaultVPNGateManager.Start(state.ChannelID)
			warmWarpForChannel(state.ChannelID)
			warmPsiphonForChannel(state.ChannelID)
		}
		m.afterChannelID = state.ChannelID
	}
	if len(states) < batchSize {
		m.afterChannelID = 0
	}
	return nil
}
