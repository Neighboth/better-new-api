package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func reviewedQuickActionPair(t *testing.T) (*gorm.DB, model.User, model.User) {
	t.Helper()
	db := setupManageUserTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.UserIPActivity{}, &model.SuspiciousEvent{}, &model.SuspiciousClusterAction{}, &model.UserWarning{}, &model.BannedIP{}))
	remaining := model.User{Username: "allowed", AffCode: "quick-allowed", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 100}
	peer := model.User{Username: "suspended-peer", AffCode: "quick-peer", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 100}
	require.NoError(t, db.Create(&remaining).Error)
	require.NoError(t, db.Create(&peer).Error)
	base := time.Now().Unix() - 3600
	require.NoError(t, db.Create(&[]model.UserIPActivity{
		{UserId: remaining.Id, Username: remaining.Username, IP: "203.0.113.211", LastSeenAt: base + 10, FirstSeenAt: base, SeenCount: 1},
		{UserId: peer.Id, Username: peer.Username, IP: "203.0.113.211", LastSeenAt: base, FirstSeenAt: base, SeenCount: 1},
	}).Error)
	clusters, total, err := model.ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	body, err := common.Marshal(suspiciousClusterActionRequest{ClusterKey: clusters[0].ClusterID, Action: "quick_action", Reason: "reviewed", UserIDs: []int{remaining.Id, peer.Id}})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/cluster/action", strings.NewReader(string(body)))
	c.Set("id", 999)
	c.Set("role", common.RoleRootUser)
	ApplySuspiciousClusterAction(c)
	require.Contains(t, w.Body.String(), `"success":true`)
	var updated model.User
	require.NoError(t, db.First(&updated, peer.Id).Error)
	require.Equal(t, common.UserStatusSuspended, updated.Status)
	updated = model.User{}
	require.NoError(t, db.First(&updated, "id = ?", remaining.Id).Error)
	require.Equal(t, common.UserStatusEnabled, updated.Status)
	return db, remaining, peer
}

func TestQuickActionRemainingAccountDoesNotBecomeRestrictedPeerEvasion(t *testing.T) {
	db, remaining, peer := reviewedQuickActionPair(t)
	model.RecordUserIPAndDetect(remaining.Id, remaining.Username, "203.0.113.211", "allowed-client", "login")
	var events []model.SuspiciousEvent
	require.NoError(t, db.Where("user_id = ? AND event_type = ?", remaining.Id, model.SuspiciousEventBannedIPEvasion).Find(&events).Error)
	assert.Empty(t, events, "normal use of the account explicitly left open is not evasion by its suspended peer")
	clusters, total, err := model.ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, clusters)

	// A real new attempt by the suspended account must remain actionable.
	model.RecordUserIPAndDetect(peer.Id, peer.Username, "203.0.113.211", "restricted-client", "login")
	// Force the same timestamp as the decision: counters must retain attempts
	// even when the database's second-resolution timestamps are equal.
	var decision model.SuspiciousClusterAction
	require.NoError(t, db.First(&decision).Error)
	require.NoError(t, db.Model(&model.UserIPActivity{}).Where("user_id = ?", peer.Id).Update("last_seen_at", decision.LastActionAt).Error)
	_, total, err = model.ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
}

func TestQuickActionDoesNotHideNewLinkedAccounts(t *testing.T) {
	db, _, _ := reviewedQuickActionPair(t)
	newUser := model.User{Username: "new-linked", AffCode: "quick-new", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&newUser).Error)
	model.RecordUserIPAndDetect(newUser.Id, newUser.Username, "203.0.113.211", "new-client", "login")
	clusters, total, err := model.ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	assert.Equal(t, 3, clusters[0].AccountCount)
}

func TestQuickActionDoesNotHideIndependentRiskOnAllowedAccount(t *testing.T) {
	db, remaining, _ := reviewedQuickActionPair(t)
	// Three distinct failed login targets trigger an independent credential-
	// stuffing signal without any restricted-account activity.
	model.ObserveFailedLoginForAbuse("unknown-one", "203.0.113.211")
	model.ObserveFailedLoginForAbuse("unknown-two", "203.0.113.211")
	model.ObserveFailedLoginForAbuse(remaining.Username, "203.0.113.211")
	var event model.SuspiciousEvent
	require.NoError(t, db.Where("user_id = ? AND event_type = ? AND status = ?", remaining.Id, model.SuspiciousEventCredentialStuffing, model.SuspiciousStatusOpen).First(&event).Error)
	assert.Contains(t, event.RiskFactors, "multi_account_credential_stuffing")
}
