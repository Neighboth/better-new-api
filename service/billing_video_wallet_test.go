package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVideoPerRequestBillingUsesWalletWhenTokenAndRequestPoolsAreEmpty covers
// the per-request video scenario with empty account pools. The API key's
// independent spending limit must still apply when the wallet pays.
func TestVideoPerRequestBillingUsesWalletWhenTokenAndRequestPoolsAreEmpty(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.UserBalancePackage{}, &model.Token{}, &model.UserSubscription{}))
	old := common.BatchUpdateEnabled
	common.BatchUpdateEnabled = false
	t.Cleanup(func() { common.BatchUpdateEnabled = old })

	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name     string
		keyQuota int
		allowed  bool
	}{
		{name: "funded key and wallet", keyQuota: 1_000_000, allowed: true},
		{name: "exhausted key", keyQuota: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := model.User{Username: "video-wallet-" + tc.name, AffCode: "video-wallet-" + tc.name, Status: common.UserStatusEnabled, Quota: 1_000_000}
			require.NoError(t, model.DB.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "video-wallet-" + tc.name, Status: common.TokenStatusEnabled, RemainQuota: tc.keyQuota}
			require.NoError(t, model.DB.Create(&token).Error)
			t.Cleanup(func() {
				require.NoError(t, model.DB.Unscoped().Delete(&token).Error)
				require.NoError(t, model.DB.Unscoped().Delete(&user).Error)
			})
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/videos", nil)
			info := &relaycommon.RelayInfo{
				UserId: user.Id, OriginModelName: "veo-3", TokenGroup: "default",
				TokenId: token.Id, TokenKey: token.Key, ForcePreConsume: true,
				UserSetting: dto.UserSetting{BillingPriority: []string{
					BillingSourceRequests, BillingSourceSubscription, BillingSourceTokens, BillingSourceWallet,
				}},
			}
			session, apiErr := NewBillingSession(c, info, 500_000)
			charge := 0
			if tc.allowed {
				require.Nil(t, apiErr, "empty account token/request pools must not block the funded wallet")
				require.NotNil(t, session)
				assert.Equal(t, BillingSourceWallet, session.funding.Source())
				require.NoError(t, session.Reserve(600_000))
				require.NoError(t, session.Settle(550_000))
				charge = 550_000
			} else {
				require.NotNil(t, apiErr, "wallet funding must not bypass an API key spending limit")
				assert.Nil(t, session)
			}
			require.NoError(t, model.DB.First(&user, user.Id).Error)
			assert.Equal(t, 1_000_000-charge, user.Quota)
			assert.Zero(t, user.TokensBalance)
			assert.Zero(t, user.RequestsBalance)
			require.NoError(t, model.DB.First(&token, token.Id).Error)
			assert.Equal(t, tc.keyQuota-charge, token.RemainQuota)
			assert.Equal(t, charge, token.UsedQuota)
		})
	}
}
