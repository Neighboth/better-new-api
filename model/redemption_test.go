package model

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSearchRedemptionsFiltersAndPaginates(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Redemption{}))
	require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&Redemption{}).Error)
	t.Cleanup(func() {
		require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&Redemption{}).Error)
	})

	now := common.GetTimestamp()
	redemptions := []Redemption{
		{Id: 1, Name: "alpha-active", Key: "00000000000000000000000000000001", Status: common.RedemptionCodeStatusEnabled, ExpiredTime: 0},
		{Id: 2, Name: "alpha-future", Key: "00000000000000000000000000000002", Status: common.RedemptionCodeStatusEnabled, ExpiredTime: now + 3600},
		{Id: 3, Name: "alpha-expired", Key: "00000000000000000000000000000003", Status: common.RedemptionCodeStatusEnabled, ExpiredTime: now - 10},
		{Id: 4, Name: "beta-disabled", Key: "00000000000000000000000000000004", Status: common.RedemptionCodeStatusDisabled, ExpiredTime: 0},
		{Id: 5, Name: "beta-used", Key: "00000000000000000000000000000005", Status: common.RedemptionCodeStatusUsed, ExpiredTime: 0},
	}
	require.NoError(t, DB.Create(&redemptions).Error)

	tests := []struct {
		name      string
		keyword   string
		status    string
		startIdx  int
		num       int
		wantTotal int64
		wantIds   []int
	}{
		{
			name:      "no filters returns all rows",
			num:       10,
			wantTotal: 5,
			wantIds:   []int{5, 4, 3, 2, 1},
		},
		{
			name:      "keyword filters by name prefix",
			keyword:   "alpha",
			num:       10,
			wantTotal: 3,
			wantIds:   []int{3, 2, 1},
		},
		{
			name:      "enabled status excludes expired rows",
			status:    "1",
			num:       10,
			wantTotal: 2,
			wantIds:   []int{2, 1},
		},
		{
			name:      "expired status returns enabled expired rows",
			status:    "expired",
			num:       10,
			wantTotal: 1,
			wantIds:   []int{3},
		},
		{
			name:      "disabled status",
			status:    "2",
			num:       10,
			wantTotal: 1,
			wantIds:   []int{4},
		},
		{
			name:      "used status",
			status:    "3",
			num:       10,
			wantTotal: 1,
			wantIds:   []int{5},
		},
		{
			name:      "pagination keeps unpaged total",
			startIdx:  1,
			num:       2,
			wantTotal: 5,
			wantIds:   []int{4, 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, total, err := SearchRedemptions(tt.keyword, tt.status, tt.startIdx, tt.num)
			require.NoError(t, err)
			assert.Equal(t, tt.wantTotal, total)
			gotIds := make([]int, 0, len(rows))
			for _, row := range rows {
				gotIds = append(gotIds, row.Id)
			}
			assert.Equal(t, tt.wantIds, gotIds)
		})
	}
}

func setupRedeemFixture(t *testing.T, quota int) (userId int, key string) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(&Redemption{}, &RedemptionUsage{}))
	require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&RedemptionUsage{}).Error)
	require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&Redemption{}).Error)
	t.Cleanup(func() {
		require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&Redemption{}).Error)
		DB.Exec("DELETE FROM users")
		DB.Exec("DELETE FROM logs")
	})

	user := &User{Username: "redeem-" + common.GetRandomString(12), AffCode: common.GetRandomString(12), Password: "password", Status: common.UserStatusEnabled, Quota: 0}
	require.NoError(t, DB.Create(user).Error)

	key = "10000000000000000000000000000001"
	redemption := &Redemption{
		Name:        "redeem-test",
		Key:         key,
		Status:      common.RedemptionCodeStatusEnabled,
		Quota:       quota,
		CreatedTime: common.GetTimestamp(),
	}
	require.NoError(t, DB.Create(redemption).Error)
	return user.Id, key
}

func TestRedeemCreditsQuotaExactlyOnce(t *testing.T) {
	userId, key := setupRedeemFixture(t, 500)

	quota, err := Redeem(key, userId)
	require.NoError(t, err)
	assert.Equal(t, 500, quota)

	var user User
	require.NoError(t, DB.First(&user, "id = ?", userId).Error)
	assert.Equal(t, 500, user.Quota)

	var redemption Redemption
	require.NoError(t, DB.First(&redemption, "name = ?", "redeem-test").Error)
	assert.Equal(t, common.RedemptionCodeStatusUsed, redemption.Status)
	assert.Equal(t, userId, redemption.UsedUserId)

	// Redeeming the same code again must fail and must not credit quota.
	_, err = Redeem(key, userId)
	require.Error(t, err)
	require.NoError(t, DB.First(&user, "id = ?", userId).Error)
	assert.Equal(t, 500, user.Quota)
}

// Exactly one of several concurrent redeems of the same code may win, and
// quota must be credited exactly once.
func TestRedeemConcurrentSingleSuccess(t *testing.T) {
	userId, key := setupRedeemFixture(t, 300)

	const goroutines = 5
	successes := make([]bool, goroutines)
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(idx int) {
			defer wg.Done()
			if _, err := Redeem(key, userId); err == nil {
				successes[idx] = true
			}
		}(i)
	}
	wg.Wait()

	successCount := 0
	for _, ok := range successes {
		if ok {
			successCount++
		}
	}
	assert.Equal(t, 1, successCount, "exactly one concurrent redeem should succeed")

	var user User
	require.NoError(t, DB.First(&user, "id = ?", userId).Error)
	assert.Equal(t, 300, user.Quota, "quota must be credited exactly once")
}

func TestUserBalancePackageAvailabilityKeepsRedemptionRestrictionsSeparate(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&UserBalancePackage{}))
	user := &User{Username: "package-test-" + common.GetUUID(), Password: "password", Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(user).Error)
	require.NoError(t, DB.Where("user_id = ?", user.Id).Delete(&UserBalancePackage{}).Error)
	t.Cleanup(func() {
		DB.Where("user_id = ?", user.Id).Delete(&UserBalancePackage{})
		DB.Delete(user)
	})

	packages := []UserBalancePackage{
		{UserId: user.Id, RedemptionId: 11, Type: 0, RemainingAmount: 200, ModelFilterMode: "whitelist", Models: "model-a"},
		{UserId: user.Id, RedemptionId: 12, Type: 0, RemainingAmount: 300, ModelFilterMode: "whitelist", Models: "model-b"},
	}
	require.NoError(t, DB.Create(&packages).Error)

	availableA, restricted, err := UserBalancePackageAvailable(user.Id, "model-a", 0, 1000)
	require.NoError(t, err)
	assert.True(t, restricted)
	assert.EqualValues(t, 700, availableA, "model A may use the unrestricted 500 and its own 200 package")
	availableOther, _, err := UserBalancePackageAvailable(user.Id, "model-other", 0, 1000)
	require.NoError(t, err)
	assert.EqualValues(t, 500, availableOther, "a model outside both code restrictions may only use unrestricted balance")

	deducted, err := DeductUserBalancePackage(user.Id, "model-a", 0, 250)
	require.NoError(t, err)
	assert.EqualValues(t, 200, deducted, "eligible package deductions may span buckets but never borrow from another code")
	availableA, _, err = UserBalancePackageAvailable(user.Id, "model-a", 0, 750)
	require.NoError(t, err)
	assert.EqualValues(t, 450, availableA, "model A's own bucket is exhausted after charging 200")
	availableB, _, err := UserBalancePackageAvailable(user.Id, "model-b", 0, 750)
	require.NoError(t, err)
	assert.EqualValues(t, 750, availableB, "model B retains its separate 300 package")
}

func TestRedeemFailedCreditLeavesCodeUsable(t *testing.T) {
	userID, key := setupRedeemFixture(t, 100)
	require.NoError(t, DB.AutoMigrate(&UserBalancePackage{}))
	// Even restricted package creation must roll back with the failed credit.
	require.NoError(t, DB.Model(&Redemption{}).Where("key = ?", key).Updates(map[string]interface{}{"model_filter_mode": "whitelist", "models": "model-a"}).Error)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", userID).Update("quota", common.MaxWalletQuota-50).Error)
	_, err := Redeem(key, userID)
	require.Error(t, err)
	var code Redemption
	require.NoError(t, DB.Where("key = ?", key).First(&code).Error)
	require.Equal(t, common.RedemptionCodeStatusEnabled, code.Status)
	require.Zero(t, code.UsedUserId)
	require.Zero(t, code.UsedCount)
	var uses int64
	require.NoError(t, DB.Model(&RedemptionUsage{}).Where("redemption_id = ?", code.Id).Count(&uses).Error)
	require.Zero(t, uses, "failed credit rolls back the lifetime claim too")
	var packages int64
	require.NoError(t, DB.Model(&UserBalancePackage{}).Where("redemption_id = ?", code.Id).Count(&packages).Error)
	require.Zero(t, packages)
	t.Cleanup(func() { DB.Where("redemption_id = ?", code.Id).Delete(&UserBalancePackage{}) })
	// A missing user must likewise not consume a valid code.
	_, err = Redeem(key, common.MaxQuota)
	require.Error(t, err)
	require.NoError(t, DB.Where("key = ?", key).First(&code).Error)
	require.Equal(t, common.RedemptionCodeStatusEnabled, code.Status)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", userID).Update("quota", common.MaxWalletQuota-100).Error)
	quota, err := Redeem(key, userID)
	require.NoError(t, err)
	require.Equal(t, 100, quota)
	require.Equal(t, common.MaxWalletQuota, getUserQuotaFromDB(t, userID))
}

func TestRedeemCreditsWalletBeyondLegacyInt32Ceiling(t *testing.T) {
	userID, key := setupRedeemFixture(t, 500)
	legacyBalance := common.MaxQuota + 1000
	require.NoError(t, DB.Model(&User{}).Where("id = ?", userID).Update("quota", legacyBalance).Error)
	t.Cleanup(func() {
		DB.Model(&User{}).Where("id = ?", userID).Update("quota", 0)
	})

	quota, err := Redeem(key, userID)
	require.NoError(t, err)
	assert.Equal(t, 500, quota)
	assert.Equal(t, legacyBalance+500, getUserQuotaFromDB(t, userID))
}

func TestUserBalancePackageStrictModelMatching(t *testing.T) {
	pkg := &UserBalancePackage{
		ModelFilterMode: "whitelist",
		Models:          "opus 5.5,gpt-4o",
	}
	assert.True(t, userBalancePackageAllowsModel(pkg, "opus 5.5"))
	assert.True(t, userBalancePackageAllowsModel(pkg, "gpt-4o"))
	// Strict matching: a near miss must never spend a restricted package.
	assert.False(t, userBalancePackageAllowsModel(pkg, "claude-opus-5.5"))
	assert.False(t, userBalancePackageAllowsModel(pkg, "opus-5-5"))
	assert.False(t, userBalancePackageAllowsModel(pkg, "claude-opus-5-5"))
	assert.False(t, userBalancePackageAllowsModel(pkg, "claude-opus-5.5", "claude-opus-5-5"))
	assert.False(t, userBalancePackageAllowsModel(pkg, "claude-sonnet-4-6"))
	assert.False(t, userBalancePackageAllowsModel(pkg, "gpt-3.5-turbo"))
}
