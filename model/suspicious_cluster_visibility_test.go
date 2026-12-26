package model

import (
	"testing"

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
