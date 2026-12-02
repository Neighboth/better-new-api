package service

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRefundTaskQuotaRestoresReferralAndWalletSeparately(t *testing.T) {
	origDB := model.DB
	origLogDB := model.LOG_DB
	origBatch := common.BatchUpdateEnabled
	origRedis := common.RedisEnabled
	common.BatchUpdateEnabled = false
	common.RedisEnabled = false

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Task{}, &model.Log{}, &model.WalletTransferHold{}, &model.WalletHoldEvent{}, &model.Channel{}))
	model.DB = db
	model.LOG_DB = db
	defer func() {
		model.DB = origDB
		model.LOG_DB = origLogDB
		common.BatchUpdateEnabled = origBatch
		common.RedisEnabled = origRedis
	}()

	// Case 1: 100% funded by referral balance ($1 real / $5 display -> drained to 0)
	// User also has $10 in main quota column — refund must NOT touch main quota!
	u1 := model.User{
		Id:                  301,
		Username:            "refonly",
		AffCode:             "REF301",
		Quota:               5000000, // $10 main quota
		UsedQuota:           0,
		ReferralQuota:       0,       // drained from 500000
		ReferralDisplay:     0,       // drained from 2500000
		ReferralUsedDisplay: 2500000, // $5 display used
	}
	require.NoError(t, db.Create(&u1).Error)

	task1 := &model.Task{
		TaskID:  "vid-ref-only-1",
		UserId:  301,
		Quota:   500000,
		Status:  model.TaskStatusFailure,
		PrivateData: model.TaskPrivateData{
			BillingSource:   BillingSourceWallet,
			ReferralQuota:   500000,
			ReferralDisplay: 2500000,
		},
	}
	require.NoError(t, db.Create(task1).Error)

	ok := RefundTaskQuota(context.Background(), task1, "video generation failed")
	require.True(t, ok)

	var after1 model.User
	require.NoError(t, db.First(&after1, 301).Error)
	assert.Equal(t, 5000000, after1.Quota, "main quota column must NOT receive referral refund")
	assert.Equal(t, int64(500000), after1.ReferralQuota, "referral_quota must be restored")
	assert.Equal(t, int64(2500000), after1.ReferralDisplay, "referral_display must be restored to exact original display amount")
	assert.Equal(t, int64(0), after1.ReferralUsedDisplay, "referral_used_display must return to 0")

	// Case 2: Split funding via atomic held refund (300000 referral + 700000 wallet quota)
	u2 := model.User{
		Id:                  302,
		Username:            "splitref",
		AffCode:             "SPL302",
		Quota:               1000000,
		UsedQuota:           700000,
		ReferralQuota:       0,
		ReferralDisplay:     0,
		ReferralUsedDisplay: 600000,
	}
	require.NoError(t, db.Create(&u2).Error)

	holdID := "hold-split-302"
	require.NoError(t, db.Create(&model.WalletTransferHold{
		ID:     holdID,
		UserID: 302,
		State:  "open",
	}).Error)

	task2 := &model.Task{
		TaskID:        "vid-split-2",
		UserId:        302,
		Quota:         1000000,
		Status:        model.TaskStatusFailure,
		RefundPending: true,
		PrivateData: model.TaskPrivateData{
			BillingSource:   BillingSourceWallet,
			WalletHoldID:    holdID,
			ReferralQuota:   300000,
			ReferralDisplay: 600000,
		},
	}
	require.NoError(t, db.Create(task2).Error)

	ok2 := RefundTaskQuota(context.Background(), task2, "split video generation failed")
	require.True(t, ok2)

	var after2 model.User
	require.NoError(t, db.First(&after2, 302).Error)
	assert.Equal(t, 1700000, after2.Quota, "main quota column must receive ONLY the wallet portion (700000)")
	assert.Equal(t, 0, after2.UsedQuota, "used_quota must decrement ONLY by wallet portion (700000)")
	assert.Equal(t, int64(300000), after2.ReferralQuota, "referral_quota must receive ONLY the referral portion (300000)")
	assert.Equal(t, int64(600000), after2.ReferralDisplay, "referral_display must restore exact display portion (600000)")
	assert.Equal(t, int64(0), after2.ReferralUsedDisplay)
}
