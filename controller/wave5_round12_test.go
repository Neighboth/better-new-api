package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMultiFactorRiskScoringSortingEmailsAndBannedIPAutoSuspend(t *testing.T) {
	origDB := model.DB
	origLogDB := model.LOG_DB
	origRedis := common.RedisEnabled
	common.RedisEnabled = false
	defer func() {
		common.RedisEnabled = origRedis
		model.DB = origDB
		model.LOG_DB = origLogDB
	}()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	// An :memory: database is per connection. A second pooled connection would
	// be a fresh empty database, so pin the test to exactly one connection.
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserIPActivity{}, &model.SuspiciousEvent{}, &model.SuspiciousClusterAction{}, &model.BannedIP{}, &model.Log{}))
	model.DB = db
	model.LOG_DB = db

	// 1. Benign shared IP (two healthy users with different User-Agents, no quota exhaustion) => LOW risk
	uFamily1 := model.User{Username: "fam1", Email: "fam1@example.com", AffCode: "FAM1", Status: common.UserStatusEnabled, Quota: 100000}
	uFamily2 := model.User{Username: "fam2", Email: "fam2@example.com", AffCode: "FAM2", Status: common.UserStatusEnabled, Quota: 100000}
	require.NoError(t, db.Create(&uFamily1).Error)
	require.NoError(t, db.Create(&uFamily2).Error)
	model.RecordUserIPAndDetect(uFamily1.Id, uFamily1.Username, "198.51.100.5", "Safari/17.0", "login")
	model.RecordUserIPAndDetect(uFamily2.Id, uFamily2.Username, "198.51.100.5", "Firefox/130.0", "login")

	// 2. Quota-exhaustion account hopping with same User-Agent => HIGH risk
	uDepleted := model.User{Username: "hopper1", Email: "hopper1@example.com", AffCode: "HOP1", Status: common.UserStatusEnabled, Quota: 0, UsedQuota: 50000}
	uNext := model.User{Username: "hopper2", Email: "hopper2@example.com", AffCode: "HOP2", Status: common.UserStatusEnabled, Quota: 50000}
	require.NoError(t, db.Create(&uDepleted).Error)
	require.NoError(t, db.Create(&uNext).Error)
	model.RecordUserIPAndDetect(uDepleted.Id, uDepleted.Username, "203.0.113.77", "Chrome/130.0", "api")
	model.RecordUserIPAndDetect(uNext.Id, uNext.Username, "203.0.113.77", "Chrome/130.0", "register")

	// 3. Banned IP auto-suspends new registrations indefinitely
	_, err = model.BanIP("203.0.113.99", "Abusive multi-account farm", 1, "root")
	require.NoError(t, err)
	uFromBanned := model.User{Username: "evader1", Email: "evader1@example.com", AffCode: "EVD1", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&uFromBanned).Error)

	suspended := EnforceBannedIPOnNewUser(&uFromBanned, "203.0.113.99")
	assert.True(t, suspended)
	assert.Equal(t, common.UserStatusSuspended, uFromBanned.Status)
	assert.Equal(t, int64(0), uFromBanned.SuspendedUntil, "banned-IP auto-suspension must be indefinite (0)")
	assert.Contains(t, uFromBanned.SuspendReason, "203.0.113.99")

	// 4. Verify strict risk-tier sorting (critical -> high -> low) and emails populated
	events, total, _, err := model.ListSuspiciousEvents(model.SuspiciousEventFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.GreaterOrEqual(t, int(total), 3)
	assert.Equal(t, model.SuspiciousSeverityCritical, events[0].Severity, "critical event must sort first")
	assert.Equal(t, "evader1@example.com", events[0].UserEmail)
	assert.Equal(t, model.SuspiciousSeverityHigh, events[1].Severity, "quota hopping + same UA must be high risk")
	assert.Equal(t, "hopper2@example.com", events[1].UserEmail)
	assert.Equal(t, model.SuspiciousSeverityLow, events[len(events)-1].Severity, "benign shared IP must be low risk at bottom")
	assert.Equal(t, "fam2@example.com", events[len(events)-1].UserEmail)

	// 5. Verify IP cluster includes emails
	clusters, _, err := model.ListSuspiciousIPClusters("", 1, 20)
	require.NoError(t, err)
	require.NotEmpty(t, clusters)
	foundEmail := false
	for _, cl := range clusters {
		for _, a := range cl.Accounts {
			if a.Email == "hopper1@example.com" {
				foundEmail = true
			}
		}
	}
	assert.True(t, foundEmail, "IP cluster accounts must include emails")
}
