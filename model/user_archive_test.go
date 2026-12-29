package model

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUserArchiveRecordsScopeRetainedRowsAndExcludeCredentials(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "archive.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	old := DB
	DB = db
	t.Cleanup(func() { DB = old })
	for _, source := range userArchiveSources {
		require.NoError(t, db.AutoMigrate(source.entity))
	}
	secret := "never-export-credential"
	user := User{Id: 41, Username: "archive-owner", AffCode: "archive-owner", Password: secret, AccessToken: &secret, Setting: `{"language":"tr","billing_priority":["wallet"],"webhook_secret":"never-export-credential","bark_url":"https://push.invalid/never-export-credential"}`}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&User{Id: 42, Username: "other-account", AffCode: "other-account", Password: "other-password"}).Error)
	token := Token{UserId: 41, Key: secret, Name: "retained-key-settings", ModelLimits: "visible-model"}
	require.NoError(t, db.Create(&token).Error)
	require.NoError(t, db.Delete(&token).Error)
	require.NoError(t, db.Create(&NotebookDeployment{OwnerUserID: 42, Name: "foreign-deployment"}).Error)
	require.NoError(t, db.Create(&NotebookDeployment{OwnerUserID: 41, Name: "owned-deployment", ProxyToken: secret, CallbackToken: secret, Script: secret}).Error)
	ownedTicket := Ticket{UserId: 41, Title: "owned-ticket", GuestSessionKey: secret}
	foreignTicket := Ticket{UserId: 42, Title: "foreign-ticket"}
	require.NoError(t, db.Create(&ownedTicket).Error)
	require.NoError(t, db.Create(&foreignTicket).Error)
	require.NoError(t, db.Create(&TicketMessage{TicketId: ownedTicket.Id, UserId: 1, IsAdmin: true, Content: "owned-ticket-reply"}).Error)
	require.NoError(t, db.Create(&TicketMessage{TicketId: foreignTicket.Id, UserId: 41, Content: "foreign-ticket-reply"}).Error)
	var all strings.Builder
	err = WalkUserArchiveRecords(context.Background(), 41, func(_ string, row map[string]any) error {
		if row == nil {
			return nil
		}
		data, e := common.Marshal(row)
		all.Write(data)
		return e
	})
	require.NoError(t, err)
	assert.Contains(t, all.String(), "retained-key-settings")
	assert.Contains(t, all.String(), "owned-ticket-reply")
	assert.Contains(t, all.String(), "owned-deployment")
	assert.Contains(t, all.String(), `"language":"tr"`)
	for _, excluded := range []string{secret, "other-account", "foreign-deployment", "foreign-ticket", "foreign-ticket-reply"} {
		assert.NotContains(t, all.String(), excluded)
	}
}
