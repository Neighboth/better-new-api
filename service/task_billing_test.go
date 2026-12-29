package service

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if RunPlaygroundSandboxWorker() {
		os.Exit(0)
	}
	// Use normal initialization so dialect-specific quoted columns are ready
	// even when a filtered run skips all other database fixtures.
	oldDSN, hadDSN := os.LookupEnv("SQL_DSN")
	oldPath, oldMaster := common.SQLitePath, common.IsMasterNode
	if err := os.Setenv("SQL_DSN", "local"); err != nil {
		panic(err)
	}
	common.SQLitePath, common.IsMasterNode = ":memory:", false
	err := model.InitDB()
	common.SQLitePath, common.IsMasterNode = oldPath, oldMaster
	if hadDSN {
		_ = os.Setenv("SQL_DSN", oldDSN)
	} else {
		_ = os.Unsetenv("SQL_DSN")
	}
	if err != nil {
		panic("failed to open test db: " + err.Error())
	}
	db := model.DB
	sqlDB, err := db.DB()
	if err != nil {
		panic("failed to get sql.DB: " + err.Error())
	}
	sqlDB.SetMaxOpenConns(1)
	// This connection owns the in-memory schema for the entire package run.
	// Production connection expiry would replace it with an empty database.
	sqlDB.SetConnMaxLifetime(0)

	model.DB = db
	model.LOG_DB = db

	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	common.LogConsumeEnabled = true

	if err := db.AutoMigrate(
		&model.Task{},
		&model.User{},
		&model.WalletTransferHold{},
		&model.WalletHoldEvent{},
		&model.Token{},
		&model.Log{},
		&model.Channel{},
		&model.Midjourney{},
		&model.TopUp{},
		&model.UserSubscription{},
		&model.SystemTask{},
		&model.SystemTaskLock{},
		&model.VideoAsset{},
		&model.StudioItem{},
	); err != nil {
		panic("failed to migrate: " + err.Error())
	}

	os.Exit(m.Run())
}

// ---------------------------------------------------------------------------
// Seed helpers
// ---------------------------------------------------------------------------

func truncate(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		model.DB.Exec("DELETE FROM tasks")
		model.DB.Exec("DELETE FROM wallet_transfer_holds")
		model.DB.Exec("DELETE FROM wallet_hold_events")
		model.DB.Exec("DELETE FROM users")
		model.DB.Exec("DELETE FROM tokens")
		model.DB.Exec("DELETE FROM logs")
		model.DB.Exec("DELETE FROM channels")
		model.DB.Exec("DELETE FROM midjourneys")
		model.DB.Exec("DELETE FROM top_ups")
		model.DB.Exec("DELETE FROM user_subscriptions")
		model.DB.Exec("DELETE FROM system_task_locks")
		model.DB.Exec("DELETE FROM system_tasks")
		model.DB.Exec("DELETE FROM video_assets")
		model.DB.Exec("DELETE FROM studio_items")
	})
}

func seedUser(t *testing.T, id int, quota int) {
	t.Helper()
	user := &model.User{Id: id, Username: "test_user", Quota: quota, Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(user).Error)
}

func seedToken(t *testing.T, id int, userId int, key string, remainQuota int) {
	t.Helper()
	token := &model.Token{
		Id:          id,
		UserId:      userId,
		Key:         key,
		Name:        "test_token",
		Status:      common.TokenStatusEnabled,
		RemainQuota: remainQuota,
		UsedQuota:   0,
	}
	require.NoError(t, model.DB.Create(token).Error)
}

func seedSubscription(t *testing.T, id int, userId int, amountTotal int64, amountUsed int64) {
	t.Helper()
	sub := &model.UserSubscription{
		Id:          id,
		UserId:      userId,
		AmountTotal: amountTotal,
		AmountUsed:  amountUsed,
		Status:      "active",
		StartTime:   time.Now().Unix(),
		EndTime:     time.Now().Add(30 * 24 * time.Hour).Unix(),
	}
	require.NoError(t, model.DB.Create(sub).Error)
}

func seedChannel(t *testing.T, id int) {
	t.Helper()
	ch := &model.Channel{Id: id, Name: "test_channel", Key: "sk-test", Status: common.ChannelStatusEnabled}
	require.NoError(t, model.DB.Create(ch).Error)
}

func seedChargedAccounting(t *testing.T, userID, channelID, tokenID, quota, requestCount int) {
	t.Helper()
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]any{
		"used_quota":    quota,
		"request_count": requestCount,
	}).Error)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", channelID).
		Update("used_quota", quota).Error)
	if tokenID > 0 {
		require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", tokenID).
			Update("used_quota", quota).Error)
	}
}

func makeTask(userId, channelId, quota, tokenId int, billingSource string, subscriptionId int) *model.Task {
	return &model.Task{
		TaskID:    "task_" + time.Now().Format("150405.000"),
		UserId:    userId,
		ChannelId: channelId,
		Quota:     quota,
		Status:    model.TaskStatus(model.TaskStatusInProgress),
		Group:     "default",
		Data:      json.RawMessage(`{}`),
		CreatedAt: time.Now().Unix(),
		UpdatedAt: time.Now().Unix(),
		Properties: model.Properties{
			OriginModelName: "test-model",
		},
		PrivateData: model.TaskPrivateData{
			BillingSource:  billingSource,
			SubscriptionId: subscriptionId,
			TokenId:        tokenId,
			BillingContext: &model.TaskBillingContext{
				ModelPrice:      0.02,
				GroupRatio:      1.0,
				OriginModelName: "test-model",
			},
		},
	}
}

func TestPriceDataOtherRatiosFilterAndSnapshot(t *testing.T) {
	priceData := types.PriceData{}

	priceData.AddOtherRatio("zero", 0)
	priceData.AddOtherRatio("negative", -0.5)
	priceData.AddOtherRatio("nan", math.NaN())
	priceData.AddOtherRatio("inf", math.Inf(1))
	priceData.AddOtherRatio("one", 1)
	priceData.AddOtherRatio("positive", 2.5)

	ratios := priceData.OtherRatios()
	require.Len(t, ratios, 2)
	assert.Equal(t, 1.0, ratios["one"])
	assert.Equal(t, 2.5, ratios["positive"])
	assert.True(t, priceData.HasOtherRatio("one"))
	assert.False(t, priceData.HasOtherRatio("zero"))

	ratios["positive"] = 99
	ratios["new"] = 3
	nextSnapshot := priceData.OtherRatios()
	assert.Equal(t, 2.5, nextSnapshot["positive"])
	assert.NotContains(t, nextSnapshot, "new")
}

func TestPriceDataReplaceAndApplyOtherRatios(t *testing.T) {
	priceData := types.PriceData{}

	replaced := priceData.ReplaceOtherRatios(map[string]float64{
		"zero":     0,
		"negative": -3,
		"nan":      math.NaN(),
		"inf":      math.Inf(1),
		"one":      1,
		"duration": 2,
		"size":     1.5,
	})

	require.True(t, replaced)
	assert.Equal(t, 3.0, priceData.OtherRatioMultiplier())
	assert.Equal(t, 30.0, priceData.ApplyOtherRatiosToFloat(10))
	assert.Equal(t, 10.0, priceData.RemoveOtherRatiosFromFloat(30))
	assert.True(t, decimal.NewFromInt(30).Equal(priceData.ApplyOtherRatiosToDecimal(decimal.NewFromInt(10))))

	replaced = priceData.ReplaceOtherRatios(map[string]float64{
		"zero": 0,
		"nan":  math.NaN(),
	})

	require.False(t, replaced)
	assert.Nil(t, priceData.OtherRatios())
	assert.Equal(t, 1.0, priceData.OtherRatioMultiplier())
}

func TestTaskBillingOtherFiltersHistoricalOtherRatios(t *testing.T) {
	task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.OtherRatios = map[string]float64{
		"seconds":  2,
		"identity": 1,
		"zero":     0,
		"negative": -1,
		"nan":      math.NaN(),
		"inf":      math.Inf(1),
	}

	other := taskBillingOther(task)

	assert.Equal(t, 2.0, other["seconds"])
	assert.Equal(t, 1.0, other["identity"])
	assert.NotContains(t, other, "zero")
	assert.NotContains(t, other, "negative")
	assert.NotContains(t, other, "nan")
	assert.NotContains(t, other, "inf")
}

func TestTaskBillingContextPriceDataFiltersMultiplier(t *testing.T) {
	priceData := taskBillingContextPriceData(&model.TaskBillingContext{
		OtherRatios: map[string]float64{
			"seconds":  2,
			"size":     3,
			"identity": 1,
			"zero":     0,
			"negative": -1,
			"nan":      math.NaN(),
			"inf":      math.Inf(1),
		},
	})

	require.NotNil(t, priceData)
	assert.Equal(t, 6.0, priceData.OtherRatioMultiplier())
	assert.Equal(t, map[string]float64{
		"seconds":  2,
		"size":     3,
		"identity": 1,
	}, priceData.OtherRatios())
}

// ---------------------------------------------------------------------------
// Read-back helpers
// ---------------------------------------------------------------------------

func getUserQuota(t *testing.T, id int) int {
	t.Helper()
	var user model.User
	require.NoError(t, model.DB.Select("quota").Where("id = ?", id).First(&user).Error)
	return user.Quota
}

func getUserUsageAccounting(t *testing.T, id int) (int, int) {
	t.Helper()
	var user model.User
	require.NoError(t, model.DB.Select("used_quota", "request_count").Where("id = ?", id).First(&user).Error)
	return user.UsedQuota, user.RequestCount
}

func getChannelUsedQuota(t *testing.T, id int) int64 {
	t.Helper()
	var channel model.Channel
	require.NoError(t, model.DB.Select("used_quota").Where("id = ?", id).First(&channel).Error)
	return channel.UsedQuota
}

func getTokenRemainQuota(t *testing.T, id int) int {
	t.Helper()
	var token model.Token
	require.NoError(t, model.DB.Select("remain_quota").Where("id = ?", id).First(&token).Error)
	return token.RemainQuota
}

func getTokenUsedQuota(t *testing.T, id int) int {
	t.Helper()
	var token model.Token
	require.NoError(t, model.DB.Select("used_quota").Where("id = ?", id).First(&token).Error)
	return token.UsedQuota
}

func getSubscriptionUsed(t *testing.T, id int) int64 {
	t.Helper()
	var sub model.UserSubscription
	require.NoError(t, model.DB.Select("amount_used").Where("id = ?", id).First(&sub).Error)
	return sub.AmountUsed
}

func getTaskQuota(t *testing.T, id int64) int {
	t.Helper()
	var task model.Task
	require.NoError(t, model.DB.Select("quota").Where("id = ?", id).First(&task).Error)
	return task.Quota
}

func getMidjourneyTask(t *testing.T, id int) model.Midjourney {
	t.Helper()
	var task model.Midjourney
	require.NoError(t, model.DB.First(&task, id).Error)
	return task
}

func getLastLog(t *testing.T) *model.Log {
	t.Helper()
	var log model.Log
	err := model.LOG_DB.Order("id desc").First(&log).Error
	if err != nil {
		return nil
	}
	return &log
}

func countLogs(t *testing.T) int64 {
	t.Helper()
	var count int64
	model.LOG_DB.Model(&model.Log{}).Count(&count)
	return count
}

// ===========================================================================
// Legacy Midjourney billing tests
// ===========================================================================

func TestPrepareMidjourneyTaskBillingKeepsUnbilledMarkerClear(t *testing.T) {
	task := &model.Midjourney{Quota: 900, TokenId: 7, BillingChannelId: 8}

	prepared, err := PrepareMidjourneyTaskBilling(&relaycommon.RelayInfo{}, task, 900, false)

	require.NoError(t, err)
	assert.False(t, prepared)
	assert.Zero(t, task.Quota)
	assert.Zero(t, task.TokenId)
	assert.Zero(t, task.BillingChannelId)
}

func TestSettleMidjourneyTaskBillingRequiresPersistedTask(t *testing.T) {
	truncate(t)

	const userID, tokenID, channelID = 49, 49, 49
	const initialUserQuota, initialTokenQuota, chargedQuota = 10000, 5000, 3000
	seedUser(t, userID, initialUserQuota)
	seedToken(t, tokenID, userID, "sk-midjourney-unpersisted", initialTokenQuota)
	seedChannel(t, channelID)

	relayInfo := &relaycommon.RelayInfo{
		UserId:    userID,
		TokenId:   tokenID,
		TokenKey:  "sk-midjourney-unpersisted",
		UserQuota: initialUserQuota,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelId: channelID,
		},
	}
	task := &model.Midjourney{UserId: userID, ChannelId: channelID}
	prepared, err := PrepareMidjourneyTaskBilling(relayInfo, task, chargedQuota, true)
	require.NoError(t, err)
	require.True(t, prepared)

	billed, err := SettleMidjourneyTaskBilling(relayInfo, task, prepared)

	require.Error(t, err)
	assert.False(t, billed)
	assert.Equal(t, initialUserQuota, getUserQuota(t, userID))
	assert.Equal(t, initialTokenQuota, getTokenRemainQuota(t, tokenID))
}

func TestMidjourneyRefundRestoresEveryAccountingElementOnBillingChannel(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, billingChannelID, executionChannelID = 50, 50, 50, 51
	const initialUserQuota, initialTokenQuota, chargedQuota = 10000, 5000, 3000
	seedUser(t, userID, initialUserQuota)
	seedToken(t, tokenID, userID, "sk-midjourney", initialTokenQuota)
	seedChannel(t, billingChannelID)
	seedChannel(t, executionChannelID)

	relayInfo := &relaycommon.RelayInfo{
		UserId:     userID,
		TokenId:    tokenID,
		TokenKey:   "sk-midjourney",
		UserQuota:  initialUserQuota,
		UsingGroup: "default",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelId: billingChannelID,
		},
	}
	task := &model.Midjourney{
		UserId:    userID,
		Action:    "IMAGINE",
		MjId:      "mj-accounting-refund",
		ChannelId: executionChannelID,
		Progress:  "0%",
	}

	prepared, err := PrepareMidjourneyTaskBilling(relayInfo, task, chargedQuota, true)
	require.NoError(t, err)
	require.True(t, prepared)
	assert.Equal(t, chargedQuota, task.Quota)
	assert.Zero(t, task.TokenId)
	assert.Equal(t, billingChannelID, task.BillingChannelId)
	require.NoError(t, task.Insert())

	billed, err := SettleMidjourneyTaskBilling(relayInfo, task, prepared)
	require.NoError(t, err)
	require.True(t, billed)
	assert.Equal(t, initialUserQuota-chargedQuota, getUserQuota(t, userID))
	assert.Equal(t, initialTokenQuota-chargedQuota, getTokenRemainQuota(t, tokenID))
	persisted := getMidjourneyTask(t, task.Id)
	assert.Equal(t, chargedQuota, persisted.Quota)
	assert.Equal(t, tokenID, persisted.TokenId)
	assert.Equal(t, billingChannelID, persisted.BillingChannelId)

	seedChargedAccounting(t, userID, billingChannelID, tokenID, chargedQuota, 1)

	assert.True(t, RefundMidjourneyQuota(ctx, task, "构图失败"))
	assert.Equal(t, initialUserQuota, getUserQuota(t, userID))
	assert.Equal(t, initialTokenQuota, getTokenRemainQuota(t, tokenID))
	assert.Zero(t, getTokenUsedQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Zero(t, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Zero(t, getChannelUsedQuota(t, billingChannelID))
	assert.Zero(t, getChannelUsedQuota(t, executionChannelID))

	persisted = getMidjourneyTask(t, task.Id)
	assert.Zero(t, persisted.Quota)
	assert.Equal(t, tokenID, persisted.TokenId)
	assert.Equal(t, billingChannelID, persisted.BillingChannelId)
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, chargedQuota, log.Quota)
	assert.Equal(t, tokenID, log.TokenId)
	assert.Equal(t, billingChannelID, log.ChannelId)

	assert.True(t, RefundMidjourneyQuota(ctx, task, "duplicate poll"))
	assert.Equal(t, int64(1), countLogs(t))
}

func TestSettleMidjourneyTaskBillingFundingFailureRetainsPendingMarker(t *testing.T) {
	truncate(t)

	const userID, tokenID, channelID = 52, 52, 52
	const initialUserQuota, initialTokenQuota, chargedQuota = 10000, 5000, 3000
	seedUser(t, userID, initialUserQuota)
	seedToken(t, tokenID, userID, "sk-midjourney-funding-failure", initialTokenQuota)
	seedChannel(t, channelID)

	relayInfo := &relaycommon.RelayInfo{
		UserId:    userID,
		TokenId:   tokenID,
		TokenKey:  "sk-midjourney-funding-failure",
		UserQuota: initialUserQuota,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelId: channelID,
		},
	}
	task := &model.Midjourney{UserId: userID, MjId: "mj-funding-failure", ChannelId: channelID}
	prepared, err := PrepareMidjourneyTaskBilling(relayInfo, task, chargedQuota, true)
	require.NoError(t, err)
	require.True(t, prepared)
	require.NoError(t, task.Insert())

	require.NoError(t, model.DB.Exec(`
		CREATE TRIGGER fail_midjourney_user_update
		BEFORE UPDATE ON users
		WHEN OLD.id = 52
		BEGIN
			SELECT RAISE(ABORT, 'forced user quota failure');
		END;
	`).Error)
	t.Cleanup(func() {
		model.DB.Exec("DROP TRIGGER IF EXISTS fail_midjourney_user_update")
	})

	billed, err := SettleMidjourneyTaskBilling(relayInfo, task, prepared)

	require.Error(t, err)
	assert.False(t, billed)
	assert.Equal(t, initialUserQuota, getUserQuota(t, userID))
	assert.Equal(t, initialTokenQuota, getTokenRemainQuota(t, tokenID))
	persisted := getMidjourneyTask(t, task.Id)
	assert.Equal(t, chargedQuota, persisted.Quota)
	assert.True(t, persisted.BillingPending)
	assert.Zero(t, persisted.TokenId)
	assert.Equal(t, channelID, persisted.BillingChannelId)
	assert.False(t, RefundMidjourneyQuota(context.Background(), &persisted, "uncertain charge"))
	assert.Equal(t, initialUserQuota, getUserQuota(t, userID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Zero(t, usedQuota)
	assert.Zero(t, requestCount)
	assert.Zero(t, getChannelUsedQuota(t, channelID))
	assert.Zero(t, countLogs(t))
}

func TestSettleMidjourneyTaskBillingTokenFailureKeepsFundingRefundable(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 53, 53, 53
	const initialUserQuota, initialTokenQuota, chargedQuota = 10000, 5000, 3000
	seedUser(t, userID, initialUserQuota)
	seedToken(t, tokenID, userID, "sk-midjourney-token-failure", initialTokenQuota)
	seedChannel(t, channelID)

	relayInfo := &relaycommon.RelayInfo{
		UserId:    userID,
		TokenId:   tokenID,
		TokenKey:  "sk-midjourney-token-failure",
		UserQuota: initialUserQuota,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelId: channelID,
		},
	}
	task := &model.Midjourney{UserId: userID, MjId: "mj-token-failure", ChannelId: channelID}
	prepared, err := PrepareMidjourneyTaskBilling(relayInfo, task, chargedQuota, true)
	require.NoError(t, err)
	require.True(t, prepared)
	require.NoError(t, task.Insert())

	require.NoError(t, model.DB.Exec(`
		CREATE TRIGGER fail_midjourney_token_update
		BEFORE UPDATE ON tokens
		WHEN OLD.id = 53
		BEGIN
			SELECT RAISE(ABORT, 'forced token quota failure');
		END;
	`).Error)
	t.Cleanup(func() {
		model.DB.Exec("DROP TRIGGER IF EXISTS fail_midjourney_token_update")
	})

	billed, err := SettleMidjourneyTaskBilling(relayInfo, task, prepared)

	require.Error(t, err)
	require.True(t, billed)
	assert.Equal(t, initialUserQuota-chargedQuota, getUserQuota(t, userID))
	assert.Equal(t, initialTokenQuota, getTokenRemainQuota(t, tokenID))
	assert.Zero(t, getTokenUsedQuota(t, tokenID))
	persisted := getMidjourneyTask(t, task.Id)
	assert.Equal(t, chargedQuota, persisted.Quota)
	assert.Zero(t, persisted.TokenId)
	assert.Equal(t, channelID, persisted.BillingChannelId)

	seedChargedAccounting(t, userID, channelID, 0, chargedQuota, 1)
	assert.True(t, RefundMidjourneyQuota(ctx, task, "token settlement failed"))
	assert.Equal(t, initialUserQuota, getUserQuota(t, userID))
	assert.Equal(t, initialTokenQuota, getTokenRemainQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Zero(t, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Zero(t, getChannelUsedQuota(t, channelID))
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Zero(t, log.TokenId)
}

func TestPrepareMidjourneyTaskBillingRejectsSubscriptionBeforeCharge(t *testing.T) {
	task := &model.Midjourney{Quota: 900, TokenId: 7, BillingChannelId: 8}
	relayInfo := &relaycommon.RelayInfo{BillingSource: BillingSourceSubscription, SubscriptionId: 1}

	prepared, err := PrepareMidjourneyTaskBilling(relayInfo, task, 900, true)

	require.Error(t, err)
	assert.False(t, prepared)
	assert.Zero(t, task.Quota)
	assert.Zero(t, task.TokenId)
	assert.Zero(t, task.BillingChannelId)
}

func TestRefundMidjourneyQuotaUsesLegacyChannelFallbackWithoutTokenAdjustment(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 54, 54, 54
	const walletAfterCharge, tokenQuota, chargedQuota = 7000, 5000, 3000
	seedUser(t, userID, walletAfterCharge)
	seedToken(t, tokenID, userID, "sk-midjourney-legacy", tokenQuota)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, 0, chargedQuota, 1)
	task := &model.Midjourney{
		UserId:    userID,
		MjId:      "mj-legacy-fallback",
		Action:    "IMAGINE",
		ChannelId: channelID,
		Quota:     chargedQuota,
		TokenId:   0,
		Progress:  "0%",
	}
	require.NoError(t, task.Insert())

	assert.True(t, RefundMidjourneyQuota(ctx, task, "legacy failure"))

	assert.Equal(t, walletAfterCharge+chargedQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenQuota, getTokenRemainQuota(t, tokenID))
	assert.Zero(t, getTokenUsedQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Zero(t, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Zero(t, getChannelUsedQuota(t, channelID))
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, channelID, log.ChannelId)
	assert.Zero(t, log.TokenId)
}

// ===========================================================================
// RefundTaskQuota tests
// ===========================================================================

func TestRefundTaskQuota_Wallet(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 1, 1, 1
	const initQuota, preConsumed = 10000, 3000
	const tokenRemain = 5000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-test-key", tokenRemain)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, preConsumed, 1)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)

	assert.True(t, RefundTaskQuota(ctx, task, "task failed: upstream error"))

	// User quota should increase by preConsumed
	assert.Equal(t, initQuota+preConsumed, getUserQuota(t, userID))

	// Token remain_quota should increase, used_quota should decrease
	assert.Equal(t, tokenRemain+preConsumed, getTokenRemainQuota(t, tokenID))
	assert.Zero(t, getTokenUsedQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Zero(t, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Zero(t, getChannelUsedQuota(t, channelID))

	// A refund log should be created
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumed, log.Quota)
	assert.Equal(t, "test-model", log.ModelName)
	assert.Zero(t, task.Quota)
	assert.Zero(t, getTaskQuota(t, task.ID))
}

func TestRefundTaskQuota_Subscription(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID, subID = 2, 2, 2, 1
	const preConsumed = 2000
	const subTotal, subUsed int64 = 100000, 50000
	const tokenRemain = 8000

	seedUser(t, userID, 0)
	seedToken(t, tokenID, userID, "sk-sub-key", tokenRemain)
	seedChannel(t, channelID)
	seedSubscription(t, subID, userID, subTotal, subUsed)
	seedChargedAccounting(t, userID, channelID, tokenID, preConsumed, 1)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceSubscription, subID)
	require.NoError(t, model.DB.Create(task).Error)

	assert.True(t, RefundTaskQuota(ctx, task, "subscription task failed"))

	// Subscription used should decrease by preConsumed
	assert.Equal(t, subUsed-int64(preConsumed), getSubscriptionUsed(t, subID))

	// Token should also be refunded
	assert.Equal(t, tokenRemain+preConsumed, getTokenRemainQuota(t, tokenID))
	assert.Zero(t, getTokenUsedQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Zero(t, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Zero(t, getChannelUsedQuota(t, channelID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Zero(t, getTaskQuota(t, task.ID))
}

func TestRefundTaskQuota_ZeroQuota(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID = 3
	seedUser(t, userID, 5000)

	task := makeTask(userID, 0, 0, 0, BillingSourceWallet, 0)

	assert.True(t, RefundTaskQuota(ctx, task, "zero quota task"))

	// No change to user quota
	assert.Equal(t, 5000, getUserQuota(t, userID))

	// No log created
	assert.Equal(t, int64(0), countLogs(t))
}

func TestRefundTaskQuota_NoToken(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, channelID = 4, 4
	const initQuota, preConsumed = 10000, 1500

	seedUser(t, userID, initQuota)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, 0, preConsumed, 1)

	task := makeTask(userID, channelID, preConsumed, 0, BillingSourceWallet, 0) // TokenId=0
	require.NoError(t, model.DB.Create(task).Error)

	assert.True(t, RefundTaskQuota(ctx, task, "no token task failed"))

	// User quota refunded
	assert.Equal(t, initQuota+preConsumed, getUserQuota(t, userID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Zero(t, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Zero(t, getChannelUsedQuota(t, channelID))

	// Log created
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Zero(t, getTaskQuota(t, task.ID))
}

func TestRefundTaskQuota_FundingFailureKeepsAccountingAndPendingMarker(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, channelID, preConsumed = 5, 5, 1200
	seedUser(t, userID, 5000)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, 0, preConsumed, 1)
	task := makeTask(userID, channelID, preConsumed, 0, BillingSourceSubscription, 9999)
	task.Status = model.TaskStatusFailure
	require.NoError(t, model.DB.Create(task).Error)

	assert.False(t, RefundTaskQuota(ctx, task, "subscription missing"))
	assert.Equal(t, 5000, getUserQuota(t, userID))
	assert.Equal(t, preConsumed, task.Quota)
	assert.Equal(t, preConsumed, getTaskQuota(t, task.ID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Equal(t, preConsumed, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Equal(t, int64(preConsumed), getChannelUsedQuota(t, channelID))
	assert.Equal(t, int64(0), countLogs(t))
}

// ===========================================================================
// RecalculateTaskQuota tests
// ===========================================================================

func TestRecalculate_PositiveDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 10, 10, 10
	const initQuota, preConsumed = 10000, 2000
	const actualQuota = 3000 // under-charged by 1000
	const tokenRemain = 5000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-recalc-pos", tokenRemain)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, preConsumed, 1)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)

	RecalculateTaskQuota(ctx, task, actualQuota, "adaptor adjustment")

	// User quota should decrease by the delta (1000 additional charge)
	assert.Equal(t, initQuota-(actualQuota-preConsumed), getUserQuota(t, userID))

	// Token should also be charged the delta
	assert.Equal(t, tokenRemain-(actualQuota-preConsumed), getTokenRemainQuota(t, tokenID))
	assert.Equal(t, actualQuota, getTokenUsedQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Equal(t, actualQuota, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Equal(t, int64(actualQuota), getChannelUsedQuota(t, channelID))

	// task.Quota should be updated to actualQuota
	assert.Equal(t, actualQuota, task.Quota)

	// Log type should be Consume (additional charge)
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeConsume, log.Type)
	assert.Equal(t, actualQuota-preConsumed, log.Quota)
}

func TestRecalculate_NegativeDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 11, 11, 11
	const initQuota, preConsumed = 10000, 5000
	const actualQuota = 3000 // over-charged by 2000
	const tokenRemain = 5000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-recalc-neg", tokenRemain)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, preConsumed, 1)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)

	RecalculateTaskQuota(ctx, task, actualQuota, "adaptor adjustment")

	// User quota should increase by abs(delta) = 2000 (refund overpayment)
	assert.Equal(t, initQuota+(preConsumed-actualQuota), getUserQuota(t, userID))

	// Token should be refunded the difference
	assert.Equal(t, tokenRemain+(preConsumed-actualQuota), getTokenRemainQuota(t, tokenID))
	assert.Equal(t, actualQuota, getTokenUsedQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Equal(t, actualQuota, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Equal(t, int64(actualQuota), getChannelUsedQuota(t, channelID))

	// task.Quota updated
	assert.Equal(t, actualQuota, task.Quota)

	// Log type should be Refund
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumed-actualQuota, log.Quota)
}

func TestRecalculate_ZeroDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID = 12
	const initQuota, preConsumed = 10000, 3000

	seedUser(t, userID, initQuota)

	task := makeTask(userID, 0, preConsumed, 0, BillingSourceWallet, 0)

	RecalculateTaskQuota(ctx, task, preConsumed, "exact match")

	// No change to user quota
	assert.Equal(t, initQuota, getUserQuota(t, userID))

	// No log created (delta is zero)
	assert.Equal(t, int64(0), countLogs(t))
}

func TestRecalculate_ActualQuotaZero(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID = 13
	const initQuota = 10000

	seedUser(t, userID, initQuota)

	task := makeTask(userID, 0, 5000, 0, BillingSourceWallet, 0)

	RecalculateTaskQuota(ctx, task, 0, "zero actual")

	// No change (early return)
	assert.Equal(t, initQuota, getUserQuota(t, userID))
	assert.Equal(t, int64(0), countLogs(t))
}

func TestRecalculate_Subscription_NegativeDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID, subID = 14, 14, 14, 2
	const preConsumed = 5000
	const actualQuota = 2000 // over-charged by 3000
	const subTotal, subUsed int64 = 100000, 50000
	const tokenRemain = 8000

	seedUser(t, userID, 0)
	seedToken(t, tokenID, userID, "sk-sub-recalc", tokenRemain)
	seedChannel(t, channelID)
	seedSubscription(t, subID, userID, subTotal, subUsed)
	seedChargedAccounting(t, userID, channelID, tokenID, preConsumed, 1)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceSubscription, subID)
	require.NoError(t, model.DB.Create(task).Error)

	RecalculateTaskQuota(ctx, task, actualQuota, "subscription over-charge")

	// Subscription used should decrease by delta (refund 3000)
	assert.Equal(t, subUsed-int64(preConsumed-actualQuota), getSubscriptionUsed(t, subID))

	// Token refunded
	assert.Equal(t, tokenRemain+(preConsumed-actualQuota), getTokenRemainQuota(t, tokenID))
	assert.Equal(t, actualQuota, getTokenUsedQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Equal(t, actualQuota, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Equal(t, int64(actualQuota), getChannelUsedQuota(t, channelID))

	assert.Equal(t, actualQuota, task.Quota)

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}

// ===========================================================================
// CAS + Billing integration tests
// Simulates the flow in updateVideoSingleTask (service/task_polling.go)
// ===========================================================================

// simulatePollBilling reproduces the CAS + billing logic from updateVideoSingleTask.
// It takes a persisted task (already in DB), applies the new status, and performs
// the conditional update + billing exactly as the polling loop does.
func simulatePollBilling(ctx context.Context, task *model.Task, newStatus model.TaskStatus, actualQuota int) {
	snap := task.Snapshot()

	shouldRefund := false
	shouldSettle := false
	quota := task.Quota

	task.Status = newStatus
	switch string(newStatus) {
	case model.TaskStatusSuccess:
		task.Progress = "100%"
		task.FinishTime = 9999
		shouldSettle = true
	case model.TaskStatusFailure:
		task.Progress = "100%"
		task.FinishTime = 9999
		task.FailReason = "upstream error"
		if quota != 0 {
			shouldRefund = true
		}
	default:
		task.Progress = "50%"
	}

	isDone := task.Status == model.TaskStatus(model.TaskStatusSuccess) || task.Status == model.TaskStatus(model.TaskStatusFailure)
	if isDone && snap.Status != task.Status {
		won, err := task.UpdateWithStatus(snap.Status)
		if err != nil {
			shouldRefund = false
			shouldSettle = false
		} else if !won {
			shouldRefund = false
			shouldSettle = false
		}
	} else if !snap.Equal(task.Snapshot()) {
		_, _ = task.UpdateWithStatus(snap.Status)
	}

	if shouldSettle && actualQuota > 0 {
		RecalculateTaskQuota(ctx, task, actualQuota, "test settle")
	}
	if shouldRefund {
		RefundTaskQuota(ctx, task, task.FailReason)
	}
}

func TestCASGuardedRefund_Win(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 20, 20, 20
	const initQuota, preConsumed = 10000, 4000
	const tokenRemain = 6000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-cas-refund-win", tokenRemain)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, preConsumed, 1)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatus(model.TaskStatusInProgress)
	require.NoError(t, model.DB.Create(task).Error)

	simulatePollBilling(ctx, task, model.TaskStatus(model.TaskStatusFailure), 0)

	// CAS wins: task in DB should now be FAILURE
	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, reloaded.Status)
	assert.Zero(t, reloaded.Quota)

	// Refund should have happened
	assert.Equal(t, initQuota+preConsumed, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain+preConsumed, getTokenRemainQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Zero(t, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Zero(t, getChannelUsedQuota(t, channelID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}

func TestCASGuardedRefund_Lose(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 21, 21, 21
	const initQuota, preConsumed = 10000, 4000
	const tokenRemain = 6000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-cas-refund-lose", tokenRemain)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, preConsumed, 1)

	// Create task with IN_PROGRESS in DB
	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatus(model.TaskStatusInProgress)
	require.NoError(t, model.DB.Create(task).Error)

	// Simulate another process already transitioning to FAILURE
	model.DB.Model(&model.Task{}).Where("id = ?", task.ID).Update("status", model.TaskStatusFailure)

	// Our process still has the old in-memory state (IN_PROGRESS) and tries to transition
	// task.Status is still IN_PROGRESS in the snapshot
	simulatePollBilling(ctx, task, model.TaskStatus(model.TaskStatusFailure), 0)

	// CAS lost: user quota should NOT change (no double refund)
	assert.Equal(t, initQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Equal(t, preConsumed, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Equal(t, int64(preConsumed), getChannelUsedQuota(t, channelID))

	// No billing log should be created
	assert.Equal(t, int64(0), countLogs(t))
}

func TestCASGuardedSettle_Win(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 22, 22, 22
	const initQuota, preConsumed = 10000, 5000
	const actualQuota = 3000 // over-charged, should get partial refund
	const tokenRemain = 8000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-cas-settle-win", tokenRemain)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, preConsumed, 1)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatus(model.TaskStatusInProgress)
	require.NoError(t, model.DB.Create(task).Error)

	simulatePollBilling(ctx, task, model.TaskStatus(model.TaskStatusSuccess), actualQuota)

	// CAS wins: task should be SUCCESS
	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusSuccess, reloaded.Status)

	// Settlement should refund the over-charge (5000 - 3000 = 2000 back to user)
	assert.Equal(t, initQuota+(preConsumed-actualQuota), getUserQuota(t, userID))
	assert.Equal(t, tokenRemain+(preConsumed-actualQuota), getTokenRemainQuota(t, tokenID))
	usedQuota, requestCount := getUserUsageAccounting(t, userID)
	assert.Equal(t, actualQuota, usedQuota)
	assert.Equal(t, 1, requestCount)
	assert.Equal(t, int64(actualQuota), getChannelUsedQuota(t, channelID))

	// task.Quota should be updated to actualQuota
	assert.Equal(t, actualQuota, task.Quota)
}

func TestNonTerminalUpdate_NoBilling(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, channelID = 23, 23
	const initQuota, preConsumed = 10000, 3000

	seedUser(t, userID, initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, 0, BillingSourceWallet, 0)
	task.Status = model.TaskStatus(model.TaskStatusInProgress)
	task.Progress = "20%"
	require.NoError(t, model.DB.Create(task).Error)

	// Simulate a non-terminal poll update (still IN_PROGRESS, progress changed)
	simulatePollBilling(ctx, task, model.TaskStatus(model.TaskStatusInProgress), 0)

	// User quota should NOT change
	assert.Equal(t, initQuota, getUserQuota(t, userID))

	// No billing log
	assert.Equal(t, int64(0), countLogs(t))

	// Task progress should be updated in DB
	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.Equal(t, "50%", reloaded.Progress)
}

// ===========================================================================
// Mock adaptor for settleTaskBillingOnComplete tests
// ===========================================================================

type mockAdaptor struct {
	adjustReturn int
}

func (m *mockAdaptor) Init(_ *relaycommon.RelayInfo) {}
func (m *mockAdaptor) FetchTask(string, string, map[string]any, string) (*http.Response, error) {
	return nil, nil
}
func (m *mockAdaptor) ParseTaskResult([]byte) (*relaycommon.TaskInfo, error) { return nil, nil }
func (m *mockAdaptor) AdjustBillingOnComplete(_ *model.Task, _ *relaycommon.TaskInfo) int {
	return m.adjustReturn
}

// ===========================================================================
// PerCallBilling tests - settleTaskBillingOnComplete
// ===========================================================================

func TestSettle_PerCallBilling_SkipsAdaptorAdjust(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 30, 30, 30
	const initQuota, preConsumed = 10000, 5000
	const tokenRemain = 8000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-percall-adaptor", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.PerCallBilling = true

	adaptor := &mockAdaptor{adjustReturn: 2000}
	taskResult := &relaycommon.TaskInfo{Status: model.TaskStatusSuccess}

	settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)

	// Per-call: no adjustment despite adaptor returning 2000
	assert.Equal(t, initQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))
	assert.Equal(t, preConsumed, task.Quota)
	assert.Equal(t, int64(0), countLogs(t))
}

func TestSettle_PerCallBilling_SkipsTotalTokens(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 31, 31, 31
	const initQuota, preConsumed = 10000, 4000
	const tokenRemain = 7000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-percall-tokens", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.PerCallBilling = true

	adaptor := &mockAdaptor{adjustReturn: 0}
	taskResult := &relaycommon.TaskInfo{Status: model.TaskStatusSuccess, TotalTokens: 9999}

	settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)

	// Per-call: no recalculation by tokens
	assert.Equal(t, initQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))
	assert.Equal(t, preConsumed, task.Quota)
	assert.Equal(t, int64(0), countLogs(t))
}

func TestSettle_NonPerCallBilling_AppliesAdaptorAdjustment(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 32, 32, 32
	const initQuota, preConsumed = 10000, 5000
	const adaptorQuota = 3000
	const tokenRemain = 8000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-nonpercall-adj", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)
	// PerCallBilling defaults to false

	adaptor := &mockAdaptor{adjustReturn: adaptorQuota}
	taskResult := &relaycommon.TaskInfo{Status: model.TaskStatusSuccess}

	settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)

	// Non-per-call: adaptor adjustment applies (refund 2000)
	assert.Equal(t, initQuota+(preConsumed-adaptorQuota), getUserQuota(t, userID))
	assert.Equal(t, tokenRemain+(preConsumed-adaptorQuota), getTokenRemainQuota(t, tokenID))
	assert.Equal(t, adaptorQuota, task.Quota)

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}

// Characterization of existing billing: a request begun after a transfer can
// cost more than its precharge. The excess is recorded as negative balance.
// This is distinct from transferring funds while an earlier request is active.
func TestWalletChargeAfterCodeIssuanceCanExceedPrecharge(t *testing.T) {
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Redemption{}, &model.UserBalancePackage{}))
	const userID = 973
	seedUser(t, userID, 100)
	t.Cleanup(func() {
		model.DB.Unscoped().Where("user_id = ?", userID).Delete(&model.Redemption{})
		model.DB.Where("user_id = ?", userID).Delete(&model.UserBalancePackage{})
	})
	keys, err := model.CreateResellerBalanceCodes(userID, 90, 1, "before-request")
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, 10, getUserQuota(t, userID))
	hold, err := model.BeginWalletTransferHold(userID)
	require.NoError(t, err)
	funding := &WalletFunding{userId: userID, holdID: hold}
	require.NoError(t, funding.PreConsume(10))
	require.Equal(t, 0, getUserQuota(t, userID))
	require.NoError(t, funding.Settle(10))
	require.Equal(t, -10, getUserQuota(t, userID))
	require.NoError(t, model.ResolveWalletTransferHold(userID, hold, 0))
	var code model.Redemption
	require.NoError(t, model.DB.Where("user_id = ?", userID).First(&code).Error)
	require.Equal(t, 90, code.Quota)
	require.Equal(t, common.RedemptionCodeStatusEnabled, code.Status)
}

func TestWalletFundingJournalPrechargeSettlementAndRetry(t *testing.T) {
	truncate(t)
	seedUser(t, 982, 100)
	holdID, err := model.BeginWalletTransferHold(982)
	require.NoError(t, err)
	funding := &WalletFunding{userId: 982, holdID: holdID}
	require.NoError(t, funding.PreConsume(60))
	require.NoError(t, funding.PreConsume(60))
	require.Equal(t, 40, getUserQuota(t, 982))
	require.NoError(t, funding.Settle(10))
	require.NoError(t, funding.Settle(10))
	require.Equal(t, 30, getUserQuota(t, 982))
	require.Error(t, funding.Settle(11))
	require.NoError(t, model.ResolveWalletTransferHold(982, holdID, 0))
}

func TestWalletExtraReservationAndRollbackAreJournaled(t *testing.T) {
	truncate(t)
	seedUser(t, 983, 100)
	holdID, err := model.BeginWalletTransferHold(983)
	require.NoError(t, err)
	funding := &WalletFunding{userId: 983, holdID: holdID}
	require.NoError(t, funding.PreConsume(20))
	session := &BillingSession{funding: funding}
	require.Nil(t, session.reserveFunding(10))
	require.Equal(t, 70, getUserQuota(t, 983))
	session.rollbackFundingReserve(10)
	require.Equal(t, 80, getUserQuota(t, 983))
	require.Nil(t, session.reserveFunding(15))
	require.Equal(t, 65, getUserQuota(t, 983))
	require.NoError(t, funding.Refund())
	require.Equal(t, 100, getUserQuota(t, 983))
	require.NoError(t, model.ResolveWalletTransferHold(983, holdID, 0))
}

func TestLegacyAndViolationWalletEventsAreIndependentlyIdempotent(t *testing.T) {
	truncate(t)
	seedUser(t, 984, 100)
	holdID, err := model.BeginWalletTransferHold(984)
	require.NoError(t, err)
	info := &relaycommon.RelayInfo{UserId: 984, IsPlayground: true}
	for i := 0; i < 2; i++ {
		result, err := postConsumeQuotaWithHold(info, 20, 0, false, holdID, "legacy-settlement")
		require.NoError(t, err)
		require.True(t, result.FundingApplied)
		result, err = postConsumeQuotaWithHold(info, 10, 0, false, holdID, "violation-fee")
		require.NoError(t, err)
		require.True(t, result.FundingApplied)
	}
	require.Equal(t, 70, getUserQuota(t, 984))
	_, err = postConsumeQuotaWithHold(info, 11, 0, false, holdID, "violation-fee")
	require.ErrorIs(t, err, model.ErrWalletHoldConflict)
	require.NoError(t, model.ResolveWalletTransferHold(984, holdID, 0))
}

func TestMidjourneyChargeUsesRequestHoldJournal(t *testing.T) {
	truncate(t)
	seedUser(t, 985, 100)
	holdID, err := model.BeginWalletTransferHold(985)
	require.NoError(t, err)
	info := &relaycommon.RelayInfo{UserId: 985, IsPlayground: true}
	task := &model.Midjourney{UserId: 985, MjId: "journaled-mj"}
	prepared, err := PrepareMidjourneyTaskBilling(info, task, 20, true)
	require.NoError(t, err)
	require.NoError(t, task.Insert())
	applied, err := SettleMidjourneyTaskBillingWithHold(info, task, prepared, holdID)
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, 80, getUserQuota(t, 985))
	persisted := getMidjourneyTask(t, task.Id)
	require.False(t, persisted.BillingPending)
	var event model.WalletHoldEvent
	require.NoError(t, model.DB.Where("hold_id = ? AND event_key = ?", holdID, "midjourney-charge").First(&event).Error)
	require.Equal(t, -20, event.Delta)
	require.True(t, RefundMidjourneyQuota(context.Background(), task, "failure"))
	require.Equal(t, 100, getUserQuota(t, 985))
	require.NoError(t, model.ResolveWalletTransferHold(985, holdID, 0))
}

func TestRealtimeReservationsAndFinalSettlementChargeOnlyOnce(t *testing.T) {
	truncate(t)
	seedUser(t, 986, 10000)
	holdID, err := model.BeginWalletTransferHold(986)
	require.NoError(t, err)
	funding := &WalletFunding{userId: 986, holdID: holdID}
	require.NoError(t, funding.PreConsume(50))
	info := &relaycommon.RelayInfo{UserId: 986, IsPlayground: true, OriginModelName: "realtime-test-model", UsingGroup: "default"}
	session := &BillingSession{relayInfo: info, funding: funding, preConsumedQuota: 50, tokenConsumed: 50}
	info.Billing = session
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/realtime", nil)
	usage := &dto.RealtimeUsage{TotalTokens: 10, InputTokens: 10, InputTokenDetails: dto.InputTokenDetails{TextTokens: 10}}
	require.NoError(t, PreWssConsumeQuota(ctx, info, usage))
	first := ctx.GetInt("wallet_realtime_reserved_quota")
	require.Positive(t, first)
	require.NoError(t, PreWssConsumeQuota(ctx, info, usage))
	total := ctx.GetInt("wallet_realtime_reserved_quota")
	require.Equal(t, 2*first, total)
	require.Equal(t, 10000-max(50, total), getUserQuota(t, 986))
	require.NoError(t, session.Settle(total))
	require.Equal(t, 10000-total, getUserQuota(t, 986), "the per-turn reserve must not be charged again at final settlement")
	require.NoError(t, model.ResolveWalletTransferHold(986, holdID, 0))
}

func TestUncertainReservationPreventsFinalSettlement(t *testing.T) {
	session := &BillingSession{reserveUncertain: true}
	require.Error(t, session.Settle(10))
}

func TestTokenShortageDoesNotLeaveAnUncertainWalletHold(t *testing.T) {
	truncate(t)
	seedUser(t, 987, 100)
	seedToken(t, 987, 987, "short-token", 5)
	holdID, err := model.BeginWalletTransferHold(987)
	require.NoError(t, err)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{UserId: 987, TokenId: 987, TokenKey: "short-token"}
	funding := &WalletFunding{userId: 987, holdID: holdID, markUncertain: func() { ctx.Set(common.WalletTransferHoldRetainContextKey, true) }}
	session := &BillingSession{relayInfo: info, funding: funding}
	apiErr := session.preConsume(ctx, 10)
	require.ErrorIs(t, apiErr, ErrInsufficientTokenQuota)
	require.False(t, ctx.GetBool(common.WalletTransferHoldRetainContextKey))
	require.Equal(t, 100, getUserQuota(t, 987))

	require.NoError(t, funding.PreConsume(10))
	session.preConsumedQuota = 10
	err = session.Reserve(20)
	require.ErrorIs(t, err, ErrInsufficientTokenQuota)
	require.False(t, session.reserveUncertain)
	require.False(t, ctx.GetBool(common.WalletTransferHoldRetainContextKey))
	require.Equal(t, 90, getUserQuota(t, 987), "failed token reservation rolls back its extra wallet debit")
	require.NoError(t, funding.Refund())
	require.NoError(t, model.ResolveWalletTransferHold(987, holdID, 0))
}

func TestHeldWalletDoesNotUseTrustedZeroPrecharge(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{TokenUnlimited: true, UserQuota: 2 * common.GetTrustQuota()}
	plain := &BillingSession{relayInfo: info, funding: &WalletFunding{userId: 1}}
	held := &BillingSession{relayInfo: info, funding: &WalletFunding{userId: 1, holdID: "held"}}
	require.True(t, plain.shouldTrust(ctx))
	require.False(t, held.shouldTrust(ctx))
}

func TestMidjourneyFixedPriceIsReservedBeforeWorkAndNotChargedTwice(t *testing.T) {
	truncate(t)
	seedUser(t, 988, 100)
	hold, err := model.BeginWalletTransferHold(988)
	require.NoError(t, err)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(common.WalletTransferHoldContextKey, hold)
	reserved, err := ReserveMidjourneyRequest(ctx, 988, 70, true)
	require.NoError(t, err)
	require.True(t, reserved)
	require.Equal(t, 30, getUserQuota(t, 988))
	second, err := model.BeginWalletTransferHold(988)
	require.NoError(t, err)
	other, _ := gin.CreateTestContext(httptest.NewRecorder())
	other.Set(common.WalletTransferHoldContextKey, second)
	reserved2, err := ReserveMidjourneyRequest(other, 988, 70, true)
	require.ErrorIs(t, err, ErrInsufficientWalletQuota)
	require.False(t, reserved2)
	require.False(t, other.GetBool(common.WalletTransferHoldRetainContextKey))
	require.NoError(t, model.ResolveWalletTransferHold(988, second, 0))
	info := &relaycommon.RelayInfo{UserId: 988, IsPlayground: true}
	task := &model.Midjourney{UserId: 988, MjId: "preauthorized", WalletHoldID: hold}
	prepared, err := PrepareMidjourneyTaskBilling(info, task, 70, true)
	require.NoError(t, err)
	require.NoError(t, task.Insert())
	applied, err := SettleMidjourneyTaskBillingReserved(info, task, prepared, hold, true)
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, 30, getUserQuota(t, 988))
	require.False(t, getMidjourneyTask(t, task.Id).BillingPending)
	require.True(t, RefundMidjourneyQuota(context.Background(), task, "failed"))
	require.Equal(t, 100, getUserQuota(t, 988))
	require.NoError(t, model.ResolveWalletTransferHold(988, hold, 0))
}

func TestMidjourneyUnbilledResponseRefundsReservationIdempotently(t *testing.T) {
	truncate(t)
	seedUser(t, 989, 100)
	hold, err := model.BeginWalletTransferHold(989)
	require.NoError(t, err)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(common.WalletTransferHoldContextKey, hold)
	reserved, err := ReserveMidjourneyRequest(ctx, 989, 70, true)
	require.NoError(t, err)
	require.True(t, reserved)
	require.NoError(t, ReleaseMidjourneyRequestReservation(ctx, 989, 70))
	require.NoError(t, ReleaseMidjourneyRequestReservation(ctx, 989, 70))
	require.Equal(t, 100, getUserQuota(t, 989))
	require.NoError(t, model.ResolveWalletTransferHold(989, hold, 0))
}

func TestMidjourneyCannotRefundMissingReservation(t *testing.T) {
	truncate(t)
	seedUser(t, 990, 100)
	hold, err := model.BeginWalletTransferHold(990)
	require.NoError(t, err)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(common.WalletTransferHoldContextKey, hold)
	require.Error(t, ReleaseMidjourneyRequestReservation(ctx, 990, 70))
	require.True(t, ctx.GetBool(common.WalletTransferHoldRetainContextKey))
	require.Equal(t, 100, getUserQuota(t, 990))
	require.NoError(t, model.ResolveWalletTransferHold(990, hold, 0))
}

func TestMidjourneyFinalizeAndReleaseAreMutuallyExclusive(t *testing.T) {
	truncate(t)
	seedUser(t, 991, 100)
	hold, err := model.BeginWalletTransferHold(991)
	require.NoError(t, err)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(common.WalletTransferHoldContextKey, hold)
	reserved, err := ReserveMidjourneyRequest(ctx, 991, 70, true)
	require.NoError(t, err)
	require.True(t, reserved)
	info := &relaycommon.RelayInfo{UserId: 991, IsPlayground: true}
	task := &model.Midjourney{UserId: 991, MjId: "decision-race", WalletHoldID: hold}
	prepared, err := PrepareMidjourneyTaskBilling(info, task, 70, true)
	require.NoError(t, err)
	require.NoError(t, task.Insert())
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	var finalErr, releaseErr error
	go func() {
		defer wg.Done()
		<-start
		_, finalErr = SettleMidjourneyTaskBillingReserved(info, task, prepared, hold, true)
	}()
	go func() { defer wg.Done(); <-start; releaseErr = ReleaseMidjourneyRequestReservation(ctx, 991, 70) }()
	close(start)
	wg.Wait()
	require.NotEqual(t, finalErr == nil, releaseErr == nil)
	if releaseErr == nil {
		require.Equal(t, 100, getUserQuota(t, 991))
	} else {
		require.Equal(t, 30, getUserQuota(t, 991))
	}
	require.NoError(t, model.ResolveWalletTransferHold(991, hold, 0))
}

func TestMidjourneyRefundIntentSurvivesCrashAndAtomicFailure(t *testing.T) {
	truncate(t)
	const userID, tokenID, channelID, quota = 992, 992, 992, 30
	seedUser(t, userID, 70)
	seedToken(t, tokenID, userID, "sk-refund-recovery", 70)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, quota, 1)
	task := &model.Midjourney{UserId: userID, MjId: "refund-recovery", Status: "IN_PROGRESS", Progress: "10%", Quota: quota, TokenId: tokenID, ChannelId: channelID}
	require.NoError(t, task.Insert())
	task.Status = "FAILURE"
	task.Progress = "100%"
	task.RefundPending = true
	won, err := task.UpdateWithStatus("IN_PROGRESS")
	require.NoError(t, err)
	require.True(t, won)
	// Simulate a process dying after its status commit and a stale poller.
	stale := *task
	stale.RefundPending = false
	won, err = stale.UpdateWithStatus("FAILURE")
	require.NoError(t, err)
	require.True(t, won)
	require.True(t, getMidjourneyTask(t, task.Id).RefundPending)
	require.True(t, model.HasUnfinishedMidjourneyTasks())
	require.Len(t, model.GetAllUnFinishTasks(), 1)

	require.NoError(t, model.DB.Exec(`CREATE TRIGGER fail_refund_token BEFORE UPDATE ON tokens WHEN OLD.id = 992 BEGIN SELECT RAISE(ABORT, 'forced token refund failure'); END;`).Error)
	t.Cleanup(func() { model.DB.Exec("DROP TRIGGER IF EXISTS fail_refund_token") })
	restarted := getMidjourneyTask(t, task.Id)
	require.False(t, RefundMidjourneyQuota(context.Background(), &restarted, "recovery"))
	require.Equal(t, 70, getUserQuota(t, userID))
	require.Equal(t, 70, getTokenRemainQuota(t, tokenID))
	require.True(t, getMidjourneyTask(t, task.Id).RefundPending)
	require.NoError(t, model.DB.Exec("DROP TRIGGER fail_refund_token").Error)
	restarted = getMidjourneyTask(t, task.Id)
	require.True(t, RefundMidjourneyQuota(context.Background(), &restarted, "recovery"))
	require.Equal(t, 100, getUserQuota(t, userID))
	require.Equal(t, 100, getTokenRemainQuota(t, tokenID))
	used, count := getUserUsageAccounting(t, userID)
	require.Zero(t, used)
	require.Equal(t, 1, count)
	require.Zero(t, getChannelUsedQuota(t, channelID))
	persisted := getMidjourneyTask(t, task.Id)
	require.Zero(t, persisted.Quota)
	require.False(t, persisted.RefundPending)
	require.False(t, model.HasUnfinishedMidjourneyTasks())
	require.True(t, RefundMidjourneyQuota(context.Background(), &restarted, "replay"))
	require.Equal(t, 100, getUserQuota(t, userID))
}

func TestMidjourneyTokenRefundOverflowKeepsEntireRefundPending(t *testing.T) {
	truncate(t)
	const userID, tokenID, channelID, quota = 993, 993, 993, 30
	seedUser(t, userID, 70)
	seedToken(t, tokenID, userID, "sk-overflow-refund", common.MaxQuota)
	seedChannel(t, channelID)
	seedChargedAccounting(t, userID, channelID, tokenID, quota, 1)
	task := &model.Midjourney{UserId: userID, MjId: "overflow-recovery", Status: "FAILURE", Progress: "100%", Quota: quota, TokenId: tokenID, ChannelId: channelID, RefundPending: true}
	require.NoError(t, task.Insert())
	require.False(t, RefundMidjourneyQuota(context.Background(), task, "overflow"))
	require.Equal(t, 70, getUserQuota(t, userID))
	require.Equal(t, common.MaxQuota, getTokenRemainQuota(t, tokenID))
	require.True(t, getMidjourneyTask(t, task.Id).RefundPending)
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", tokenID).Update("remain_quota", 70).Error)
	require.True(t, RefundMidjourneyQuota(context.Background(), task, "retry"))
	require.Equal(t, 100, getUserQuota(t, userID))
	require.Equal(t, 100, getTokenRemainQuota(t, tokenID))
}

func TestMidjourneyReservationAtomicallyCoversTokenAndTask(t *testing.T) {
	truncate(t)
	const userID, tokenID, quota = 994, 994, 30
	seedUser(t, userID, 100)
	seedToken(t, tokenID, userID, "sk-mj-atomic", 29)
	hold, err := model.BeginWalletTransferHold(userID)
	require.NoError(t, err)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(common.WalletTransferHoldContextKey, hold)
	ctx.Set("token_id", tokenID)
	reserved, err := ReserveMidjourneyRequest(ctx, userID, quota, true)
	require.ErrorIs(t, err, ErrInsufficientWalletQuota)
	require.False(t, reserved)
	require.Equal(t, 100, getUserQuota(t, userID))
	require.Equal(t, 29, getTokenRemainQuota(t, tokenID))
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", tokenID).Update("remain_quota", 100).Error)
	reserved, err = ReserveMidjourneyRequest(ctx, userID, quota, true)
	require.NoError(t, err)
	require.True(t, reserved)
	require.Equal(t, 70, getUserQuota(t, userID))
	require.Equal(t, 70, getTokenRemainQuota(t, tokenID))
	require.Error(t, model.ResolveWalletTransferHold(userID, hold, 0))
	info := &relaycommon.RelayInfo{UserId: userID, TokenId: tokenID, TokenKey: "sk-mj-atomic", UserQuota: 1000000}
	task := &model.Midjourney{UserId: userID, MjId: "atomic-reserved-task", WalletHoldID: hold}
	prepared, err := PrepareMidjourneyTaskBilling(info, task, quota, true)
	require.NoError(t, err)
	require.NoError(t, task.Insert())
	require.NoError(t, model.DB.Exec(`CREATE TRIGGER fail_mj_finalize BEFORE UPDATE ON midjourneys BEGIN SELECT RAISE(ABORT, 'injected marker failure'); END;`).Error)
	t.Cleanup(func() { model.DB.Exec("DROP TRIGGER IF EXISTS fail_mj_finalize") })
	applied, err := SettleMidjourneyTaskBillingReserved(info, task, prepared, hold, true)
	require.Error(t, err)
	require.False(t, applied)
	require.True(t, getMidjourneyTask(t, task.Id).BillingPending)
	var count int64
	require.NoError(t, model.DB.Model(&model.WalletHoldEvent{}).Where("hold_id = ? AND event_key = ?", hold, "midjourney-decision").Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, model.DB.Exec("DROP TRIGGER fail_mj_finalize").Error)
	for i := 0; i < 2; i++ {
		applied, err = SettleMidjourneyTaskBillingReserved(info, task, prepared, hold, true)
		require.NoError(t, err)
		require.Equal(t, i == 0, applied)
	}
	require.Equal(t, 70, getUserQuota(t, userID))
	require.Equal(t, 70, getTokenRemainQuota(t, tokenID))
	require.Equal(t, quota, getTokenUsedQuota(t, tokenID))
	persisted := getMidjourneyTask(t, task.Id)
	require.False(t, persisted.BillingPending)
	require.Equal(t, tokenID, persisted.TokenId)
	require.NoError(t, model.ResolveWalletTransferHold(userID, hold, 0))
}

func TestMidjourneyUnbilledReleaseRestoresTokenAndWalletOnce(t *testing.T) {
	truncate(t)
	const userID, tokenID = 995, 995
	seedUser(t, userID, 100)
	seedToken(t, tokenID, userID, "sk-mj-release", 100)
	hold, err := model.BeginWalletTransferHold(userID)
	require.NoError(t, err)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(common.WalletTransferHoldContextKey, hold)
	ctx.Set("token_id", tokenID)
	ok, err := ReserveMidjourneyRequest(ctx, userID, 30, true)
	require.NoError(t, err)
	require.True(t, ok)
	for i := 0; i < 2; i++ {
		require.NoError(t, ReleaseMidjourneyRequestReservation(ctx, userID, 30))
	}
	require.Equal(t, 100, getUserQuota(t, userID))
	require.Equal(t, 100, getTokenRemainQuota(t, tokenID))
	require.Zero(t, getTokenUsedQuota(t, tokenID))
	require.NoError(t, model.ResolveWalletTransferHold(userID, hold, 0))
}
