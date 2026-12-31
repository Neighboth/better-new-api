package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const taskPricingInitialQuota = 2_000_000_000

func paidTaskPricingRouter(t *testing.T, upstream http.HandlerFunc) *gin.Engine {
	t.Helper()
	router := paidChannelPricingRouter(t, upstream, func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyTokenId, 954)
		common.SetContextKey(c, constant.ContextKeyTokenKey, "task-pricing-fixture")
	})
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}))
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 954).Update("quota", taskPricingInitialQuota).Error)
	require.NoError(t, model.DB.Model(&model.UserBalancePackage{}).Where("user_id = ?", 954).Updates(map[string]any{
		"initial_amount": taskPricingInitialQuota, "remaining_amount": taskPricingInitialQuota,
	}).Error)
	require.NoError(t, model.DB.Create(&model.Token{Id: 954, UserId: 954, Key: "task-pricing-fixture", Status: common.TokenStatusEnabled, RemainQuota: taskPricingInitialQuota}).Error)
	oldPatches := constant.TaskPricePatches
	constant.TaskPricePatches = nil
	t.Cleanup(func() { constant.TaskPricePatches = oldPatches })
	router.POST("/v1/videos", middleware.Distribute(), RelayTask)
	router.POST("/v1/videos/:video_id/remix", middleware.Distribute(), RelayTask)
	return router
}

func postTaskPricing(router *gin.Engine, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestRelayTaskSelectedChannelPricing(t *testing.T) {
	for _, test := range []struct {
		name, prices, override, seconds string
		patched, remix                  bool
		want                            int
	}{
		{name: "discount", prices: `{"window-chat":0.00002}`, override: `{"window-chat":0.5}`, seconds: "4", want: 40},
		{name: "markup", prices: `{"window-chat":0.00002}`, override: `{"window-chat":1.5}`, seconds: "4", want: 120},
		{name: "fractional base", prices: `{"window-chat":0.00000175}`, override: `{"window-chat":1}`, seconds: "4", want: 7},
		{name: "discount before range check", prices: `{"window-chat":3000}`, override: `{"window-chat":0.5}`, seconds: "1", want: 1_500_000_000},
		{name: "patched per call", prices: `{"window-chat":0.00002}`, override: `{"window-chat":0.5}`, seconds: "12", patched: true, want: 10},
		{name: "remix inherits duration and size only", prices: `{"window-chat":0.00002}`, override: `{"window-chat":0.5}`, remix: true, want: 120},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			router := paidTaskPricingRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				calls++
				var user model.User
				assert.NoError(t, model.DB.First(&user, 954).Error)
				assert.Equal(t, taskPricingInitialQuota-test.want, user.Quota, "full task price must be funded before provider submission")
				var token model.Token
				assert.NoError(t, model.DB.First(&token, 954).Error)
				assert.Equal(t, taskPricingInitialQuota-test.want, token.RemainQuota, "API-key reservation must match wallet reservation")
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"upstream-priced-task","status":"queued"}`)
			})
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(test.prices))
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("model_ratio_override", test.override).Error)
			if test.patched {
				constant.TaskPricePatches = []string{"window-chat"}
			}
			path := "/v1/videos"
			body := `{"model":"window-chat","prompt":"fixture","seconds":"` + test.seconds + `"}`
			if test.remix {
				require.NoError(t, model.DB.Create(&model.Task{
					TaskID: "origin-priced-task", UserId: 954, ChannelId: 954,
					Properties:  model.Properties{OriginModelName: "window-chat"},
					PrivateData: model.TaskPrivateData{BillingContext: &model.TaskBillingContext{OtherRatios: map[string]float64{"seconds": 8, "size": 1.5, "channel_discount": 0.1}}},
				}).Error)
				path, body = "/v1/videos/origin-priced-task/remix", `{"prompt":"remix fixture"}`
			}
			response := postTaskPricing(router, path, body)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Equal(t, 1, calls)
			var task model.Task
			require.NoError(t, model.DB.Where("task_id = ?", response.Header().Get("X-New-Api-Task-Id")).First(&task).Error)
			assert.Equal(t, test.want, task.Quota)
			require.NotNil(t, task.PrivateData.BillingContext)
			ratios := task.PrivateData.BillingContext.OtherRatios
			encodedRatios, err := common.Marshal(ratios)
			require.NoError(t, err)
			assert.JSONEq(t, string(encodedRatios), response.Header().Get("X-New-Api-Other-Ratios"))
			var overrides map[string]float64
			require.NoError(t, common.UnmarshalJsonStr(test.override, &overrides))
			assert.Equal(t, overrides["window-chat"], ratios["channel_discount"], "selected channel, not origin-task channel pricing, must be persisted")
			var user model.User
			require.NoError(t, model.DB.First(&user, 954).Error)
			assert.Equal(t, taskPricingInitialQuota-test.want, user.Quota)
			var balance model.UserBalancePackage
			require.NoError(t, model.DB.Where("user_id = ?", 954).First(&balance).Error)
			assert.EqualValues(t, taskPricingInitialQuota-test.want, balance.RemainingAmount)
		})
	}
}

func TestRelayTaskRepricesReservationBeforeRetry(t *testing.T) {
	for _, tokenQuota := range []int{1_000_000, 65} {
		name := "funded"
		if tokenQuota == 65 {
			name = "insufficient API-key quota"
		}
		t.Run(name, func(t *testing.T) {
			calls := 0
			router := paidTaskPricingRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/json")
				if calls == 1 {
					assert.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("model_ratio_override", `{"window-chat":1.5}`).Error)
					w.WriteHeader(http.StatusBadGateway)
					_, _ = io.WriteString(w, `{"error":{"message":"try another key"}}`)
					return
				}
				var user model.User
				assert.NoError(t, model.DB.First(&user, 954).Error)
				assert.Equal(t, taskPricingInitialQuota-120, user.Quota, "retry must reserve its higher price before dispatch")
				var token model.Token
				assert.NoError(t, model.DB.First(&token, 954).Error)
				assert.Equal(t, tokenQuota-120, token.RemainQuota)
				_, _ = io.WriteString(w, `{"id":"retry-priced-task","status":"queued"}`)
			})
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"window-chat":0.00002}`))
			require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", 954).Update("remain_quota", tokenQuota).Error)
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{
				"key": "first-key\nsecond-key", "model_ratio_override": `{"window-chat":0.5}`,
				"channel_info": model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyMode: constant.MultiKeyModePolling},
			}).Error)
			response := postTaskPricing(router, "/v1/videos", `{"model":"window-chat","prompt":"fixture","seconds":"4"}`)
			var user model.User
			require.NoError(t, model.DB.First(&user, 954).Error)
			var token model.Token
			require.NoError(t, model.DB.First(&token, 954).Error)
			if tokenQuota == 65 {
				assert.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
				assert.Equal(t, 1, calls, "underfunded retry must never reach the provider")
				assert.Equal(t, taskPricingInitialQuota, user.Quota, "failed retry must refund initial and rolled-back extra funding")
				assert.Equal(t, tokenQuota, token.RemainQuota)
				return
			}
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Equal(t, 2, calls)
			assert.Equal(t, taskPricingInitialQuota-120, user.Quota)
			assert.Equal(t, tokenQuota-120, token.RemainQuota)
		})
	}
}
