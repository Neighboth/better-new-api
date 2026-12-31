package controller

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedemptionAPIAccountLimitDefaultsExplicitZeroAndValidation(t *testing.T) {
	require.NoError(t, i18n.Init())
	db := setupMailRecipientDB(t)
	previousRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = previousRedis })
	require.NoError(t, db.AutoMigrate(&model.Redemption{}, &model.RedemptionUsage{}, &model.Log{}))
	settings := operation_setting.GetPaymentSetting()
	previous := *settings
	settings.ComplianceConfirmed = true
	settings.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() { *settings = previous })
	for _, tc := range []struct {
		name, field string
		want        int
		valid       bool
	}{
		{"default", "", 1, true},
		{"five", `,"max_uses":5`, 5, true},
		{"unlimited", `,"max_uses":0`, 0, true},
		{"negative", `,"max_uses":-1`, 0, false},
		{"overflow", `,"max_uses":2147483648`, 0, false},
		{"fraction", `,"max_uses":1.5`, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"name":%q,"quota":100,"count":1%s}`, tc.name, tc.field)
			c, response := newTestContext(http.MethodPost, "/api/redemption", body)
			c.Set("id", 1)
			AddRedemption(c)
			var result struct {
				Success bool
				Code    string
				Data    []string
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
			assert.Equal(t, tc.valid, result.Success, response.Body.String())
			if !tc.valid {
				if tc.name != "fraction" {
					assert.Equal(t, "REDEMPTION_INVALID_LIMIT", result.Code)
				}
				var count int64
				require.NoError(t, db.Model(&model.Redemption{}).Where("name = ?", tc.name).Count(&count).Error)
				assert.Zero(t, count)
				return
			}
			require.Len(t, result.Data, 1)
			var code model.Redemption
			require.NoError(t, db.Where("key = ?", result.Data[0]).First(&code).Error)
			require.NotNil(t, code.MaxUses)
			assert.Equal(t, tc.want, *code.MaxUses)
			c, response = newTestContext(http.MethodPut, "/api/redemption", fmt.Sprintf(`{"id":%d,"name":%q,"quota":100,"max_uses":0,"used_count":100,"used_user_id":999}`, code.Id, tc.name))
			c.Set("id", 1)
			UpdateRedemption(c)
			var updated struct{ Success bool }
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &updated))
			require.True(t, updated.Success, response.Body.String())
			require.NoError(t, db.First(&code, code.Id).Error)
			assert.Zero(t, *code.MaxUses)
			assert.Zero(t, code.UsedCount, "client cannot forge claim metadata")
			assert.Zero(t, code.UsedUserId)
			for _, invalid := range []string{"-1", "2147483648", "1.5"} {
				c, response = newTestContext(http.MethodPut, "/api/redemption", fmt.Sprintf(`{"id":%d,"name":"must-not-save","quota":999,"max_uses":%s}`, code.Id, invalid))
				UpdateRedemption(c)
				var rejected struct {
					Success bool
					Code    string
				}
				require.NoError(t, common.Unmarshal(response.Body.Bytes(), &rejected))
				assert.False(t, rejected.Success)
				if invalid != "1.5" {
					assert.Equal(t, "REDEMPTION_INVALID_LIMIT", rejected.Code)
				}
				require.NoError(t, db.First(&code, code.Id).Error)
				assert.Equal(t, tc.name, code.Name)
				assert.Equal(t, 100, code.Quota)
				assert.Zero(t, *code.MaxUses)
			}
		})
	}
}

func TestRedemptionLimitAndDuplicateErrorsHaveDistinctTranslatableCodes(t *testing.T) {
	for _, tc := range []struct {
		err           error
		code, message string
	}{
		{model.ErrRedeemLimitReached, "REDEEM_LIMIT_REACHED", "Redemption code usage limit reached"},
		{model.ErrRedeemAlreadyUsed, "REDEEM_ALREADY_USED", "You have already used this redemption code"},
		{model.ErrRedeemKeyInvalid, "REDEEM_FAILED", ""},
		{model.ErrRedeemKeyExpired, "REDEEM_FAILED", ""},
	} {
		code, message := redeemErrorCode(tc.err)
		assert.Equal(t, tc.code, code)
		if tc.message != "" {
			assert.Equal(t, tc.message, message)
		}
	}
}
