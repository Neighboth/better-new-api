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

func setupMailLogDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&User{}, &Log{}))
	previousDB, previousLogDB := DB, LOG_DB
	DB, LOG_DB = db, db
	t.Cleanup(func() { DB, LOG_DB = previousDB, previousLogDB })
	return db
}

func TestRecordMailDeliveryWritesSecretFreeUsageLogReadableAfterUserDeletion(t *testing.T) {
	db := setupMailLogDB(t)
	user := User{Username: "mail-user", Email: "mail-user@example.test", Password: "must-not-leak", Role: common.RoleCommonUser, Group: "default"}
	require.NoError(t, db.Create(&user).Error)

	RecordMailDelivery(common.MailDeliveryEvent{
		Kind:       "password_reset",
		Recipient:  "mail-user@example.test",
		UserID:     user.Id,
		IP:         "203.0.113.9",
		Success:    false,
		ErrorClass: "smtp_535",
	})

	var entry Log
	require.NoError(t, db.Where("type = ?", LogTypeMail).First(&entry).Error)
	assert.Equal(t, user.Id, entry.UserId)
	assert.Equal(t, "mail-user", entry.Username)
	assert.Equal(t, "203.0.113.9", entry.Ip)
	assert.Contains(t, entry.Content, "password_reset")
	assert.Contains(t, entry.Content, "failed")
	assert.Contains(t, entry.Content, "smtp_535")
	assert.NotContains(t, entry.Content, "must-not-leak")
	assert.NotContains(t, entry.Content, "token")

	require.NoError(t, db.Delete(&user).Error)
	logs, total, err := GetUserLogs(user.Id, LogTypeMail, 0, 0, "", "", 0, 10, "", "", "")
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, logs, 1)
	assert.Equal(t, LogTypeMail, logs[0].Type)
	assert.Contains(t, logs[0].Other, `"kind":"password_reset"`, "metadata is stored in Other for rendering")
	assert.Contains(t, logs[0].Other, `"status":"failed"`)
}

func TestRecordMailDeliveryResolvesRecipientToUserAndReportsSent(t *testing.T) {
	db := setupMailLogDB(t)
	user := User{Username: "lookup-user", Email: "lookup@example.test", Role: common.RoleCommonUser, Group: "default"}
	require.NoError(t, db.Create(&user).Error)

	RecordMailDelivery(common.MailDeliveryEvent{Kind: "verification", Recipient: "lookup@example.test", Success: true})

	var entry Log
	require.NoError(t, db.Where("type = ?", LogTypeMail).First(&entry).Error)
	assert.Equal(t, user.Id, entry.UserId)
	assert.Equal(t, "lookup-user", entry.Username)
	assert.Contains(t, entry.Content, "verification")
	assert.Contains(t, entry.Content, "sent")
	assert.NotContains(t, entry.Content, "failed")
}
