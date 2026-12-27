package model

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDiscordLinkedRelayTokenAutoProvisionsHiddenTokenOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	old := DB
	DB = db
	t.Cleanup(func() { DB = old; _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&User{}, &Token{}))
	require.NoError(t, db.Create(&User{Id: 5, Username: "linked", Status: common.UserStatusEnabled, DiscordId: "1234567890", Group: "default", AffCode: "a"}).Error)

	first, err := DiscordLinkedRelayToken("1234567890")
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Equal(t, 5, first.UserId)
	assert.Equal(t, "discord-bot:1234567890", first.Name)
	assert.True(t, first.UnlimitedQuota)
	assert.NotEmpty(t, first.Key)
	assert.False(t, strings.ContainsAny(first.Key, "- \t\r\n"))

	second, err := DiscordLinkedRelayToken("1234567890")
	require.NoError(t, err)
	assert.Equal(t, first.Id, second.Id)
	assert.Equal(t, first.Key, second.Key)

	// The automatic key never appears in the user's own API key list/count.
	tokens, err := GetAllUserTokens(5, 0, 20)
	require.NoError(t, err)
	assert.Empty(t, tokens)
	count, err := CountUserTokens(5)
	require.NoError(t, err)
	assert.Zero(t, count)

	// An unlinked identity cannot obtain a token.
	_, err = DiscordLinkedRelayToken("9999999999")
	assert.Error(t, err)
}
