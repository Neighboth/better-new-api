package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestCleanupStaleTopUpsRemovesOnlyOldUnsuccessfulRows(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&TopUp{}))
	previous := DB
	DB = db
	t.Cleanup(func() { DB = previous })

	now := common.GetTimestamp()
	cutoff := now - 3*24*3600
	rows := []TopUp{
		{UserId: 1, TradeNo: "old-pending", Status: common.TopUpStatusPending, CreateTime: cutoff - 10},
		{UserId: 1, TradeNo: "old-failed", Status: common.TopUpStatusFailed, CreateTime: cutoff - 10},
		{UserId: 1, TradeNo: "old-expired", Status: common.TopUpStatusExpired, CreateTime: cutoff - 10},
		{UserId: 1, TradeNo: "old-success", Status: common.TopUpStatusSuccess, CreateTime: cutoff - 10},
		{UserId: 1, TradeNo: "recent-pending", Status: common.TopUpStatusPending, CreateTime: cutoff + 10},
		{UserId: 2, TradeNo: "other-old-pending", Status: common.TopUpStatusPending, CreateTime: cutoff - 10},
	}
	require.NoError(t, db.Create(&rows).Error)

	deleted, err := CleanupStaleTopUps(1, cutoff)
	require.NoError(t, err)
	assert.EqualValues(t, 3, deleted)

	var remaining []TopUp
	require.NoError(t, db.Order("trade_no ASC").Find(&remaining).Error)
	names := make([]string, 0, len(remaining))
	for _, row := range remaining {
		names = append(names, row.TradeNo)
	}
	assert.ElementsMatch(t, []string{
		"old-success", "recent-pending", "other-old-pending",
	}, names)

	allDeleted, err := CleanupStaleTopUps(0, cutoff)
	require.NoError(t, err)
	assert.EqualValues(t, 1, allDeleted, "admin cleanup removes other users' stale rows too")
}
