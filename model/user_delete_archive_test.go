package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDeleteUserPreservesOriginalUsernameAndReleasesLogin(t *testing.T) {
	setupUserUpdateTestState(t)
	user := User{
		Username: "predictable-user",
		Password: "password",
		Status:   common.UserStatusEnabled,
		Role:     common.RoleCommonUser,
		Group:    "default",
		AffCode:  "delete-archive-aff",
	}
	require.NoError(t, DB.Create(&user).Error)
	require.NotZero(t, user.Id)
	require.NoError(t, user.Delete())

	var archived User
	require.NoError(t, DB.Unscoped().First(&archived, user.Id).Error)
	assert.Equal(t, "predictable-user", archived.Username)
	assert.True(t, archived.DeletedAt.Valid)
	users, total, err := SearchUsers("predictable-user", "", nil, nil, 0, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, total, "archived identity remains searchable by administrators")
	assert.Equal(t, archived.Id, users[0].Id)
	replacement := User{Username: "predictable-user", Password: "password", AffCode: "replacement-aff"}
	require.NoError(t, DB.Create(&replacement).Error)
	assert.NotEqual(t, user.Id, replacement.Id)
	duplicate := User{Username: replacement.Username, Password: "password", AffCode: "duplicate-aff"}
	assert.Error(t, DB.Create(&duplicate).Error, "active usernames remain unique")
}

func TestReleaseSoftDeletedUsernamePreservesKnownOriginal(t *testing.T) {
	setupUserUpdateTestState(t)
	user := User{
		Username: "legacy-deleted-user",
		Password: "password",
		Status:   common.UserStatusEnabled,
		Role:     common.RoleCommonUser,
		Group:    "default",
		AffCode:  "release-archive-aff",
	}
	require.NoError(t, DB.Create(&user).Error)
	require.NoError(t, DB.Exec("UPDATE users SET deleted_at = ? WHERE id = ?", time.Now(), user.Id).Error)

	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return ReleaseSoftDeletedUsername(tx, user.Username)
	}))

	var archived User
	require.NoError(t, DB.Unscoped().First(&archived, user.Id).Error)
	assert.Equal(t, "legacy-deleted-user", archived.Username)
	replacement := User{Username: user.Username, Password: "password", AffCode: "legacy-replacement-aff"}
	require.NoError(t, DB.Create(&replacement).Error)
}

func TestArchivedUsernameMigrationIsIdempotentAndDoesNotGuessLegacyNames(t *testing.T) {
	setupUserUpdateTestState(t)
	legacy := User{Username: "truncated_del_legacy", Password: "password", AffCode: "legacy-migrate-aff"}
	require.NoError(t, DB.Create(&legacy).Error)
	require.NoError(t, DB.Delete(&legacy).Error)
	require.NoError(t, MigrateArchivedUsernames(DB))
	require.NoError(t, MigrateArchivedUsernames(DB))
	archived, err := GetUserProfileForAdmin(legacy.Id)
	require.NoError(t, err)
	assert.Equal(t, "truncated_del_legacy", archived.Username)
	var occupied int64
	require.NoError(t, DB.Unscoped().Model(&User{}).Where("id = ? AND username IS NOT NULL", legacy.Id).Count(&occupied).Error)
	assert.Zero(t, occupied)
}

func TestArchivedIdentitySurvivesMailAndDeepRiskProjections(t *testing.T) {
	setupUserUpdateTestState(t)
	require.NoError(t, DB.AutoMigrate(&Log{}, &UserIPActivity{}, &SuspiciousEvent{}))
	archived := User{Username: "known-original", Password: "password", Email: "different-localpart@example.test", AffCode: "projection-archived"}
	require.NoError(t, DB.Create(&archived).Error)
	require.NoError(t, archived.Delete())
	RecordMailDelivery(common.MailDeliveryEvent{UserID: archived.Id, Recipient: archived.Email, Kind: "admin", Success: true})
	var log Log
	require.NoError(t, DB.Where("user_id = ? AND type = ?", archived.Id, LogTypeMail).First(&log).Error)
	assert.Equal(t, "known-original", log.Username, "an archived audit name must not become the address local-part")

	invitee := User{Username: "new-invitee", Email: archived.Email, AffCode: "projection-invitee"}
	require.NoError(t, DB.Create(&invitee).Error)
	ObserveRegistrationForDeepRisk(invitee.Id, invitee.Username, invitee.Email, archived.Id, "203.0.113.212")
	var referral SuspiciousEvent
	require.NoError(t, DB.Where("user_id = ? AND event_type = ?", invitee.Id, SuspiciousEventReferralAbuse).First(&referral).Error)
	assert.Equal(t, fmt.Sprintf("known-original (#%d)", archived.Id), referral.RelatedUsernames)

	deepRiskMu.Lock()
	previousFailures := failedLoginByIP
	failedLoginByIP = map[string]*rollingEventWindow{}
	deepRiskMu.Unlock()
	t.Cleanup(func() { deepRiskMu.Lock(); failedLoginByIP = previousFailures; deepRiskMu.Unlock() })
	for range 5 {
		ObserveFailedLoginForAbuse(archived.Email, "203.0.113.213")
	}
	var failedLogin SuspiciousEvent
	require.NoError(t, DB.Where("user_id = ? AND event_type = ?", archived.Id, SuspiciousEventCredentialStuffing).First(&failedLogin).Error)
	assert.Equal(t, "known-original", failedLogin.Username)
}
