package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSetChannelPsiphonClearsObsoleteEgressOnReconnect(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previous := DB
	DB = db
	t.Cleanup(func() { DB = previous; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&ProxyPoolChannelPsiphon{}))
	require.NoError(t, SetChannelPsiphon(23, true, "US", "connected", "198.51.100.23", ""))
	require.NoError(t, SetChannelPsiphon(23, true, "US", "reconnecting", "", "pool empty"))
	var status ProxyPoolChannelPsiphon
	require.NoError(t, db.Where("channel_id = ?", 23).First(&status).Error)
	assert.Empty(t, status.EgressIP)
	assert.Equal(t, "reconnecting", status.Status)
	assert.Equal(t, "pool empty", status.LastError)
	assert.True(t, status.Enabled)
}
