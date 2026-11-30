package controller

import (
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupWave5TestDB(t *testing.T) {
	t.Helper()
	prevDB := model.DB
	prevLogDB := model.LOG_DB
	prevRedis := common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserWarning{}, &model.UserIPActivity{}, &model.SuspiciousEvent{}, &model.Log{}))
	model.DB = db
	model.LOG_DB = db
	common.RedisEnabled = false
	t.Cleanup(func() {
		model.DB = prevDB
		model.LOG_DB = prevLogDB
		common.RedisEnabled = prevRedis
	})
}

func TestWave5UserWarningsAndExpiredRestrictionAutoRestore(t *testing.T) {
	setupWave5TestDB(t)
	u := &model.User{
		Username: "bob",
		Password: "hashedpassword",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, model.DB.Create(u).Error)

	// Send 2 warnings
	_, c1, err := model.CreateUserWarning(u.Id, 1, "root", "First warning: spam")
	require.NoError(t, err)
	assert.Equal(t, 1, c1)

	_, c2, err := model.CreateUserWarning(u.Id, 1, "root", "Second warning: abuse")
	require.NoError(t, err)
	assert.Equal(t, 2, c2)

	warnings, total, err := model.ListUserWarnings(u.Id, 1, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	require.Len(t, warnings, 2)
	assert.Equal(t, "Second warning: abuse", warnings[0].Reason)

	// Expired temporary ban should automatically restore to enabled
	past := time.Now().Unix() - 60
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", u.Id).Updates(map[string]interface{}{
		"status":     common.UserStatusBanned,
		"ban_reason": "Temp ban",
		"ban_until":  past,
	}).Error)

	reloaded, err := model.GetUserById(u.Id, false)
	require.NoError(t, err)
	restored := model.ResolveExpiredRestriction(reloaded)
	assert.True(t, restored)
	assert.Equal(t, common.UserStatusEnabled, reloaded.Status)
	assert.Equal(t, "", reloaded.BanReason)
}

func TestWave5GovernanceEmailTemplatesRender(t *testing.T) {
	for _, tpl := range []string{"user_banned", "user_suspended", "user_warning"} {
		for _, lang := range []string{"en", "tr", "zh_CN", "zh_TW", "fr", "ja", "ru", "vi"} {
			subj, body := service.RenderEmail(tpl, lang, map[string]string{
				"username":      "alice",
				"reason":        "Policy violation",
				"until":         "2026-12-31 00:00 UTC",
				"warning_count": "2",
				"support_url":   "https://example.com/tickets",
			})
			assert.NotEmpty(t, subj, "empty subject for %s/%s", tpl, lang)
			assert.Contains(t, body, "alice", "missing username in %s/%s", tpl, lang)
			assert.Contains(t, body, "Policy violation", "missing reason in %s/%s", tpl, lang)
		}
	}
}

func TestWave5SuspiciousEventsMultiAccountAndBannedIPEvasion(t *testing.T) {
	setupWave5TestDB(t)
	u1 := &model.User{Username: "banned_user", Password: "x", AffCode: "c1", Role: common.RoleCommonUser, Status: common.UserStatusBanned}
	u2 := &model.User{Username: "alt_user", Password: "x", AffCode: "c2", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	u3 := &model.User{Username: "normal_a", Password: "x", AffCode: "c3", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	u4 := &model.User{Username: "normal_b", Password: "x", AffCode: "c4", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(u1).Error)
	require.NoError(t, model.DB.Create(u2).Error)
	require.NoError(t, model.DB.Create(u3).Error)
	require.NoError(t, model.DB.Create(u4).Error)

	// Banned IP evasion: alt_user logs in from same IP as banned_user
	model.RecordUserIPAndDetect(u1.Id, u1.Username, "203.0.113.10", "Mozilla/5.0", "login")
	model.RecordUserIPAndDetect(u2.Id, u2.Username, "203.0.113.10", "Mozilla/5.0", "login")

	// Multi-account shared IP: normal_a and normal_b share IP
	model.RecordUserIPAndDetect(u3.Id, u3.Username, "198.51.100.22", "Mozilla/5.0", "login")
	model.RecordUserIPAndDetect(u4.Id, u4.Username, "198.51.100.22", "Mozilla/5.0", "login")

	events, total, summary, err := model.ListSuspiciousEvents(model.SuspiciousEventFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, total, int64(2))
	assert.Equal(t, int64(2), summary.MultiAccountIPCount)
	assert.GreaterOrEqual(t, summary.BannedEvasionCount, int64(1))

	foundCritical := false
	foundMulti := false
	for _, ev := range events {
		if ev.EventType == model.SuspiciousEventBannedIPEvasion && ev.Severity == model.SuspiciousSeverityCritical {
			foundCritical = true
		}
		if ev.EventType == model.SuspiciousEventMultiAccountIP {
			foundMulti = true
		}
	}
	assert.True(t, foundCritical, "expected critical banned_ip_evasion event")
	assert.True(t, foundMulti, "expected multi_account_ip event")

	clusters, clusterTotal, err := model.ListSuspiciousIPClusters("", 1, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(2), clusterTotal)
	require.Len(t, clusters, 2)
}

func TestWave5LogPayloadSaveLoadAndInlineThreshold(t *testing.T) {
	reqID := "test-req-wave5-payload"
	t.Cleanup(func() {
		if p := service.ResolveLogPayloadFilePath(reqID); p != "" {
			_ = os.Remove(p)
		}
		_ = os.Remove("uploads/log_payloads/" + reqID + ".json")
		_ = os.RemoveAll("uploads")
	})

	reqJSON := []byte(`{"model":"gpt-4o","temperature":0.5,"max_tokens":256,"messages":[{"role":"system","content":"Be concise."},{"role":"user","content":"Say hi"}]}`)
	sseResp := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hello \"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"world!\"}}]}\n\ndata: [DONE]\n")

	service.SaveRelayLogPayload(reqID, "gpt-4o", reqJSON, sseResp, 200)

	loaded, err := service.LoadRelayLogPayload(reqID)
	require.NoError(t, err)
	assert.Equal(t, "Be concise.", loaded.SystemPrompt)
	assert.Equal(t, "Hello world!", loaded.Response)
	require.Len(t, loaded.Messages, 2)
	assert.Equal(t, 0.5, loaded.Parameters["temperature"])

	chars, lines, inline := service.ComputeLogPayloadMetrics(loaded)
	assert.Greater(t, chars, 0)
	assert.Greater(t, lines, 0)
	assert.True(t, inline)

	formatted := service.FormatLogPayloadAsText(loaded)
	assert.Contains(t, formatted, "Be concise.")
	assert.Contains(t, formatted, "Hello world!")
}
