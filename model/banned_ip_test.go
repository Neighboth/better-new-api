package model

import (
	"testing"
	"time"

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
		Action:         "quick_action",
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
