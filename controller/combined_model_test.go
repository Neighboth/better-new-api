package controller

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCombinedModelImageAndRerankPassthroughUsesSelectedVariant(t *testing.T) {
	for _, tc := range []struct{ name, path, body, response string }{
		{"image", "/v1/images/generations", `{"model":"window-chat","prompt":"fixture","n":1,"provider_extension":{"explicit":false}}`, `{"created":1,"data":[{"b64_json":"AA=="}]}`},
		{"rerank", "/v1/rerank", `{"model":"window-chat","query":"fixture","documents":["document"],"provider_extension":{"explicit":false}}`, `{"id":"rank","results":[{"index":0,"relevance_score":1}],"usage":{"total_tokens":2}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen []string
			r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
				var body map[string]any
				assert.NoError(t, common.DecodeJson(req.Body, &body))
				name, _ := body["model"].(string)
				seen = append(seen, name)
				assert.Equal(t, map[string]any{"explicit": false}, body["provider_extension"])
				w.Header().Set("Content-Type", "application/json")
				if name != "stable-upstream" {
					w.WriteHeader(402)
					_, _ = io.WriteString(w, `{"error":{"message":"unavailable"}}`)
					return
				}
				_, _ = io.WriteString(w, tc.response)
			})
			format := types.RelayFormat(types.RelayFormatOpenAIImage)
			if tc.name == "rerank" {
				format = types.RelayFormatRerank
			}
			r.POST(tc.path, middleware.Distribute(), func(c *gin.Context) { Relay(c, format) })
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{
				"setting":       `{"pass_through_body_enabled":true,"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}}}`,
				"model_mapping": `{"stable":"stable-upstream"}`,
			}).Error)
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, 200, w.Code, w.Body.String())
			assert.Equal(t, []string{"fast", "stable-upstream"}, seen)
		})
	}
}

func TestCombinedModelMultipartFallbackPreservesFilesFieldsAndPartHeaders(t *testing.T) {
	for _, tc := range []struct {
		name              string
		pass, nextChannel bool
	}{{name: "passthrough", pass: true}, {name: "converted"}, {name: "converted-to-passthrough", nextChannel: true}} {
		t.Run(tc.name, func(t *testing.T) {
			var seen []string
			r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
				reader, err := req.MultipartReader()
				if !assert.NoError(t, err) {
					w.WriteHeader(400)
					return
				}
				values := map[string][]string{}
				for {
					part, err := reader.NextRawPart()
					if err == io.EOF {
						break
					}
					if !assert.NoError(t, err) {
						w.WriteHeader(400)
						return
					}
					data, err := io.ReadAll(part)
					assert.NoError(t, err)
					values[part.FormName()] = append(values[part.FormName()], string(data))
					if (tc.pass || tc.nextChannel && len(seen) > 0) && part.FormName() == "image" {
						assert.Equal(t, "retained", part.Header.Get("X-Fixture-Part"))
						assert.Equal(t, "fixture.png", part.FileName())
					}
				}
				assert.Equal(t, []string{"one", "two"}, values["provider_option"])
				assert.Equal(t, []string{"\x89PNG\r\n\x1a\nfixture"}, values["image"])
				assert.Equal(t, []string{"mask-bytes"}, values["mask"])
				assert.Equal(t, []string{"keep prompt"}, values["prompt"])
				name := strings.Join(values["model"], ",")
				seen = append(seen, name)
				w.Header().Set("Content-Type", "application/json")
				if name != "stable-upstream" {
					w.WriteHeader(402)
					_, _ = io.WriteString(w, `{"error":{"message":"unavailable"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"created":1,"data":[{"b64_json":"AA=="}]}`)
			})
			r.POST("/v1/images/edits", middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAIImage) })
			config := `{"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}},"pass_through_body_enabled":` + strconv.FormatBool(tc.pass) + `}`
			mapping := `{"stable":"stable-upstream"}`
			if tc.nextChannel {
				config = `{}`
				mapping = `{"window-chat":"fast"}`
				first, err := model.GetChannelById(954, true)
				require.NoError(t, err)
				second := *first
				second.Id = 955
				second.Setting = common.GetPointer(`{"pass_through_body_enabled":true,"combined_models":{"window-chat":{"variants":[{"model":"stable"}]}}}`)
				second.ModelMapping = common.GetPointer(`{"stable":"stable-upstream"}`)
				require.NoError(t, model.DB.Create(&second).Error)
				require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-chat", ChannelId: 955, Enabled: true, Priority: common.GetPointer(int64(0))}).Error)
				require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = ?", 954).Update("priority", 10).Error)
			}
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"setting": config, "model_mapping": mapping}).Error)
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			for _, field := range [][2]string{{"model", "window-chat"}, {"prompt", "keep prompt"}, {"provider_option", "one"}, {"provider_option", "two"}} {
				require.NoError(t, form.WriteField(field[0], field[1]))
			}
			part, err := form.CreatePart(textproto.MIMEHeader{"Content-Disposition": {`form-data; name="image"; filename="fixture.png"`}, "Content-Type": {"image/png"}, "X-Fixture-Part": {"retained"}})
			require.NoError(t, err)
			_, err = io.WriteString(part, "\x89PNG\r\n\x1a\nfixture")
			require.NoError(t, err)
			mask, err := form.CreateFormFile("mask", "mask.png")
			require.NoError(t, err)
			_, err = io.WriteString(mask, "mask-bytes")
			require.NoError(t, err)
			require.NoError(t, form.Close())
			req := httptest.NewRequest(http.MethodPost, "/v1/images/edits", &body)
			req.Header.Set("Content-Type", form.FormDataContentType())
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, 200, w.Code, w.Body.String())
			assert.Equal(t, []string{"fast", "stable-upstream"}, seen)
		})
	}
}

func TestCombinedModelRelayUsesOrderedVariantsAndPreservesRawFields(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		t.Run("passthrough="+strconv.FormatBool(passthrough), func(t *testing.T) {
			cfg := model_setting.GetGlobalSettings()
			old := cfg.PassThroughRequestEnabled
			cfg.PassThroughRequestEnabled = passthrough
			t.Cleanup(func() { cfg.PassThroughRequestEnabled = old })
			var seen []string
			router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				require.NoError(t, common.DecodeJson(r.Body, &body))
				name, _ := body["model"].(string)
				seen = append(seen, name)
				if passthrough {
					assert.Equal(t, "keep-me", body["provider_extension"])
				}
				w.Header().Set("Content-Type", "application/json")
				if name != "stable-upstream" {
					w.WriteHeader(402)
					_, _ = io.WriteString(w, `{"error":{"message":"variant unavailable","type":"upstream_error"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"chat","model":"stable-upstream","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
			})
			settingJSON := `{"combined_models":{"window-chat":{"variants":[{"model":"fast","max_context_tokens":64000},{"model":"stable","max_context_tokens":128000}]}}}`
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"setting": settingJSON, "model_mapping": `{"stable":"stable-upstream"}`}).Error)
			require.NoError(t, setting.SetModelWindows(`[{"id":"alias","group":"default","models":["window-chat"],"seconds":86400,"requests":2},{"id":"fast","group":"default","models":["fast"],"seconds":86400,"requests":1},{"id":"stable","group":"default","models":["stable"],"seconds":86400,"requests":1}]`))
			w := postWindowChat(router, `,"max_tokens":8,"provider_extension":"keep-me"`)
			require.Equal(t, 200, w.Code, w.Body.String())
			assert.Equal(t, []string{"fast", "stable-upstream"}, seen)
			assert.Contains(t, w.Body.String(), `"model":"window-chat"`)
			var rows []model.ModelWindow
			require.NoError(t, model.DB.Find(&rows).Error)
			counts := map[string]int64{}
			for _, row := range rows {
				counts[row.RuleID] = row.Requests
			}
			aliasRules := setting.ModelWindowsFor("default", "window-chat")
			fastRules := setting.ModelWindowsFor("default", "fast")
			stableRules := setting.ModelWindowsFor("default", "stable")
			require.Len(t, aliasRules, 1)
			require.Len(t, fastRules, 1)
			require.Len(t, stableRules, 1)
			assert.EqualValues(t, 1, counts[aliasRules[0].ID])
			assert.EqualValues(t, 0, counts[fastRules[0].ID], "failed variant must refund its own window")
			assert.EqualValues(t, 1, counts[stableRules[0].ID])
		})
	}
}

func TestCombinedModelContextSkipsTooSmallVariantWithoutMonetaryCounting(t *testing.T) {
	old := constant.CountToken
	constant.CountToken = false
	t.Cleanup(func() { constant.CountToken = old })
	var seen []string
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		require.NoError(t, common.DecodeJson(r.Body, &body))
		seen = append(seen, body.Model)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chat","model":"stable","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
	})
	settings := `{"combined_models":{"window-chat":{"variants":[{"model":"small","max_context_tokens":1},{"model":"stable","max_context_tokens":64000}]}}}`
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("setting", settings).Error)
	w := postWindowChat(router, `,"max_tokens":8`)
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Equal(t, []string{"stable"}, seen)
}

func TestCombinedModelExhaustsDistinctEnabledKeysBeforeNextVariant(t *testing.T) {
	for _, mode := range []constant.MultiKeyMode{constant.MultiKeyModeRandom, constant.MultiKeyModePolling} {
		t.Run(string(mode), func(t *testing.T) {
			var seen []string
			router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model string `json:"model"`
				}
				assert.NoError(t, common.DecodeJson(r.Body, &body))
				seen = append(seen, body.Model+":"+r.Header.Get("Authorization"))
				w.Header().Set("Content-Type", "application/json")
				if body.Model == "fast" {
					w.WriteHeader(402)
					_, _ = io.WriteString(w, `{"error":{"message":"unavailable"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			})
			config := `{"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}}}`
			info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: mode, MultiKeyStatusList: map[int]int{1: common.ChannelStatusManuallyDisabled}}
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"setting": config, "key": "key-a\nkey-disabled\nkey-b", "channel_info": info}).Error)
			w := postWindowChat(router, "")
			require.Equal(t, 200, w.Code, w.Body.String())
			require.Len(t, seen, 3)
			assert.ElementsMatch(t, []string{"fast:Bearer key-a", "fast:Bearer key-b"}, seen[:2])
			assert.Contains(t, []string{"stable:Bearer key-a", "stable:Bearer key-b"}, seen[2])
		})
	}
}

func TestCombinedModelQuotaSkipsVariantAndClearsRetryAfterOnSuccess(t *testing.T) {
	var seen []string
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		seen = append(seen, body.Model)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("setting", `{"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}}}`).Error)
	require.NoError(t, setting.SetModelWindows(`[{"group":"default","models":["fast"],"seconds":86400,"requests":1}]`))
	hold, err := model.ReserveModelWindows(954, setting.ModelWindowsFor("default", "fast"), 0, 0, time.Now().Unix())
	require.NoError(t, err)
	require.NoError(t, hold.Finish(true, nil))
	w := postWindowChat(router, "")
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Equal(t, []string{"stable"}, seen)
	assert.Empty(t, w.Header().Get("Retry-After"), "a rejected variant's quota must not rate-limit a successful response")
}

func TestCombinedModelUpstreamRetryAfterDoesNotLeakToSuccessfulVariant(t *testing.T) {
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		w.Header().Set("Content-Type", "application/json")
		if body.Model == "fast" {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(429)
			_, _ = io.WriteString(w, `{"error":{"message":"busy"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("setting", `{"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}}}`).Error)
	w := postWindowChat(router, "")
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Empty(t, w.Header().Get("Retry-After"))
}

func TestCombinedModelExhaustionContinuesOtherAliasChannelThenGlobalFallback(t *testing.T) {
	cfg := operation_setting.GetRelayFallbackSetting()
	old := *cfg
	t.Cleanup(func() { *cfg = old })
	*cfg = operation_setting.RelayFallbackSetting{EnableFallback: true, FallbackChatModels: "window-backup"}
	var seen []string
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		seen = append(seen, body.Model)
		w.Header().Set("Content-Type", "application/json")
		if body.Model != "window-backup" {
			w.WriteHeader(402)
			_, _ = io.WriteString(w, `{"error":{"message":"unavailable"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"priority": 100, "setting": `{"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}}}`}).Error)
	channel, err := model.GetChannelById(954, true)
	require.NoError(t, err)
	channel.Id, channel.Priority = 955, common.GetPointer[int64](0)
	channel.Setting = common.GetPointer(`{"combined_models":{"window-chat":{"variants":[{"model":"other"}]}}}`)
	require.NoError(t, model.DB.Create(channel).Error)
	require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = ?", 954).Update("priority", 100).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-chat", ChannelId: 955, Enabled: true}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 955, Enabled: true}).Error)
	w := postWindowChat(router, "")
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Equal(t, []string{"fast", "stable", "other", "window-backup"}, seen)
}

func TestCombinedModelPinnedExcludedChannelCannotBeSelectedAgain(t *testing.T) {
	modelWindowRouter(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected dispatch") })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Set("specific_channel_id", "954")
	c.Set("channel_id", 954)
	c.Set("channel_type", constant.ChannelTypeOpenAI)
	p := &service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: "window-chat", IgnoredChannelIds: []int{954}}
	channel, apiErr := getChannel(c, &relaycommon.RelayInfo{OriginModelName: "window-chat"}, p)
	assert.Nil(t, channel)
	require.NotNil(t, apiErr, "context/access/quota skips must not loop on an ignored pinned channel")
}

func TestCombinedModelPendingChannelDeletionPreventsAnotherDispatch(t *testing.T) {
	var seen []string
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		assert.NoError(t, common.DecodeJson(req.Body, &body))
		seen = append(seen, body.Model)
		if body.Model == "fast" {
			assert.NoError(t, model.DB.Delete(&model.Channel{}, 954).Error)
			w.WriteHeader(402)
			_, _ = io.WriteString(w, `{"error":{"message":"unavailable"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("setting", `{"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}}}`).Error)
	w := postWindowChat(r, "")
	assert.Equal(t, 402, w.Code, w.Body.String())
	assert.Equal(t, []string{"fast"}, seen)
}

func TestCombinedModelAllVariantQuotaRejectionsPreserveFinalRetryAfter(t *testing.T) {
	r := modelWindowRouter(t, func(http.ResponseWriter, *http.Request) { t.Error("quota-rejected variant reached upstream") })
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("setting", `{"combined_models":{"window-chat":{"variants":[{"model":"fast"},{"model":"stable"}]}}}`).Error)
	require.NoError(t, setting.SetModelWindows(`[{"group":"default","models":["fast","stable"],"seconds":86400,"requests":1}]`))
	hold, err := model.ReserveModelWindows(954, setting.ModelWindowsFor("default", "fast"), 0, 0, time.Now().Unix())
	require.NoError(t, err)
	require.NoError(t, hold.Finish(true, nil))
	w := postWindowChat(r, "")
	assert.Equal(t, 429, w.Code, w.Body.String())
	assert.NotEmpty(t, w.Header().Get("Retry-After"))
	assert.Contains(t, w.Body.String(), "model_window_exceeded")
}

func TestCombinedModelGuardKeepsOrdinaryPinnedUpstreamFailureTerminal(t *testing.T) {
	old := common.RetryTimes
	common.RetryTimes = 1
	t.Cleanup(func() { common.RetryTimes = old })
	calls := 0
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":{"message":"temporary failure"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}, func(c *gin.Context) { c.Set("specific_channel_id", "954") })
	w := postWindowChat(r, "")
	require.Equal(t, 502, w.Code, w.Body.String())
	assert.Equal(t, 1, calls, "ordinary pinned upstream failures are not retried by the existing policy")
}

func TestCombinedModelSkipsBlockedAndMembershipRestrictedVariants(t *testing.T) {
	var seen []string
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		var body struct{ Model string }
		assert.NoError(t, common.DecodeJson(req.Body, &body))
		seen = append(seen, body.Model)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}, func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BlockedModels: []string{"blocked"}})
	})
	pg := operation_setting.GetPlaygroundSetting()
	old := *pg
	t.Cleanup(func() { *pg = old })
	pg.StudioDiscordGateModels = "members-only"
	pg.StudioDiscordGateRegex = ""
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("setting", `{"combined_models":{"window-chat":{"variants":[{"model":"blocked"},{"model":"members-only"},{"model":"available"}]}}}`).Error)
	w := postWindowChat(r, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"available"}, seen)
}
