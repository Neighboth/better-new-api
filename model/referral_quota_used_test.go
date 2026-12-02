package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestReserveReferralQuotaTracksUsedDisplayOnRealOnlyAndSmallSpends(t *testing.T) {
	origDB := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&User{}))
	DB = db
	defer func() { DB = origDB }()

	// Case 1: User has ReferralQuota > 0 but ReferralDisplay == 0 (legacy/admin grant)
	u1 := User{Id: 101, Username: "legacyref", AffCode: "LEG101", ReferralQuota: 100000, ReferralDisplay: 0, ReferralUsedDisplay: 0}
	require.NoError(t, db.Create(&u1).Error)

	taken, _, err := ReserveReferralQuota(101, 25000)
	require.NoError(t, err)
	assert.Equal(t, int64(25000), taken)

	var after1 User
	require.NoError(t, db.First(&after1, 101).Error)
	assert.Equal(t, int64(75000), after1.ReferralQuota)
	assert.Equal(t, int64(25000), after1.ReferralUsedDisplay, "used referral balance must not remain 0 when referral_display was 0")

	// Case 2: Small spend where display * take < real (previously truncated to 0)
	u2 := User{Id: 102, Username: "smallspend", AffCode: "SML102", ReferralQuota: 500000, ReferralDisplay: 50000, ReferralUsedDisplay: 0}
	require.NoError(t, db.Create(&u2).Error)

	taken2, _, err := ReserveReferralQuota(102, 5)
	require.NoError(t, err)
	assert.Equal(t, int64(5), taken2)

	var after2 User
	require.NoError(t, db.First(&after2, 102).Error)
	assert.Greater(t, after2.ReferralUsedDisplay, int64(0), "small referral spend must still increment referral_used_display")
}
