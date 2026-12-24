package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createBillingPoolTestUser(t *testing.T, username string, quota int, requests int, tokens int64) *model.User {
	t.Helper()
	require.NotNil(t, model.DB)
	require.NoError(t, model.DB.AutoMigrate(&model.UserBalancePackage{}, &model.Token{}))
	user := &model.User{
		Username: username, Password: "x", DisplayName: username,
		AffCode: "aff-" + username,
		Status:  1, Quota: quota, RequestsBalance: requests, TokensBalance: tokens, Group: "default",
	}
	require.NoError(t, model.DB.Create(user).Error)
	t.Cleanup(func() {
		model.DB.Unscoped().Where("id = ?", user.Id).Delete(&model.User{})
		model.DB.Where("user_id = ?", user.Id).Delete(&model.UserBalancePackage{})
	})
	return user
}

func newBillingPoolTestRelay(userID int, priority []string) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		UserId: userID, OriginModelName: "per-request-model", TokenGroup: "default",
		IsPlayground: true,
		UserSetting:  dto.UserSetting{BillingPriority: priority},
	}
}

func TestBillingPrioritizedRequestsPoolStillFallsBackToFundedWallet(t *testing.T) {
	user := createBillingPoolTestUser(t, "wallet-per-request", 5_000_000_000, 0, 0)
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)

	session, apiErr := NewBillingSession(c, newBillingPoolTestRelay(user.Id, []string{BillingSourceRequests}), 500_000)
	require.Nil(t, apiErr)
	require.NotNil(t, session)
	assert.Equal(t, BillingSourceWallet, session.funding.Source())
	require.NoError(t, session.Settle(500_000))

	var updated model.User
	require.NoError(t, model.DB.First(&updated, user.Id).Error)
	assert.Equal(t, 4_999_500_000, updated.Quota)
}

func TestBillingPoolCascadeUsesFundedTokenBalanceWhenRequestPoolIsEmpty(t *testing.T) {
	user := createBillingPoolTestUser(t, "tokens-per-request", 0, 0, 1_000_000)
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)

	session, apiErr := NewBillingSession(c, newBillingPoolTestRelay(user.Id, []string{BillingSourceRequests}), 500_000)
	require.Nil(t, apiErr)
	require.NotNil(t, session)
	assert.Equal(t, BillingSourceTokens, session.funding.Source())
	require.NoError(t, session.Settle(500_000))

	var updated model.User
	require.NoError(t, model.DB.First(&updated, user.Id).Error)
	assert.Equal(t, int64(500_000), updated.TokensBalance)
}
