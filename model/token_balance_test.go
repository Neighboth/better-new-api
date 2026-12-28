package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTokenBalanceSettlementClampsAtZeroAndStopsReservations(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&User{}))
	oldDB := DB
	DB = db
	t.Cleanup(func() { DB = oldDB })

	user := &User{Username: "token-pool", AffCode: "token-pool", TokensBalance: 100}
	require.NoError(t, DB.Create(user).Error)

	require.NoError(t, DecreaseUserTokens(user.Id, 30))
	bal, err := GetUserTokens(user.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 70, bal)

	// Settlement exceeding the remaining balance consumes only what is left.
	require.NoError(t, DecreaseUserTokens(user.Id, 500))
	bal, err = GetUserTokens(user.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 0, bal)

	reserved, err := TryReserveUserTokens(user.Id, 1)
	require.NoError(t, err)
	assert.False(t, reserved, "exhausted token balance must reject further requests")
}

func TestRepairNegativeTokenBalances(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&User{}))
	oldDB := DB
	DB = db
	t.Cleanup(func() { DB = oldDB })

	require.NoError(t, DB.Create(&[]User{
		{Username: "debtor", AffCode: "a", TokensBalance: -689355},
		{Username: "healthy", AffCode: "b", TokensBalance: 42},
	}).Error)

	repaired, err := RepairNegativeTokenBalances()
	require.NoError(t, err)
	assert.EqualValues(t, 1, repaired)

	var debtor, healthy User
	require.NoError(t, DB.Where("username = ?", "debtor").First(&debtor).Error)
	require.NoError(t, DB.Where("username = ?", "healthy").First(&healthy).Error)
	assert.EqualValues(t, 0, debtor.TokensBalance)
	assert.EqualValues(t, 42, healthy.TokensBalance)
}
