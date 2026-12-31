package service

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTunnelMaintenanceRestoresPersistedAssignmentsWithoutStatusRequests(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	channels := []model.Channel{
		{Id: 98401, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusEnabled},
		{Id: 98402, Type: constant.ChannelTypeOHVCloudAnon, Status: common.ChannelStatusEnabled},
		{Id: 98403, Type: constant.ChannelTypeOpenCode, Status: common.ChannelStatusEnabled},
	}
	require.NoError(t, db.Create(&channels).Error)
	assignments := []model.ProxyPoolChannelPsiphon{
		{ChannelId: 98401, Enabled: true},
		{ChannelId: 98402, Enabled: true},
		{ChannelId: 98403, Enabled: true},
	}
	require.NoError(t, db.Create(&assignments).Error)
	var resumed []int
	maintainer := &unifiedTunnelMaintainer{batchSize: 2, resume: func(id int) { resumed = append(resumed, id) }}

	require.NoError(t, maintainer.reconcile(t.Context()))
	assert.Equal(t, []int{98401, 98402}, resumed)
	require.NoError(t, maintainer.reconcile(t.Context()))
	assert.Equal(t, []int{98401, 98402, 98403}, resumed, "the next background cycle must continue beyond the bounded first batch")
}

func TestTunnelMaintenancePausesDisabledDeletedUnassignedAndNonAnonymousChannels(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	channels := []model.Channel{
		{Id: 98411, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusManuallyDisabled},
		{Id: 98413, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusEnabled},
		{Id: 98414, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled},
		{Id: 98415, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusEnabled},
	}
	require.NoError(t, db.Create(&channels).Error)
	assignments := []model.ProxyPoolChannelPsiphon{
		{ChannelId: 98411, Enabled: true},
		{ChannelId: 98412, Enabled: true}, // deleted channel
		{ChannelId: 98414, Enabled: true},
		{ChannelId: 98415, Enabled: false},
	}
	require.NoError(t, db.Create(&assignments).Error)
	previousManager := defaultVPNGateManager
	defaultVPNGateManager = NewVPNGateManager()
	t.Cleanup(func() { defaultVPNGateManager = previousManager })
	contexts := make(map[int]context.Context)
	for _, id := range []int{98411, 98412, 98413, 98414, 98415} {
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		contexts[id] = ctx
		warpMu.Lock()
		warpInstances[id] = &warpTunnelInstance{channelID: id, status: "starting", cancel: cancel}
		warpMu.Unlock()
		defaultVPNGateManager.activeChannels[id] = true
		t.Cleanup(func() { StopWarpForChannel(id) })
	}
	var resumed []int
	maintainer := &unifiedTunnelMaintainer{batchSize: 2, resume: func(id int) { resumed = append(resumed, id) }}

	require.NoError(t, maintainer.reconcile(t.Context()))

	assert.Empty(t, resumed)
	for id, ctx := range contexts {
		assert.ErrorIs(t, ctx.Err(), context.Canceled, "ineligible channel %d must stop even when its assignment is outside this scan batch", id)
	}
	assert.Empty(t, defaultVPNGateManager.activeChannels)
	var kept model.ProxyPoolChannelPsiphon
	require.NoError(t, db.Where("channel_id = ?", 98411).First(&kept).Error)
	assert.True(t, kept.Enabled, "pausing must retain an enabled assignment so re-enabling the channel restores it")
}

func TestTunnelMaintenanceOversizedBatchStillContinuesToTheNextPage(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	var channels []model.Channel
	var assignments []model.ProxyPoolChannelPsiphon
	for id := 98500; id <= 98500+model.ManagedTunnelStateBatchSize; id++ {
		channels = append(channels, model.Channel{Id: id, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusEnabled})
		assignments = append(assignments, model.ProxyPoolChannelPsiphon{ChannelId: id, Enabled: true})
	}
	require.NoError(t, db.Create(&channels).Error)
	require.NoError(t, db.Create(&assignments).Error)
	var resumed []int
	maintainer := &unifiedTunnelMaintainer{batchSize: 1000, resume: func(id int) { resumed = append(resumed, id) }}
	require.NoError(t, maintainer.reconcile(t.Context()))
	assert.Len(t, resumed, model.ManagedTunnelStateBatchSize)
	require.NoError(t, maintainer.reconcile(t.Context()))
	assert.Equal(t, 98500+model.ManagedTunnelStateBatchSize, resumed[len(resumed)-1], "clamping must not reset the cursor before the last assignment")
}

func TestPsiphonBackgroundWarmBacksOffAfterProvisionFailureAndRecovers(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	const id = 98701
	require.NoError(t, db.Create(&model.Channel{Id: id, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusEnabled}).Error)
	require.NoError(t, model.SetChannelPsiphon(id, true, "", "starting", "", ""))
	t.Cleanup(func() { PauseUnifiedTunnelForChannel(id) })
	priorProvision := provisionPsiphonRuntime
	t.Cleanup(func() { provisionPsiphonRuntime = priorProvision })
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		provisionPsiphonRuntime = func(context.Context) (string, error) {
			calls++
			return "", errors.New("fixture unavailable")
		}
		warmPsiphonForChannel(id)
		synctest.Wait()
		assert.Equal(t, 1, calls)
		warmPsiphonForChannel(id)
		synctest.Wait()
		assert.Equal(t, 1, calls, "dashboard and background polls must not retry a failed provision immediately")
		time.Sleep(5 * time.Minute)
		warmPsiphonForChannel(id)
		synctest.Wait()
		assert.Equal(t, 2, calls, "an exhausted transport must eventually recover without opening the dashboard")
	})
}

func TestPsiphonBackgroundWarmKeepsAnAlreadyReconnectingCore(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	const id = 98702
	require.NoError(t, db.Create(&model.Channel{Id: id, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusEnabled}).Error)
	require.NoError(t, model.SetChannelPsiphon(id, true, "", "reconnecting", "", ""))
	inst := &psiphonTunnelInstance{channelID: id, status: "reconnecting"}
	psiphonMu.Lock()
	psiphonInstances[id] = inst
	psiphonMu.Unlock()
	t.Cleanup(func() { PauseUnifiedTunnelForChannel(id) })
	priorProvision := provisionPsiphonRuntime
	t.Cleanup(func() { provisionPsiphonRuntime = priorProvision })
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		provisionPsiphonRuntime = func(context.Context) (string, error) {
			calls++
			return "", errors.New("unexpected restart")
		}
		warmPsiphonForChannel(id)
		synctest.Wait()
		assert.Zero(t, calls, "Psiphon's own reconnection must not be interrupted by maintenance")
	})
}

func TestVPNGateRepeatedSubscriptionsDoNotRefetchAnEmptyFeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		manager := NewVPNGateManager()
		manager.running = true // its existing runLoop owns refresh/recovery
		calls := 0
		manager.fetcher = func(context.Context) ([]VPNGateServer, error) {
			calls++
			return nil, errors.New("fixture feed unavailable")
		}
		manager.Start(98703)
		manager.Start(98704)
		synctest.Wait()
		assert.Zero(t, calls, "new subscriptions must not duplicate the shared refresh loop")
	})
}

func TestPsiphonRecoveryContinuesAfterExhaustingItsShortRetryBurst(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolChannelPsiphon{}))
	const id = 98705
	require.NoError(t, db.Create(&model.Channel{Id: id, Type: constant.ChannelTypeKiloCodeAnon, Status: common.ChannelStatusEnabled}).Error)
	require.NoError(t, model.SetChannelPsiphon(id, true, "", "error", "", "fixture failure"))
	inst := &psiphonTunnelInstance{channelID: id, status: "error"}
	psiphonMu.Lock()
	psiphonInstances[id] = inst
	psiphonMu.Unlock()
	psiphonRecoveryMu.Lock()
	psiphonRecoveryAttempts[id] = 3
	psiphonRecoveryMu.Unlock()
	t.Cleanup(func() {
		PauseUnifiedTunnelForChannel(id)
		psiphonRecoveryMu.Lock()
		delete(psiphonRecoveryAttempts, id)
		psiphonRecoveryMu.Unlock()
	})
	priorProvision := provisionPsiphonRuntime
	t.Cleanup(func() { provisionPsiphonRuntime = priorProvision })
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		provisionPsiphonRuntime = func(context.Context) (string, error) {
			calls++
			return "", errors.New("fixture failure")
		}
		schedulePsiphonAutoRecovery(id, inst)
		warmPsiphonForChannel(id)
		synctest.Wait()
		assert.Zero(t, calls, "an exhausted burst must wait rather than restarting on every maintenance pass")
		time.Sleep(5 * time.Minute)
		warmPsiphonForChannel(id)
		synctest.Wait()
		assert.Equal(t, 1, calls, "the long recovery interval must not permanently abandon an assigned tunnel")
	})
}
