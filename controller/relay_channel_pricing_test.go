package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const channelPricingUsageResponse = `{"model":"provider-model","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"prompt_tokens_details":{"cached_tokens":20,"cached_creation_tokens":8}}}`

// The provider reports cache counts inside its total prompt count. At the
// configured rates the entire undiscounted request costs exactly 288 quota.
func paidChannelPricingRouter(t *testing.T, upstream http.HandlerFunc, before ...gin.HandlerFunc) *gin.Engine {
	t.Helper()
	middleware := append([]gin.HandlerFunc{func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPriority: []string{"wallet"}})
	}}, before...)
	router := modelWindowRouter(t, upstream, middleware...)
	require.NoError(t, model.DB.AutoMigrate(&model.Model{}, &model.UserBalancePackage{}, &model.Token{}, &model.UserSubscription{}))
	oldBatch, oldCount, oldUnit, oldRetries := common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit, common.RetryTimes
	common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit, common.RetryTimes = false, false, 1_000_000, 0
	billing := config.GlobalConfig.Get("billing_setting").(*billing_setting.BillingSetting)
	oldModes := billing_setting.GetBillingModeCopy()
	fallback := operation_setting.GetRelayFallbackSetting()
	oldFallback := *fallback
	*fallback = operation_setting.RelayFallbackSetting{}
	for _, ratio := range []struct {
		read  func() string
		write func(string) error
		value string
	}{
		{ratio_setting.ModelRatio2JSONString, ratio_setting.UpdateModelRatioByJSONString, `{"window-chat":2,"window-backup":2}`},
		{ratio_setting.CompletionRatio2JSONString, ratio_setting.UpdateCompletionRatioByJSONString, `{"window-chat":3,"window-backup":3}`},
		{ratio_setting.CacheRatio2JSONString, ratio_setting.UpdateCacheRatioByJSONString, `{"window-chat":0.1,"window-backup":0.1}`},
		{ratio_setting.CreateCacheRatio2JSONString, ratio_setting.UpdateCreateCacheRatioByJSONString, `{"window-chat":1.25,"window-backup":1.25}`},
	} {
		previous := ratio.read()
		t.Cleanup(func() { require.NoError(t, ratio.write(previous)) })
		require.NoError(t, ratio.write(ratio.value))
	}
	t.Cleanup(func() {
		common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit, common.RetryTimes = oldBatch, oldCount, oldUnit, oldRetries
		billing.BillingMode = oldModes
		*fallback = oldFallback
		model.SetPromptModelEntriesForTest(nil)
	})
	billing.BillingMode = map[string]string{}
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{}`))
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 954).Update("quota", 1_000_000).Error)
	require.NoError(t, model.DB.Create(&model.UserBalancePackage{UserId: 954, Type: 0, InitialAmount: 1_000_000, RemainingAmount: 1_000_000, ModelFilterMode: "whitelist", Models: "window-chat"}).Error)
	return router
}

func assertPaidChannelPricing(t *testing.T, router *gin.Engine, wantQuota int) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/pg/chat/completions", strings.NewReader(`{"model":"window-chat","messages":[{"role":"user","content":"hi"}]}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var user model.User
	require.NoError(t, model.DB.First(&user, 954).Error)
	assert.Equal(t, 1_000_000-wantQuota, user.Quota, "wallet must include the selected channel's multiplier exactly once for text and cache")
	var balance model.UserBalancePackage
	require.NoError(t, model.DB.Where("user_id = ?", 954).First(&balance).Error)
	assert.EqualValues(t, 1_000_000-wantQuota, balance.RemainingAmount, "balance-package ledger must agree with the wallet")
}

func TestRelayBootstrapChannelPricesCacheReadAndWrite(t *testing.T) {
	for _, test := range []struct {
		name, override string
		wantQuota      int
	}{
		{"discount", `{"window-chat":0.5}`, 144},
		{"markup", `{"window-chat":1.5}`, 432},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := paidChannelPricingRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, channelPricingUsageResponse)
			})
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("model_ratio_override", test.override).Error)
			assertPaidChannelPricing(t, router, test.wantQuota)
		})
	}
}

func TestRelayNeutralRetryDoesNotInheritPreviousChannelDiscount(t *testing.T) {
	var seen []string
	router := paidChannelPricingRouter(t, func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Authorization")
		seen = append(seen, key)
		w.Header().Set("Content-Type", "application/json")
		if key == "Bearer discounted" {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":{"message":"provider unavailable"}}`)
			return
		}
		_, _ = io.WriteString(w, channelPricingUsageResponse)
	}, func(c *gin.Context) { c.Set("prompt_model_routing", true) })
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"key": "discounted", "priority": 100, "model_ratio_override": `{"window-chat":0.5}`}).Error)
	var first model.Channel
	require.NoError(t, model.DB.First(&first, 954).Error)
	require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = ?", 954).Update("priority", 100).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 955, Name: "neutral", Key: "neutral", BaseURL: first.BaseURL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "window-chat", Group: "default"}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-chat", ChannelId: 955, Enabled: true}).Error)
	assertPaidChannelPricing(t, router, 288)
	assert.Equal(t, []string{"Bearer discounted", "Bearer neutral"}, seen)
}

func TestRelayPendingAttemptRefreshesChannelPrice(t *testing.T) {
	for _, combined := range []bool{false, true} {
		name := "multikey"
		if combined {
			name = "combined variant"
		}
		t.Run(name, func(t *testing.T) {
			calls := 0
			router := paidChannelPricingRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/json")
				if calls == 1 {
					assert.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("model_ratio_override", `{"window-chat":0.25}`).Error)
					w.WriteHeader(http.StatusBadGateway)
					_, _ = io.WriteString(w, `{"error":{"message":"try the next eligible attempt"}}`)
					return
				}
				_, _ = io.WriteString(w, channelPricingUsageResponse)
			})
			updates := map[string]any{"model_ratio_override": `{"window-chat":0.5}`}
			if combined {
				updates["setting"] = `{"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}}}`
			} else {
				updates["key"] = "first-key\nsecond-key"
				updates["channel_info"] = model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyMode: constant.MultiKeyModePolling}
			}
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(updates).Error)
			assertPaidChannelPricing(t, router, 72)
			assert.Equal(t, 2, calls)
		})
	}
}

func TestRelayPromptChannelDiscountUsesVisibleBillingModel(t *testing.T) {
	var served string
	router := paidChannelPricingRouter(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		served = body.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, channelPricingUsageResponse)
	})
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("model_ratio_override", `{"window-chat":0.5,"window-backup":0.25}`).Error)
	model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: "Administrator instruction"}})
	assertPaidChannelPricing(t, router, 144)
	assert.Equal(t, "window-backup", served)
}
