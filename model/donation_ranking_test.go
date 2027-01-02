package model

import (
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestDonationRankingSumsSettledProductionMoneyAndGroupsGuests(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&User{}))
	require.NoError(t, db.Create(&User{Id: 7, Username: "donor", DisplayName: "Visible donor"}).Error)
	for _, row := range []struct {
		user                         int
		amount, purpose, environment string
	}{{7, "10.10", PaymentPurposeDonation, "production"}, {7, "0.20", PaymentPurposeDonation, "production"}, {0, "5.00", PaymentPurposeDonation, "production"}, {0, "6.00", PaymentPurposeDonation, "production"}, {7, "100.00", PaymentPurposeDonation, "sandbox"}, {7, "500.00", PaymentPurposeWallet, "production"}, {7, "0", PaymentPurposeDonation, "production"}} {
		require.NoError(t, db.Create(&PaymentOrder{ID: uuid.NewString(), CreatorKey: uuid.NewString(), UserID: row.user, Purpose: row.purpose, Environment: row.environment, AccountedUSD: row.amount, UpdatedAt: 100}).Error)
	}
	result, err := GetDonationRanking(0, 0, 20)
	require.NoError(t, err)
	require.Len(t, result, 2)
	assert.Equal(t, 0, result[0].UserID)
	assert.Equal(t, "11.00", result[0].AmountUSD)
	assert.Equal(t, "10.30", result[1].AmountUSD)
	assert.Equal(t, "Visible donor", result[1].Name)
}
