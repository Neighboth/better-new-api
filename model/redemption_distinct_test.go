package model

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRedemptionDistinctAccountsLimitAndLifetimeDuplicate(t *testing.T) {
	for _, limit := range []int{5, 0} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			firstID, key := setupRedeemFixture(t, 100)
			var code Redemption
			require.NoError(t, DB.Where("key = ?", key).First(&code).Error)
			// JSON also protects the API's explicit-zero versus omitted contract.
			require.NoError(t, common.Unmarshal([]byte(fmt.Sprintf(`{"max_uses":%d}`, limit)), &code))
			require.NoError(t, code.Update())
			_, err := Redeem(key, firstID)
			require.NoError(t, err)
			_, err = Redeem(key, firstID)
			require.ErrorIs(t, err, ErrRedeemAlreadyUsed, "one account can never use the same code twice")
			for i := 1; i < 6; i++ {
				user := User{Username: fmt.Sprintf("distinct-%d-%d", limit, i), AffCode: fmt.Sprintf("distinct-aff-%d-%d", limit, i), Status: common.UserStatusEnabled}
				require.NoError(t, DB.Create(&user).Error)
				_, err = Redeem(key, user.Id)
				if limit != 0 && i >= limit {
					require.ErrorIs(t, err, ErrRedeemLimitReached)
				} else {
					require.NoError(t, err, "a different account inside the configured limit must receive value")
				}
			}
			assert.Equal(t, 100, getUserQuotaFromDB(t, firstID))
		})
	}
}

func TestRedemptionDefaultLimitAndDeletedCode(t *testing.T) {
	userID, key := setupRedeemFixture(t, 100)
	var code Redemption
	require.NoError(t, DB.Where("key = ?", key).First(&code).Error)
	require.NotNil(t, code.MaxUses)
	assert.Equal(t, 1, *code.MaxUses)
	_, err := Redeem(key, userID)
	require.NoError(t, err)
	other := User{Username: "limit-other", AffCode: "limit-other-aff", Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&other).Error)
	_, err = Redeem(key, other.Id)
	require.ErrorIs(t, err, ErrRedeemLimitReached)
	zero := 0
	code.MaxUses = &zero
	require.NoError(t, code.Update())
	_, err = Redeem(key, userID)
	require.ErrorIs(t, err, ErrRedeemAlreadyUsed, "raising the limit must not restore a lifetime use")
	require.NoError(t, code.Delete())
	_, err = Redeem(key, other.Id)
	require.ErrorIs(t, err, ErrRedeemKeyInvalid)
	assert.Zero(t, getUserQuotaFromDB(t, other.Id))
	var uses int64
	require.NoError(t, DB.Model(&RedemptionUsage{}).Where("redemption_id = ?", code.Id).Count(&uses).Error)
	assert.EqualValues(t, 1, uses, "soft deletion keeps the permanent usage ledger")
}

func TestRedemptionLegacyMigrationPreservesKnownAndUnknownClaims(t *testing.T) {
	userID, key := setupRedeemFixture(t, 100)
	var known Redemption
	require.NoError(t, DB.Where("key = ?", key).First(&known).Error)
	require.NoError(t, DB.Model(&known).UpdateColumns(map[string]any{"status": common.RedemptionCodeStatusUsed, "used_user_id": userID, "redeemed_time": 50, "max_uses": nil}).Error)
	unknown := Redemption{Name: "legacy-unknown", Key: "legacy-unknown", Status: common.RedemptionCodeStatusUsed, Quota: 100}
	require.NoError(t, DB.Create(&unknown).Error)
	deleted := Redemption{Name: "legacy-deleted", Key: "legacy-deleted", Status: common.RedemptionCodeStatusDisabled, UsedUserId: userID, RedeemedTime: 40, Quota: 100}
	require.NoError(t, DB.Create(&deleted).Error)
	require.NoError(t, deleted.Delete())
	for range 2 {
		require.NoError(t, MigrateRedemptionUsages(DB))
	}
	require.NoError(t, DB.First(&known, known.Id).Error)
	require.NotNil(t, known.MaxUses, "legacy NULL limit becomes the safe single-account default")
	assert.Equal(t, 1, *known.MaxUses)
	assert.EqualValues(t, 1, known.UsedCount)
	var uses []RedemptionUsage
	require.NoError(t, DB.Order("redemption_id").Find(&uses).Error)
	require.Len(t, uses, 2, "migrations must be idempotent and include soft-deleted known claims")
	assert.Equal(t, userID, uses[0].UserID)
	assert.EqualValues(t, 50, uses[0].RedeemedAt)
	zero := 0
	known.MaxUses = &zero
	require.NoError(t, known.Update())
	_, err := Redeem(key, userID)
	require.ErrorIs(t, err, ErrRedeemAlreadyUsed)
	unknown.MaxUses = &zero
	require.NoError(t, unknown.Update())
	_, err = Redeem(unknown.Key, userID)
	require.ErrorIs(t, err, ErrRedeemLimitReached, "unknown historical redeemers must never gain an untracked second use")
}

func TestRedemptionStaleEditKeepsUsageAndExhaustedStatus(t *testing.T) {
	userID, key := setupRedeemFixture(t, 100)
	var stale Redemption
	require.NoError(t, DB.Where("key = ?", key).First(&stale).Error)
	_, err := Redeem(key, userID)
	require.NoError(t, err)
	stale.Name = "renamed-after-claim"
	require.NoError(t, stale.Update())
	assert.EqualValues(t, 1, stale.UsedCount)
	assert.Equal(t, userID, stale.UsedUserId)
	assert.Equal(t, common.RedemptionCodeStatusUsed, stale.Status)
	stale.Status = common.RedemptionCodeStatusEnabled
	require.NoError(t, stale.UpdateStatus())
	assert.Equal(t, common.RedemptionCodeStatusUsed, stale.Status, "status-only edit cannot reopen exhausted code")
}

// A real file and separate SQL connections exercise database claims rather than
// the test package's normal single-connection in-memory serialization.
func setupConcurrentRedemptionDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "claims.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(4)
	oldDB, oldLogDB := DB, LOG_DB
	DB, LOG_DB = db, db
	t.Cleanup(func() { DB, LOG_DB = oldDB, oldLogDB; assert.NoError(t, pool.Close()) })
	require.NoError(t, db.AutoMigrate(&User{}, &Log{}, &Redemption{}, &RedemptionUsage{}, &UserBalancePackage{}))
}

func TestRedemptionDatabaseRacesKeepOneClaim(t *testing.T) {
	for _, sameUser := range []bool{true, false} {
		t.Run(fmt.Sprintf("same-user-%t", sameUser), func(t *testing.T) {
			setupConcurrentRedemptionDB(t)
			firstID, key := setupRedeemFixture(t, 100)
			secondID := firstID
			if sameUser {
				require.NoError(t, DB.Model(&Redemption{}).Where("key = ?", key).Update("max_uses", 0).Error)
			} else {
				second := User{Username: "last-slot", AffCode: "last-slot-aff", Status: common.UserStatusEnabled}
				require.NoError(t, DB.Create(&second).Error)
				secondID = second.Id
			}
			start := make(chan struct{})
			errs := make([]error, 2)
			var wg sync.WaitGroup
			for i, id := range []int{firstID, secondID} {
				wg.Add(1)
				go func(i, id int) { defer wg.Done(); <-start; _, errs[i] = Redeem(key, id) }(i, id)
			}
			close(start)
			wg.Wait()
			successes := 0
			for _, err := range errs {
				if err == nil {
					successes++
				}
			}
			assert.Equal(t, 1, successes)
			var code Redemption
			require.NoError(t, DB.Where("key = ?", key).First(&code).Error)
			assert.EqualValues(t, 1, code.UsedCount)
			var uses int64
			require.NoError(t, DB.Model(&RedemptionUsage{}).Count(&uses).Error)
			assert.EqualValues(t, 1, uses)
			total := getUserQuotaFromDB(t, firstID)
			if !sameUser {
				total += getUserQuotaFromDB(t, secondID)
			}
			assert.Equal(t, 100, total)
		})
	}
}

func TestRedemptionDeleteRaceStopsSubsequentClaims(t *testing.T) {
	setupConcurrentRedemptionDB(t)
	userID, key := setupRedeemFixture(t, 100)
	var code Redemption
	require.NoError(t, DB.Where("key = ?", key).First(&code).Error)
	start := make(chan struct{})
	var claimErr, deleteErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); <-start; _, claimErr = Redeem(key, userID) }()
	go func() { defer wg.Done(); <-start; deleteErr = code.Delete() }()
	close(start)
	wg.Wait()
	require.NoError(t, deleteErr)
	wantCredit := 0
	if claimErr == nil {
		wantCredit = 100
	}
	assert.Equal(t, wantCredit, getUserQuotaFromDB(t, userID))
	_, err := Redeem(key, userID)
	require.ErrorIs(t, err, ErrRedeemKeyInvalid)
}
