package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDisabledChannelPausesTunnelWithoutDeletingAssignment(t *testing.T) {
	previousDB := model.DB
	previousMemoryCache := common.MemoryCacheEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	model.DB = db
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		model.DB = previousDB
		common.MemoryCacheEnabled = previousMemoryCache
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ProxyPoolChannelPsiphon{}))

	const channelID = 98204
	channel := model.Channel{
		Id:     channelID,
		Name:   "disabled-ohvcloud",
		Type:   constant.ChannelTypeOHVCloudAnon,
		Status: common.ChannelStatusManuallyDisabled,
		Group:  "default",
	}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, db.Create(&model.ProxyPoolChannelPsiphon{
		ChannelId: channelID,
		Enabled:   true,
		Status:    "connected",
		Region:    "US",
		EgressIP:  "192.0.2.40",
	}).Error)

	psiphonMu.Lock()
	psiphonInstances[channelID] = &psiphonTunnelInstance{
		channelID: channelID, status: "connected", tunnelCount: 2, socksPort: 41000,
		egressIPs: []string{"192.0.2.40", "192.0.2.41"},
	}
	psiphonMu.Unlock()
	t.Cleanup(func() {
		psiphonMu.Lock()
		delete(psiphonInstances, channelID)
		psiphonMu.Unlock()
	})

	st := GetPsiphonStatus(channelID)
	assert.Equal(t, "channel_disabled", st.Status)
	assert.Empty(t, st.Exits)
	assert.Zero(t, st.TunnelCount)
	psiphonMu.Lock()
	_, live := psiphonInstances[channelID]
	psiphonMu.Unlock()
	assert.False(t, live, "live tunnel runtime must stop for a disabled channel")
	assert.True(t, model.IsChannelPsiphonEnabled(channelID), "pausing must retain the persisted assignment")

	selection, ok := AcquireUnifiedAnonTunnel(channelID, nil)
	assert.False(t, ok)
	assert.Nil(t, selection)
}
