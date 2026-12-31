package controller

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReferralSummaryUsesCurrentBoostAndHidesUnavailableNames(t *testing.T) {
	db := setupMailRecipientDB(t)
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", 1).Update("inviter_id", 6).Error)
	require.NoError(t, db.Model(&model.User{}).Where("id IN ?", []int{2, 3, 4, 5}).Update("inviter_id", 1).Error)
	settings := operation_setting.GetReferralSetting()
	payment := operation_setting.GetPaymentSetting()
	previous, previousPayment := *settings, *payment
	t.Cleanup(func() { *settings, *payment = previous, previousPayment })
	settings.InviterReal, settings.InviterDisplay = 100, 1000
	settings.InviteeReal, settings.InviteeDisplay = 50, 500
	payment.ComplianceConfirmed = true
	payment.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	for _, tc := range []struct {
		enabled, compliant bool
		inviter, invitee   int
	}{
		{true, true, 1000, 500}, {false, true, 100, 50}, {true, false, 0, 0},
	} {
		settings.Enabled, payment.ComplianceConfirmed = tc.enabled, tc.compliant
		c, response := newTestContext(http.MethodGet, "/api/user/self/referrals?user_id=6", "")
		c.Set("id", 1)
		GetReferralSummary(c)
		var result struct {
			Success bool
			Data    struct {
				InviterUsername *string  `json:"inviter_username"`
				InviterReward   int      `json:"inviter_reward"`
				InviteeReward   int      `json:"invitee_reward"`
				InviteesTotal   int      `json:"invitees_total"`
				InviteesPreview []string `json:"invitees_preview"`
			}
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
		require.True(t, result.Success, response.Body.String())
		require.NotNil(t, result.Data.InviterUsername)
		assert.Equal(t, "no-email", *result.Data.InviterUsername)
		assert.Equal(t, tc.inviter, result.Data.InviterReward)
		assert.Equal(t, tc.invitee, result.Data.InviteeReward)
		assert.Zero(t, result.Data.InviteesTotal)
		assert.Empty(t, result.Data.InviteesPreview)
	}
	require.NoError(t, db.Delete(&model.User{}, 6).Error)
	c, response := newTestContext(http.MethodGet, "/api/user/self/referrals", "")
	c.Set("id", 1)
	GetReferralSummary(c)
	assert.NotContains(t, response.Body.String(), "no-email")
}

func TestReferralInviteesAreOwnerScopedAndReallyPaginated(t *testing.T) {
	db := setupMailRecipientDB(t)
	for i := 0; i < 23; i++ {
		user := model.User{Username: fmt.Sprintf("invitee-%02d", i), AffCode: fmt.Sprintf("invitee-aff-%d", i), InviterId: 1, Status: common.UserStatusEnabled, Email: "private@example.test"}
		require.NoError(t, db.Create(&user).Error)
	}
	other := model.User{Username: "other-owner-child", AffCode: "other-owner-child", InviterId: 6, Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&other).Error)
	for _, tc := range []struct {
		page int
		want []string
	}{
		{1, []string{"invitee-00", "invitee-01"}}, {2, []string{"invitee-02", "invitee-03"}}, {13, []string{}},
	} {
		c, response := newTestContext(http.MethodGet, fmt.Sprintf("/api/user/self/referrals/invitees?p=%d&page_size=2&user_id=6", tc.page), "")
		c.Set("id", 1)
		GetReferralInvitees(c)
		var result struct {
			Success bool
			Data    struct {
				Items       []string
				Total, Page int
				PageSize    int `json:"page_size"`
			}
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
		require.True(t, result.Success, response.Body.String())
		assert.Equal(t, 23, result.Data.Total)
		assert.Equal(t, tc.page, result.Data.Page)
		assert.Equal(t, 2, result.Data.PageSize)
		assert.Equal(t, tc.want, result.Data.Items)
		assert.NotContains(t, response.Body.String(), "private@example.test")
		assert.NotContains(t, response.Body.String(), other.Username)
	}
	c, response := newTestContext(http.MethodGet, "/api/user/self/referrals", "")
	c.Set("id", 1)
	GetReferralSummary(c)
	var summary struct {
		Data struct {
			Total   int      `json:"invitees_total"`
			Preview []string `json:"invitees_preview"`
		}
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &summary))
	assert.Equal(t, 23, summary.Data.Total)
	assert.Len(t, summary.Data.Preview, 20, "summary must not load/return the entire referral list")
	for _, target := range []string{"?p=-1", "?page_size=-1", "?p=1x", "?p=9223372036854775807"} {
		c, response := newTestContext(http.MethodGet, "/api/user/self/referrals/invitees"+target, "")
		c.Set("id", 1)
		GetReferralInvitees(c)
		assert.Equal(t, http.StatusBadRequest, response.Code)
	}
	c, response = newTestContext(http.MethodGet, "/api/user/self/referrals/invitees?user_id=1", "")
	GetReferralInvitees(c)
	assert.Equal(t, http.StatusUnauthorized, response.Code)
}
