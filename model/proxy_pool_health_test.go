package model

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestProxySourceRefreshPreservesHealthAndManualDisable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	old := DB
	DB = db
	t.Cleanup(func() { DB = old; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&ProxyPoolProxy{}))
	rows := []ProxyPoolProxy{
		{URL: "http://proxy.example:8080", Enabled: false, Name: "operator", LastTestStatus: "ok", EgressIP: "8.8.8.8"},
		{URL: "http://proxy.example:8080", Enabled: true, LastTestStatus: "fail"},
		{URL: "http://other.example:8080", Enabled: true, SourceName: "untouched"},
	}
	require.NoError(t, db.Create(&rows).Error)
	seen, added, err := ImportProxySourceBatch(context.Background(), "sweep-1", []ProxyPoolProxy{{URL: rows[0].URL, Enabled: true, SourceName: "feed", ProxyProtocol: "http"}})
	require.NoError(t, err)
	assert.Equal(t, 1, seen)
	assert.Zero(t, added)
	var refreshed []ProxyPoolProxy
	require.NoError(t, db.Order("id").Find(&refreshed).Error)
	require.Len(t, refreshed, 3)
	assert.False(t, refreshed[0].Enabled)
	assert.Equal(t, "operator", refreshed[0].Name)
	assert.Equal(t, "8.8.8.8", refreshed[0].EgressIP)
	assert.Equal(t, "ok", refreshed[0].LastTestStatus)
	assert.Equal(t, "feed", refreshed[0].SourceName)
	assert.Equal(t, "feed", refreshed[1].SourceName)
	assert.Equal(t, "untouched", refreshed[2].SourceName)
	seen, added, err = ImportProxySourceBatch(context.Background(), "sweep-1", []ProxyPoolProxy{{URL: rows[0].URL, SourceName: "feed"}})
	require.NoError(t, err)
	assert.Zero(t, seen)
	assert.Zero(t, added)

	stale := refreshed[1]
	stale.LastTestStatus = "ok"
	require.NoError(t, db.Model(&ProxyPoolProxy{}).Where("id = ?", stale.Id).Update("enabled", false).Error)
	assert.ErrorContains(t, SaveProxyHealth(&stale, false), "changed during health check")
	var current ProxyPoolProxy
	require.NoError(t, db.First(&current, stale.Id).Error)
	assert.False(t, current.Enabled)
	assert.Equal(t, "fail", current.LastTestStatus)
	current.AutoDisabled = true
	require.NoError(t, db.Save(&current).Error)
	current.LastTestStatus = "ok"
	require.NoError(t, SaveProxyHealth(&current, true))
	require.NoError(t, db.First(&current, stale.Id).Error)
	assert.True(t, current.Enabled)
	assert.False(t, current.AutoDisabled)
	require.NoError(t, db.Delete(&current).Error)
	assert.Error(t, SaveProxyHealth(&current, true))
}
