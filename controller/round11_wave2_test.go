package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/aepi"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupWave2TestDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Log{}))
	prevDB := model.DB
	prevLogDB := model.LOG_DB
	prevRedis := common.RedisEnabled
	model.DB = db
	model.LOG_DB = db
	common.RedisEnabled = false
	t.Cleanup(func() {
		model.DB = prevDB
		model.LOG_DB = prevLogDB
		common.RedisEnabled = prevRedis
	})
}

func TestReferralUsedDisplayMatchesBalanceDropAndWebSearch(t *testing.T) {
	setupWave2TestDB(t)
	gin.SetMode(gin.TestMode)

	// User starts with $0 paid quota and $1 real / $5 display referral reward (5x display ratio)
	user := &model.User{
		Id:              501,
		Username:        "ref-user",
		Status:          common.UserStatusEnabled,
		Quota:           0,
		UsedQuota:       0,
		ReferralQuota:   500000,  // $1 real
		ReferralDisplay: 2500000, // $5 display
	}
	require.NoError(t, model.DB.Create(user).Error)

	// Spend $0.10 real (50000) -> $0.50 display (250000)
	taken, dispTaken, err := model.ReserveReferralQuota(501, 50000)
	require.NoError(t, err)
	assert.Equal(t, int64(50000), taken)
	assert.Equal(t, int64(250000), dispTaken)

	var after model.User
	require.NoError(t, model.DB.Where("id = ?", 501).First(&after).Error)
	assert.Equal(t, int64(2250000), after.ReferralDisplay)
	assert.Equal(t, int64(250000), after.ReferralUsedDisplay)
	// Displayed remaining + displayed used MUST equal original $5.00 display grant!
	assert.Equal(t, int64(2500000), after.ReferralDisplay+after.ReferralUsedDisplay)
	assert.Equal(t, 0, after.UsedQuota)

	// Partial refund of $0.04 real (20000) restores referral_display & reduces referral_used_display
	require.NoError(t, model.RefundReferralQuota(501, 20000))
	require.NoError(t, model.DB.Where("id = ?", 501).First(&after).Error)
	assert.Equal(t, int64(2500000), after.ReferralDisplay+after.ReferralUsedDisplay)

	// Web search ($0.15 = 75000 real) must spend referral balance first without polluting paid used_quota!
	prevSearch := *operation_setting.GetOnlineSearchSetting()
	t.Cleanup(func() {
		*operation_setting.GetOnlineSearchSetting() = prevSearch
	})
	operation_setting.GetOnlineSearchSetting().PricePerSearch = 0.15

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/web_search", nil)
	charged, err := chargeSearchQuota(c, 501, "default", "golang test")
	require.NoError(t, err)
	assert.Equal(t, int(0.15*common.QuotaPerUnit), charged)

	require.NoError(t, model.DB.Where("id = ?", 501).First(&after).Error)
	assert.Equal(t, 0, after.Quota, "paid quota must remain untouched when referral covers search")
	assert.Equal(t, 0, after.UsedQuota, "paid used_quota must remain 0 for referral-funded search")
	assert.Greater(t, after.ReferralUsedDisplay, int64(0))
	assert.Equal(t, int64(2500000), after.ReferralDisplay+after.ReferralUsedDisplay)
}

func TestAepiVideoBillingPerSecond(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &aepi.TaskAdaptor{}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("task_request", relaycommon.TaskSubmitReq{
		Model:    "seedance-2.0",
		Duration: 15,
		Size:     "1280x720",
	})
	info := &relaycommon.RelayInfo{}
	ratios := adaptor.EstimateBilling(c, info)
	require.NotNil(t, ratios)
	assert.Equal(t, 15.0, ratios["seconds"], "15s video at $0.15/s must multiply by 15 ($2.25), not 15/5=3 ($0.45)")
	_, hasLegacyDurationDiv5 := ratios["duration"]
	assert.False(t, hasLegacyDurationDiv5)
}

func TestStudioDiscordGateValidationRejectsFakeGuildAndInvite(t *testing.T) {
	prevBotEn := common.OptionMap["discord_bot.enabled"]
	prevBotTok := common.OptionMap["discord_bot.token"]
	prevPG := *operation_setting.GetPlaygroundSetting()
	prevOAuth := *system_setting.GetDiscordSettings()
	prevBaseURL := discordAPIBaseURL
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap["discord_bot.enabled"] = prevBotEn
		common.OptionMap["discord_bot.token"] = prevBotTok
		common.OptionMapRWMutex.Unlock()
		*operation_setting.GetPlaygroundSetting() = prevPG
		*system_setting.GetDiscordSettings() = prevOAuth
		discordAPIBaseURL = prevBaseURL
	})

	mockDiscord := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/guilds/123456789012345678"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"123456789012345678","name":"Real Server"}`))
		case strings.HasSuffix(r.URL.Path, "/invites/validcode"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":"validcode","guild":{"id":"123456789012345678"}}`))
		case strings.HasSuffix(r.URL.Path, "/invites/wrongguild"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":"wrongguild","guild":{"id":"999999999999999999"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockDiscord.Close()
	discordAPIBaseURL = mockDiscord.URL

	common.OptionMapRWMutex.Lock()
	common.OptionMap["discord_bot.enabled"] = "true"
	common.OptionMap["discord_bot.token"] = "valid-bot-token"
	common.OptionMapRWMutex.Unlock()
	oauthCfg := prevOAuth
	oauthCfg.Enabled = true
	oauthCfg.ClientId = "client-abc"
	*system_setting.GetDiscordSettings() = oauthCfg

	ctx := context.Background()
	// Random non-numeric guild ID rejected
	assert.Error(t, ValidateStudioDiscordGateSettings(ctx, "veo-3", "https://discord.gg/validcode", "random-id"))
	// Non-existent numeric guild ID rejected by Discord API 404
	assert.Error(t, ValidateStudioDiscordGateSettings(ctx, "veo-3", "https://discord.gg/validcode", "111111111111111111"))
	// Random non-Discord invite link rejected
	assert.Error(t, ValidateStudioDiscordGateSettings(ctx, "veo-3", "https://example.com/fake", "123456789012345678"))
	// Invite belonging to a different guild rejected
	assert.Error(t, ValidateStudioDiscordGateSettings(ctx, "veo-3", "https://discord.gg/wrongguild", "123456789012345678"))
	// Real guild + matching real invite succeeds!
	assert.NoError(t, ValidateStudioDiscordGateSettings(ctx, "veo-3", "https://discord.gg/validcode", "123456789012345678"))

	// PlaygroundSetting struct fields activate the gate directly
	pg := operation_setting.GetPlaygroundSetting()
	pg.StudioDiscordGateModels = "veo-3, sora-2"
	pg.StudioDiscordGateInviteURL = "https://discord.gg/validcode"
	pg.StudioDiscordGateGuildID = "123456789012345678"
	cfg := GetStudioDiscordGateConfig()
	assert.True(t, cfg.Active)
	assert.True(t, cfg.IsModelGated("veo-3"))
}

func TestChannelBalance404MarksUnsupported(t *testing.T) {
	assert.True(t, isBalanceQueryUnsupportedError(fmt.Errorf("status code: 404")))
	assert.True(t, isBalanceQueryUnsupportedError(fmt.Errorf("status code: 405")))
	assert.True(t, isBalanceQueryUnsupportedError(fmt.Errorf("status code: 501")))
	assert.True(t, isBalanceQueryUnsupportedError(fmt.Errorf("尚未实现")))
	assert.False(t, isBalanceQueryUnsupportedError(fmt.Errorf("status code: 500")))
}

func TestRelayFallbackFirstResponseTimeResetAndFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	start := time.Now().Add(-200 * time.Millisecond)
	info := &relaycommon.RelayInfo{
		ChannelMeta:       &relaycommon.ChannelMeta{},
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
	}
	info.ResetFirstResponseTime()
	// Simulate completed fallback/non-stream response that did not explicitly call SetFirstResponseTime
	other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	frt, ok := other["frt"].(float64)
	require.True(t, ok)
	assert.Greater(t, frt, 0.0, "completed relay/fallback responses must record positive FRT")
}
