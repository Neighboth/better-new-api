package model

import (
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDeleteUserArchivesUsernameWithOpaqueSuffix(t *testing.T) {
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
	require.NotEqual(t, "predictable-user", archived.Username)
	assert.Regexp(t, regexp.MustCompile(`^predictable-user_del_[A-Za-z0-9]{12}$`), archived.Username)
	assert.NotContains(t, archived.Username, "_del_"+strconv.Itoa(user.Id)+"_")
	// A random token may start with the ID's digits; reject the old full
	// deterministic name, not a valid prefix of an opaque token.
	assert.NotEqual(t, user.Username+"_del_"+strconv.Itoa(user.Id), archived.Username)
	assert.NotEqual(t, user.Username+"_del_"+strconv.FormatInt(time.Now().Unix(), 10), archived.Username)
}

func TestReleaseSoftDeletedUsernameAlsoUsesOpaqueSuffix(t *testing.T) {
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
	assert.Regexp(t, regexp.MustCompile(`^legacy-deleted-user_del_[A-Za-z0-9]{12}$`), archived.Username)
	assert.NotEqual(t, user.Username+"_del_"+strconv.Itoa(user.Id), archived.Username)
}
