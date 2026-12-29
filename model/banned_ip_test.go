package model

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupBannedIPTestDB(t *testing.T) {
	t.Helper()
	prevDB := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&BannedIP{}, &SuspiciousClusterAction{}))
	DB = db
	InvalidateBannedIPCache()
	t.Cleanup(func() {
		DB = prevDB
		InvalidateBannedIPCache()
	})
}

func TestNormalizeBannedIPCanonicalizesCIDRNetwork(t *testing.T) {
	assert.Equal(t, "203.0.113.0/24", NormalizeBannedIP("203.0.113.45/24"))
	assert.Equal(t, "198.51.100.7", NormalizeBannedIP(" 198.51.100.7 "))
	assert.Equal(t, "not-an-ip", NormalizeBannedIP("not-an-ip"))
}

func TestGetBannedIPFastMatchesAddressInsideBannedCIDR(t *testing.T) {
	setupBannedIPTestDB(t)

	_, err := BanIP("203.0.113.0/24", "bot subnet", 1, "admin")
	require.NoError(t, err)

	hit := GetBannedIPFast("203.0.113.77")
	require.NotNil(t, hit, "an address inside the banned /24 must be blocked")
	assert.Equal(t, "203.0.113.0/24", hit.IP)

	assert.Nil(t, GetBannedIPFast("198.51.100.77"), "addresses outside the banned /24 must stay allowed")

	found, err := GetBannedIP("203.0.113.200")
	require.NoError(t, err)
	assert.Equal(t, "203.0.113.0/24", found.IP)
}

func TestApplyClusterActionVisibilityHidesUntilRenewedActivity(t *testing.T) {
	setupBannedIPTestDB(t)

	accounts := []SuspiciousIPClusterAccount{
		{UserId: 7, Username: "seven"},
		{UserId: 9, Username: "nine"},
	}
	key := ClusterSignature(accounts)
	require.Equal(t, "u:7,9", key)

	actionAt := time.Now().Unix() - 60
	require.NoError(t, DB.Create(&SuspiciousClusterAction{
		ClusterKey:     key,
		Action:         "ignore",
		Reason:         "shared account farm",
		ViolationCount: 1,
		LastActionAt:   actionAt,
		LastSeenAt:     actionAt,
		CreatedAt:      actionAt,
		UpdatedAt:      actionAt,
	}).Error)

	handled := []SuspiciousIPCluster{{
		ClusterID:  "old",
		IP:         "203.0.113.10",
		Accounts:   accounts,
		LastSeenAt: actionAt,
	}}
	assert.Empty(t, applyClusterActionVisibility(handled), "handled clusters without new activity must be hidden")

	renewed := []SuspiciousIPCluster{{
		ClusterID:  "old",
		IP:         "203.0.113.10",
		Accounts:   accounts,
		LastSeenAt: actionAt + 120,
	}}
	visible := applyClusterActionVisibility(renewed)
	require.Len(t, visible, 1)
	assert.Equal(t, key, visible[0].ClusterID)
	assert.Equal(t, 1, visible[0].RenewedViolationCount, "first renewal must be reported as count 1")
}

func TestApplyClusterActionVisibilityQuickActionStaysHiddenOnRemainingAccountActivity(t *testing.T) {
	setupBannedIPTestDB(t)

	accounts := []SuspiciousIPClusterAccount{
		{UserId: 11, Username: "remaining", Status: common.UserStatusEnabled},
		{UserId: 12, Username: "suspended", Status: common.UserStatusSuspended},
	}
	key := ClusterSignature(accounts)
	actionAt := time.Now().Unix() - 60
	require.NoError(t, DB.Create(&SuspiciousClusterAction{
		ClusterKey:     key,
		Action:         "quick_action",
		Reason:         "shared account farm",
		ViolationCount: 1,
		LastActionAt:   actionAt,
		LastSeenAt:     actionAt,
		CreatedAt:      actionAt,
		UpdatedAt:      actionAt,
	}).Error)

	afterActionAccounts := []SuspiciousIPClusterAccount{
		{UserId: 11, Username: "remaining", Status: common.UserStatusEnabled, LastSeenAt: actionAt + 600},
		{UserId: 12, Username: "suspended", Status: common.UserStatusSuspended, LastSeenAt: actionAt - 30},
	}
	afterAction := []SuspiciousIPCluster{{
		ClusterID:  "old",
		IP:         "203.0.113.11",
		Accounts:   afterActionAccounts,
		LastSeenAt: actionAt + 600,
	}}
	assert.Empty(t, applyClusterActionVisibility(afterAction), "remaining non-suspended account activity must not renew a quick-action cluster")

	restrictedRenewed := []SuspiciousIPCluster{{
		ClusterID: "old",
		IP:        "203.0.113.11",
		Accounts: []SuspiciousIPClusterAccount{
			{UserId: 11, Username: "remaining", Status: common.UserStatusEnabled, LastSeenAt: actionAt + 600},
			{UserId: 12, Username: "suspended", Status: common.UserStatusSuspended, LastSeenAt: actionAt + 300},
		},
		LastSeenAt: actionAt + 600,
	}}
	visible := applyClusterActionVisibility(restrictedRenewed)
	require.Len(t, visible, 1, "fresh activity from a restricted account is new evidence")
	assert.Equal(t, key, visible[0].ClusterID)
	assert.Equal(t, 1, visible[0].RenewedViolationCount)

	newAccounts := append(afterActionAccounts, SuspiciousIPClusterAccount{UserId: 13, Username: "new_peer", Status: common.UserStatusEnabled})
	newKey := ClusterSignature(newAccounts)
	require.NotEqual(t, key, newKey)
	fresh := []SuspiciousIPCluster{{
		ClusterID:  "old",
		IP:         "203.0.113.11",
		Accounts:   newAccounts,
		LastSeenAt: actionAt + 600,
	}}
	freshVisible := applyClusterActionVisibility(fresh)
	require.Len(t, freshVisible, 1, "a new linked account is genuinely new evidence")
	assert.Equal(t, newKey, freshVisible[0].ClusterID)
	assert.Zero(t, freshVisible[0].RenewedViolationCount)
}

func TestClusterSignatureBoundedForLargeClustersAndLegacyActions(t *testing.T) {
	accounts := make([]SuspiciousIPClusterAccount, 0, 200)
	for i := 1; i <= 200; i++ {
		accounts = append(accounts, SuspiciousIPClusterAccount{UserId: 1000 + i})
	}
	key := ClusterSignature(accounts)
	require.LessOrEqual(t, len(key), 255)
	require.True(t, strings.HasPrefix(key, "h:"), "large cluster keys must use a bounded digest")

	reversed := make([]SuspiciousIPClusterAccount, len(accounts))
	for i := range accounts {
		reversed[i] = accounts[len(accounts)-1-i]
	}
	require.Equal(t, key, ClusterSignature(reversed), "key must not depend on account order")

	small := ClusterSignature([]SuspiciousIPClusterAccount{{UserId: 7}, {UserId: 9}})
	require.Equal(t, "u:7,9", small, "small cluster keys must keep the legacy format")

	extra := append(append([]SuspiciousIPClusterAccount{}, accounts...), SuspiciousIPClusterAccount{UserId: 99999})
	require.NotEqual(t, key, ClusterSignature(extra), "different account sets must produce different keys")

	setupBannedIPTestDB(t)
	legacyLong := "u:1001"
	for i := 2; i <= 200; i++ {
		legacyLong += "," + strconv.Itoa(1000+i)
	}
	require.Greater(t, len(legacyLong), 255)
	actionAt := time.Now().Unix() - 60
	require.NoError(t, DB.Create(&SuspiciousClusterAction{
		ClusterKey:     legacyLong,
		Action:         "ignore",
		Reason:         "large cluster",
		ViolationCount: 1,
		LastActionAt:   actionAt,
		LastSeenAt:     actionAt,
		CreatedAt:      actionAt,
		UpdatedAt:      actionAt,
	}).Error)
	cluster := []SuspiciousIPCluster{{Accounts: accounts, LastSeenAt: actionAt}}
	assert.Empty(t, applyClusterActionVisibility(cluster), "pre-existing long legacy keys must still match the digested key")

	require.NoError(t, RecordSuspiciousClusterAction(legacyLong, "ignore", "large cluster", actionAt))
	var stored SuspiciousClusterAction
	require.NoError(t, DB.Where("cluster_key = ?", key).First(&stored).Error)
	require.Equal(t, key, stored.ClusterKey)
	require.LessOrEqual(t, len(stored.ClusterKey), 255)
}
