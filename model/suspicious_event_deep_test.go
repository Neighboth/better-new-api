package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupDeepRiskTestDB(t *testing.T) {
	t.Helper()
	prevDB := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&User{}, &UserIPActivity{}, &SuspiciousEvent{}, &UserWarning{}, &BannedIP{}))
	DB = db
	t.Cleanup(func() {
		DB = prevDB
		deepRiskMu.Lock()
		failedLoginByIP = map[string]*rollingEventWindow{}
		tokenSubnetsByID = map[int]map[string]int64{}
		userSubnetsByID = map[int]map[string]int64{}
		redeemFailuresByKey = map[string]*rollingEventWindow{}
		relayErrorsByUserKey = map[string]*rollingEventWindow{}
		deepRiskMu.Unlock()
	})
}

func TestDeepRiskSelfReferralWithoutDisposableEmailTrigger(t *testing.T) {
	setupDeepRiskTestDB(t)

	u1 := &User{Username: "alice", Email: "alice.smith@gmail.com", AffCode: "ALICE1", Status: 1}
	require.NoError(t, DB.Create(u1).Error)
	require.NoError(t, DB.Create(&UserIPActivity{
		UserId: u1.Id, Username: u1.Username, IP: "198.51.100.12", Action: "register", SeenCount: 1,
	}).Error)

	u2 := &User{Username: "alice_alt", Email: "alicesmith+promo@gmail.com", AffCode: "ALICE2", InviterId: u1.Id, Status: 1}
	require.NoError(t, DB.Create(u2).Error)

	ObserveRegistrationForDeepRisk(u2.Id, u2.Username, u2.Email, u1.Id, "198.51.100.55")

	var events []SuspiciousEvent
	require.NoError(t, DB.Where("user_id = ?", u2.Id).Find(&events).Error)
	types := map[string]bool{}
	for _, ev := range events {
		types[ev.EventType] = true
	}
	assert.False(t, types["disposable_email_farming"], "disposable email farming must not generate suspicious events")
	assert.True(t, types[SuspiciousEventReferralAbuse], "expected same-/24-subnet self-referral detection")
}

func TestDeepRiskCredentialStuffingTokenSharingAndRedemptionBruteForce(t *testing.T) {
	setupDeepRiskTestDB(t)

	// 1. Credential stuffing across 3 distinct usernames from one IP
	for _, name := range []string{"u1", "u2", "u3", "u4", "u5"} {
		ObserveFailedLoginForAbuse(name, "203.0.113.88")
	}

	// 2. API key shared across 4 distinct /24 subnets + user hopping across 5 subnets
	for _, ip := range []string{"192.0.2.1", "198.51.100.1", "203.0.113.1", "198.18.0.1", "198.19.0.1"} {
		ObserveAPIRequestForDeepRisk(42, "shared_bot", 77, ip)
	}

	// 3. Redemption code brute-force (5 failures)
	for i := 0; i < 5; i++ {
		ObserveRedemptionFailureForAbuse(42, "shared_bot", "203.0.113.88")
	}

	var events []SuspiciousEvent
	require.NoError(t, DB.Find(&events).Error)
	types := map[string]bool{}
	for _, ev := range events {
		types[ev.EventType] = true
	}
	assert.True(t, types[SuspiciousEventCredentialStuffing])
	assert.True(t, types[SuspiciousEventTokenIPSharing])
	assert.True(t, types[SuspiciousEventRapidIPHopping])
	assert.True(t, types[SuspiciousEventRedemptionAbuse])
}

func TestUserWarningAcknowledgementFlow(t *testing.T) {
	setupDeepRiskTestDB(t)

	u := &User{Username: "warned_user", Status: 1}
	require.NoError(t, DB.Create(u).Error)

	w1, total, err := CreateUserWarning(u.Id, 1, "root", "Inappropriate video generation")
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, int64(0), w1.AcknowledgedAt)

	pending, err := ListUnacknowledgedUserWarnings(u.Id)
	require.NoError(t, err)
	require.Len(t, pending, 1)

	acked, err := AcknowledgeUserWarning(u.Id, w1.Id)
	require.NoError(t, err)
	assert.Greater(t, acked.AcknowledgedAt, int64(0))

	pendingAfter, err := ListUnacknowledgedUserWarnings(u.Id)
	require.NoError(t, err)
	assert.Empty(t, pendingAfter)
}
