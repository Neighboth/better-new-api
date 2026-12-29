package controller

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeepgramPaidAudioRelayAndFailureRefund(t *testing.T) {
	for _, tc := range []struct {
		name, mode, path, upstreamModel, responseType, response string
		status, wantStatus, wantQuota                           int
		fallback                                                bool
	}{
		{"speech characters", "characters", "speech", "aura-2-thalia-en", "audio/pcm", strings.Repeat("\x00", 48000), 200, 200, 12, false},
		{"speech duration", "duration_second", "speech", "aura-2-thalia-en", "audio/pcm", strings.Repeat("\x00", 48000), 200, 200, 60000, false},
		{"transcription duration", "duration_second", "transcriptions", "nova-3", "application/json", `{"metadata":{"duration":3.2},"results":{"channels":[{"alternatives":[{"transcript":"Hello"}]}]}}`, 200, 200, 64000, false},
		// .02 * 1,000,000 * (3601/3600) = 20005.555..., rounded at settlement.
		{"transcription longer than one hour", "duration_hour", "transcriptions", "nova-3", "application/json", `{"metadata":{"duration":3601},"results":{"channels":[{"alternatives":[{"transcript":"Hello"}]}]}}`, 200, 200, 20006, false},
		{"malformed speech refunded", "characters", "speech", "aura-2-thalia-en", "application/json", `{"error":"not audio"}`, 200, 502, 0, false},
		{"malformed transcription refunded", "duration_second", "transcriptions", "nova-3", "application/json", `{"results":{"channels":[{}]}}`, 200, 502, 0, false},
		{"provider error refunded", "characters", "speech", "aura-2-thalia-en", "application/json", `{"err_code":"INVALID_AUTH","err_msg":"Invalid credentials"}`, 401, 401, 0, false},
		{"malformed speech tries next channel", "characters", "speech", "aura-2-thalia-en", "application/json", `{"error":"not audio"}`, 200, 200, 12, true},
		{"malformed transcription tries next channel", "duration_second", "transcriptions", "nova-3", "application/json", `{"results":{"channels":[{}]}}`, 200, 200, 64000, true},
		{"429 tries next channel without cooldown", "characters", "speech", "aura-2-thalia-en", "application/json", `{"err_code":"TOO_MANY_REQUESTS","err_msg":"Busy"}`, 429, 200, 12, true},
		{"402 tries next channel", "characters", "speech", "aura-2-thalia-en", "application/json", `{"err_code":"INSUFFICIENT_CREDITS","err_msg":"Insufficient credits"}`, 402, 200, 12, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts []string
			wantResponse := tc.response
			if tc.fallback {
				wantResponse = strings.Repeat("\x00", 48000)
			}
			router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
				attempts = append(attempts, r.Header.Get("Authorization"))
				assert.Equal(t, tc.upstreamModel, r.URL.Query().Get("model"))
				if tc.path == "speech" {
					assert.Equal(t, "/v1/speak", r.URL.Path)
					assert.Equal(t, "8000", r.URL.Query().Get("sample_rate"))
					var body map[string]string
					assert.NoError(t, common.DecodeJson(r.Body, &body))
					assert.Equal(t, map[string]string{"text": "Hello界"}, body)
				} else {
					assert.Equal(t, "/v1/listen", r.URL.Path)
					body, err := io.ReadAll(r.Body)
					assert.NoError(t, err)
					assert.Equal(t, "audio-fixture", string(body))
					assert.Equal(t, "false", r.URL.Query().Get("punctuate"))
				}
				if r.Header.Get("Authorization") == "Token backup" {
					if tc.path == "speech" {
						w.Header().Set("Content-Type", "audio/pcm")
						_, _ = io.WriteString(w, wantResponse)
					} else {
						w.Header().Set("Content-Type", "application/json")
						_, _ = io.WriteString(w, `{"metadata":{"duration":3.2},"results":{"channels":[{"alternatives":[{"transcript":"Hello"}]}]}}`)
					}
					return
				}
				w.Header().Set("Content-Type", tc.responseType)
				w.Header().Set("Retry-After", "600")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.response)
			}, func(c *gin.Context) {
				common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPriority: []string{"wallet"}})
				common.SetContextKey(c, constant.ContextKeyTokenId, 954)
				common.SetContextKey(c, constant.ContextKeyTokenKey, "deepgram-fixture-key")
			})
			require.NoError(t, model.DB.AutoMigrate(&model.UserBalancePackage{}, &model.Token{}, &model.UserSubscription{}))
			oldBatch, oldCount, oldUnit, oldRetry := common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit, common.RetryTimes
			common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit, common.RetryTimes = false, false, 1_000_000, 0
			billing := config.GlobalConfig.Get("billing_setting").(*billing_setting.BillingSetting)
			oldModes := billing_setting.GetBillingModeCopy()
			t.Cleanup(func() {
				common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit, common.RetryTimes = oldBatch, oldCount, oldUnit, oldRetry
				billing.BillingMode = oldModes
			})
			billing.BillingMode = map[string]string{"window-chat": tc.mode}
			price := `{"window-chat":0.02}`
			if tc.mode == "characters" {
				price = `{"window-chat":2}`
			}
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(price))
			require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 954).Update("quota", 1_000_000).Error)
			pkg := &model.UserBalancePackage{UserId: 954, Type: 0, InitialAmount: 1_000_000, RemainingAmount: 1_000_000, ModelFilterMode: "whitelist", Models: "window-chat"}
			require.NoError(t, model.DB.Create(pkg).Error)
			token := &model.Token{Id: 954, UserId: 954, Key: "deepgram-fixture-key", Status: common.TokenStatusEnabled, RemainQuota: 1_000_000}
			require.NoError(t, model.DB.Create(token).Error)
			mapping := `{"window-chat":"` + tc.upstreamModel + `"}`
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"type": constant.ChannelTypeDeepGram, "model_mapping": mapping}).Error)
			if tc.fallback {
				var primary model.Channel
				require.NoError(t, model.DB.First(&primary, 954).Error)
				require.NoError(t, model.DB.Model(&primary).Update("priority", 100).Error)
				require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = ?", 954).Update("priority", 100).Error)
				backup := &model.Channel{Type: constant.ChannelTypeDeepGram, Name: "backup", Key: "backup", BaseURL: primary.BaseURL, ModelMapping: &mapping, Models: "window-chat", Group: "default", Status: common.ChannelStatusEnabled, AutoBan: common.GetPointer(0)}
				require.NoError(t, model.DB.Create(backup).Error)
				require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-chat", ChannelId: backup.Id, Enabled: true}).Error)
			}
			router.POST("/v1/audio/"+tc.path, middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAIAudio) })
			var req *http.Request
			if tc.path == "speech" {
				req = httptest.NewRequest(http.MethodPost, "/v1/audio/speech?sample_rate=8000", strings.NewReader(`{"model":"window-chat","input":"Hello界","response_format":"pcm"}`))
				req.Header.Set("Content-Type", "application/json")
			} else {
				var body bytes.Buffer
				form := multipart.NewWriter(&body)
				file, err := form.CreateFormFile("file", "fixture.wav")
				require.NoError(t, err)
				_, err = io.WriteString(file, "audio-fixture")
				require.NoError(t, err)
				require.NoError(t, form.WriteField("model", "window-chat"))
				require.NoError(t, form.WriteField("punctuate", "false"))
				require.NoError(t, form.Close())
				req = httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", &body)
				req.Header.Set("Content-Type", form.FormDataContentType())
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			require.Equal(t, tc.wantStatus, response.Code, response.Body.String())
			wantAttempts := []string{"Token fixture"}
			if tc.fallback {
				wantAttempts = append(wantAttempts, "Token backup")
			}
			assert.Equal(t, wantAttempts, attempts)
			var user model.User
			require.NoError(t, model.DB.First(&user, 954).Error)
			assert.Equal(t, 1_000_000-tc.wantQuota, user.Quota)
			require.NoError(t, model.DB.First(pkg, pkg.Id).Error)
			assert.EqualValues(t, 1_000_000-tc.wantQuota, pkg.RemainingAmount)
			require.NoError(t, model.DB.First(token, token.Id).Error)
			assert.Equal(t, 1_000_000-tc.wantQuota, token.RemainQuota)
			if tc.wantStatus != http.StatusOK {
				assert.NotContains(t, response.Body.String(), tc.response, "upstream bytes must not be committed before validation")
			} else if tc.path == "speech" {
				assert.Equal(t, wantResponse, response.Body.String())
			} else {
				assert.JSONEq(t, `{"text":"Hello"}`, response.Body.String())
			}
		})
	}
}
