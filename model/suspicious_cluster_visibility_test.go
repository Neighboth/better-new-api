package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildUnifiedAccountIPClustersHidesClustersWithoutVisibleAccounts(t *testing.T) {
	setupDeepRiskTestDB(t)
	require.NoError(t, DB.AutoMigrate(&SuspiciousClusterAction{}))

	bannedA := User{Username: "cluster_banned_a", Password: "x", AffCode: "CBANNEDA", Role: common.RoleCommonUser, Status: common.UserStatusBanned}
	bannedB := User{Username: "cluster_banned_b", Password: "x", AffCode: "CBANNEDB", Role: common.RoleCommonUser, Status: common.UserStatusBanned}
	require.NoError(t, DB.Create(&bannedA).Error)
	require.NoError(t, DB.Create(&bannedB).Error)
	acts := []UserIPActivity{
		{UserId: bannedA.Id, Username: bannedA.Username, IP: "203.0.113.55", SeenCount: 2},
		{UserId: bannedB.Id, Username: bannedB.Username, IP: "203.0.113.55", SeenCount: 2},
	}
	require.NoError(t, DB.Create(&acts).Error)

	clusters, total, err := ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, clusters)
}

func TestBuildUnifiedAccountIPClustersHidesBannedDeletedAccountsAndAdminIPs(t *testing.T) {
	setupDeepRiskTestDB(t)
	require.NoError(t, DB.AutoMigrate(&SuspiciousClusterAction{}))

	enabledA := User{Username: "enabled_a", Password: "x", AffCode: "ENABLEDA", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	banned := User{Username: "banned_account", Password: "x", AffCode: "BANNED1", Role: common.RoleCommonUser, Status: common.UserStatusBanned}
	enabledB := User{Username: "enabled_b", Password: "x", AffCode: "ENABLEDB", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	deleted := User{Username: "deleted_account", Password: "x", AffCode: "DELETED1", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	admin := User{Username: "operator_admin", Password: "x", AffCode: "ADMIN001", Role: common.RoleAdminUser, Status: common.UserStatusEnabled}
	enabledC := User{Username: "enabled_c", Password: "x", AffCode: "ENABLEDC", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	enabledD := User{Username: "enabled_d", Password: "x", AffCode: "ENABLEDD", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	for _, u := range []*User{&enabledA, &banned, &enabledB, &deleted, &admin, &enabledC, &enabledD} {
		require.NoError(t, DB.Create(u).Error)
	}
	require.NoError(t, DB.Delete(&deleted).Error)

	acts := []UserIPActivity{
		{UserId: enabledA.Id, Username: enabledA.Username, IP: "203.0.113.10", SeenCount: 1},
		{UserId: banned.Id, Username: banned.Username, IP: "203.0.113.10", SeenCount: 1},
		{UserId: enabledB.Id, Username: enabledB.Username, IP: "198.51.100.20", SeenCount: 1},
		{UserId: deleted.Id, Username: deleted.Username, IP: "198.51.100.20", SeenCount: 1},
		{UserId: admin.Id, Username: admin.Username, IP: "192.0.2.30", SeenCount: 1},
		{UserId: enabledC.Id, Username: enabledC.Username, IP: "192.0.2.30", SeenCount: 1},
		{UserId: enabledC.Id, Username: enabledC.Username, IP: "192.0.2.40", SeenCount: 1},
		{UserId: enabledD.Id, Username: enabledD.Username, IP: "192.0.2.40", SeenCount: 1},
	}
	require.NoError(t, DB.Create(&acts).Error)

	clusters, total, err := ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(3), total)
	require.Len(t, clusters, 3)

	byUsername := map[string]SuspiciousIPCluster{}
	for _, cluster := range clusters {
		for _, acc := range cluster.Accounts {
			byUsername[acc.Username] = cluster
			assert.NotEqual(t, "banned_account", acc.Username)
		}
	}
	_, bannedVisible := byUsername[banned.Username]
	_, deletedVisible := byUsername[deleted.Username]
	_, adminVisible := byUsername[admin.Username]
	assert.False(t, bannedVisible, "banned account must not be shown in cluster boxes")
	assert.False(t, deletedVisible, "soft-deleted account must not be shown in cluster boxes")
	assert.False(t, adminVisible, "admin account must not be shown in cluster boxes")

	clusterA := byUsername[enabledA.Username]
	require.NotEmpty(t, clusterA.Accounts)
	assert.Equal(t, 2, clusterA.AccountCount)
	assert.True(t, clusterA.HasBanned)
	assert.Len(t, clusterA.Accounts, 1)
	assert.Equal(t, enabledA.Id, clusterA.Accounts[0].UserId)
	expectedA := ClusterSignature([]SuspiciousIPClusterAccount{{UserId: enabledA.Id}, {UserId: banned.Id}})
	assert.Equal(t, expectedA, clusterA.ClusterID, "signature must include hidden linked accounts")

	clusterB := byUsername[enabledB.Username]
	require.NotEmpty(t, clusterB.Accounts)
	assert.Equal(t, 2, clusterB.AccountCount)
	assert.Len(t, clusterB.Accounts, 1)
	assert.Equal(t, enabledB.Id, clusterB.Accounts[0].UserId)

	clusterC := byUsername[enabledC.Username]
	require.Len(t, clusterC.Accounts, 2)
	clusterCAccountIDs := map[int]bool{}
	for _, acc := range clusterC.Accounts {
		clusterCAccountIDs[acc.UserId] = true
	}
	assert.Equal(t, map[int]bool{enabledC.Id: true, enabledD.Id: true}, clusterCAccountIDs)
	for _, ip := range clusterC.IPs {
		assert.NotEqual(t, "192.0.2.30", ip.IP, "IP used by an administrator must not appear in cluster boxes")
	}
	for _, ip := range clusterC.IPs {
		assert.Equal(t, "192.0.2.40", ip.IP)
	}
}

func TestListSuspiciousIPClustersQuickActionHiddenWhenRemainingAccountKeepsUsing(t *testing.T) {
	setupDeepRiskTestDB(t)
	require.NoError(t, DB.AutoMigrate(&SuspiciousClusterAction{}))

	remaining := User{Username: "quick_remaining", Password: "x", AffCode: "QREMAIN", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	suspendedA := User{Username: "quick_suspended_a", Password: "x", AffCode: "QSUSPA", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	suspendedB := User{Username: "quick_suspended_b", Password: "x", AffCode: "QSUSPB", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	for _, u := range []*User{&remaining, &suspendedA, &suspendedB} {
		require.NoError(t, DB.Create(u).Error)
	}
	base := time.Now().Unix() - 3600
	acts := []UserIPActivity{
		{UserId: remaining.Id, Username: remaining.Username, IP: "203.0.113.201", SeenCount: 1, FirstSeenAt: base, LastSeenAt: base + 30},
		{UserId: suspendedA.Id, Username: suspendedA.Username, IP: "203.0.113.201", SeenCount: 1, FirstSeenAt: base, LastSeenAt: base + 10},
		{UserId: suspendedB.Id, Username: suspendedB.Username, IP: "203.0.113.201", SeenCount: 1, FirstSeenAt: base, LastSeenAt: base + 20},
	}
	require.NoError(t, DB.Create(&acts).Error)

	clusters, total, err := ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	key := clusters[0].ClusterID

	require.NoError(t, DB.Model(&User{}).Where("id IN ?", []int{suspendedA.Id, suspendedB.Id}).
		Update("status", common.UserStatusSuspended).Error)
	require.NoError(t, RecordSuspiciousClusterAction(key, "quick_action", "multi-account farm", clusters[0].LastSeenAt))

	clusters, total, err = ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, clusters)

	// The remaining non-suspended account keeps using the service normally.
	require.NoError(t, DB.Model(&UserIPActivity{}).
		Where("user_id = ? AND ip = ?", remaining.Id, "203.0.113.201").
		Updates(map[string]interface{}{
			"seen_count":   2,
			"last_seen_at": time.Now().Unix() + 300,
		}).Error)
	clusters, total, err = ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	assert.Zero(t, total, "remaining account activity alone must not resurrect a quick-action cluster")
	assert.Empty(t, clusters)

	// A new account linked to the same IP is genuinely new evidence.
	newPeer := User{Username: "quick_new_peer", Password: "x", AffCode: "QNEWPEER", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&newPeer).Error)
	require.NoError(t, DB.Create(&UserIPActivity{
		UserId: newPeer.Id, Username: newPeer.Username, IP: "203.0.113.201", SeenCount: 1,
		FirstSeenAt: time.Now().Unix(), LastSeenAt: time.Now().Unix(),
	}).Error)
	clusters, total, err = ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	assert.NotEqual(t, key, clusters[0].ClusterID)
	assert.Zero(t, clusters[0].RenewedViolationCount)
}

func TestListSuspiciousIPClustersLargeClusterKeyFitsColumn(t *testing.T) {
	setupDeepRiskTestDB(t)
	require.NoError(t, DB.AutoMigrate(&SuspiciousClusterAction{}))

	const userCount = 200
	now := time.Now().Unix()
	users := make([]User, 0, userCount)
	for i := 0; i < userCount; i++ {
		users = append(users, User{
			Username: fmt.Sprintf("large_cluster_%03d", i),
			Password: "x",
			AffCode:  fmt.Sprintf("LARGE%03d", i),
			Role:     common.RoleCommonUser,
			Status:   common.UserStatusEnabled,
		})
	}
	require.NoError(t, DB.Create(&users).Error)
	acts := make([]UserIPActivity, 0, userCount)
	for i := range users {
		acts = append(acts, UserIPActivity{
			UserId: users[i].Id, Username: users[i].Username, IP: "203.0.113.250",
			SeenCount: 1, FirstSeenAt: now, LastSeenAt: now + int64(i),
		})
	}
	require.NoError(t, DB.Create(&acts).Error)

	clusters, total, err := ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, clusters, 1)
	key := clusters[0].ClusterID
	require.NotEmpty(t, key)
	require.LessOrEqual(t, len(key), 255, "cluster key must fit varchar(255) on MySQL/PostgreSQL")
	require.Equal(t, key, ClusterSignature(clusters[0].signatureAccounts))
	require.LessOrEqual(t, len(ClusterSignature(make([]SuspiciousIPClusterAccount, 0))), 255)

	require.NoError(t, RecordSuspiciousClusterAction(key, "quick_action", "large farm", clusters[0].LastSeenAt))
	clusters, total, err = ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, clusters)
}
