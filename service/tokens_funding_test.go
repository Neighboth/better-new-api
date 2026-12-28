package service

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTokensFundingSettleClampsAndBlocksNextPreConsume(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&model.User{}))
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })

	user := &model.User{Username: "tokens-funding", AffCode: "tf", TokensBalance: 40}
	require.NoError(t, model.DB.Create(user).Error)

	funding := &TokensFunding{userId: user.Id}
	require.NoError(t, funding.PreConsume(10))
	bal, err := model.GetUserTokens(user.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 30, bal)

	// A larger actual charge must not drive the balance negative.
	require.NoError(t, funding.Settle(200))
	bal, err = model.GetUserTokens(user.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 0, bal)

	err = funding.PreConsume(10)
	require.ErrorIs(t, err, ErrInsufficientTokens)

	// Refund must restore only what was actually consumed.
	require.NoError(t, funding.Refund())
	bal, err = model.GetUserTokens(user.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 40, bal)
}
