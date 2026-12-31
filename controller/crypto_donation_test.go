package controller

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestManualCryptoDonationUsesModelAndNetworkLimitsAndNeverCreditsWallet(t *testing.T) {
	db := setupVerifiedControllerDB(t)
	confirmPaymentComplianceForTest(t)
	methods := operation_setting.PayMethods
	options := common.OptionMap
	t.Cleanup(func() { operation_setting.PayMethods = methods; common.OptionMap = options })
	operation_setting.PayMethods = []map[string]string{{"type": "crypto", "min_topup": "7.00"}}
	common.OptionMap = map[string]string{"CryptoMinTopup": "6", "CryptoWallets": `[{"id":"a","network":"A","address":"fixture-a","min_deposit":8.2},{"id":"b","network":"B","address":"fixture-b"}]`}
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.CryptoDeposit{}))
	require.NoError(t, db.Create(&model.User{Id: 7, Username: "donor", Status: common.UserStatusEnabled, Quota: 100}).Error)
	require.NoError(t, db.Create(&model.Model{Id: 3, ModelName: "test-model", Status: 1}).Error)
	require.NoError(t, model.SaveModelDonation(3, true, []string{"crypto"}))
	requestID := uuid.NewString()
	submit := func(amount, network, wallet string, id int, purpose string) (bool, int) {
		body, err := common.Marshal(gin.H{"amount_usd": amount, "model_id": id, "network": network, "wallet_id": wallet, "purpose": purpose, "request_id": requestID})
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Set("id", 7)
		ctx.Request = httptest.NewRequest("POST", "/api/user/crypto/deposit", strings.NewReader(string(body)))
		CreateCryptoDeposit(ctx)
		var result struct {
			Success bool
			Data    struct{ ID int }
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &result))
		return result.Success, result.Data.ID
	}
	for _, tc := range []struct {
		amount, network, wallet string
		modelID                 int
		purpose                 string
	}{
		{"6.99", "B", "b", 3, "model_donation"}, {"8.19", "A", "a", 3, "model_donation"}, {"8.201", "A", "a", 3, "model_donation"},
		{"8.20", "B", "a", 3, "model_donation"}, {"8.20", "A", "a", 4, "model_donation"}, {"8.20", "A", "a", 3, "other"},
	} {
		ok, _ := submit(tc.amount, tc.network, tc.wallet, tc.modelID, tc.purpose)
		assert.False(t, ok, "%v", tc)
	}
	ok, id := submit("8.20", "A", "a", 3, "model_donation")
	require.True(t, ok)
	require.Positive(t, id)
	ok, replayed := submit("8.20", "A", "a", 3, "model_donation")
	require.True(t, ok)
	assert.Equal(t, id, replayed)
	ok, _ = submit("9.00", "A", "a", 3, "model_donation")
	assert.False(t, ok)
	var deposits []model.CryptoDeposit
	require.NoError(t, db.Find(&deposits).Error)
	require.Len(t, deposits, 1)
	assert.Equal(t, model.PaymentPurposeDonation, deposits[0].Purpose)
	assert.Zero(t, deposits[0].Quota)
	assert.Equal(t, "8.20", deposits[0].AmountUSD)
	for _, tc := range []struct {
		query string
		total int
	}{{"", 0}, {"?purpose=model_donation", 1}} {
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Set("id", 7)
		ctx.Request = httptest.NewRequest("GET", "/api/user/crypto/deposits"+tc.query, nil)
		GetUserCryptoDeposits(ctx)
		var result struct {
			Success bool
			Data    struct {
				Total int
				Items []model.CryptoDeposit
			}
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &result))
		require.True(t, result.Success)
		assert.Equal(t, tc.total, result.Data.Total)
		assert.Len(t, result.Data.Items, tc.total)
	}
}
