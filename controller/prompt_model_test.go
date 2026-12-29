package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPromptModelInjectsSystemPromptAndRestoresOriginalModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	body := []byte(`{"model":"visible-prompt","messages":[{"role":"user","content":"hi"}]}`)
	storage, err := common.CreateBodyStorage(body)
	require.NoError(t, err)
	c.Set(common.KeyBodyStorage, storage)
	c.Request.Body = httptest.NewRequest(http.MethodPost, "/", strings.NewReader("")).Body

	info := &relaycommon.RelayInfo{
		OriginModelName: "visible-prompt", RequestedModelName: "visible-prompt",
		Request: &dto.GeneralOpenAIRequest{Model: "visible-prompt"},
	}
	retryParam := &service.RetryParam{Ctx: c, Retry: common.GetPointer(0)}
	model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{
		"visible-prompt": {
			ModelName: "visible-prompt", Backend: "background-model",
			SystemPrompt: "You are a customized assistant.",
		},
	})
	t.Cleanup(func() { model.SetPromptModelEntriesForTest(nil) })

	rt, err := preparePromptModel(c, info)
	require.NoError(t, err)
	require.NotNil(t, rt)
	require.NoError(t, rt.activate(c, info, retryParam))
	assert.Equal(t, "background-model", info.OriginModelName)
	assert.Equal(t, "visible-prompt", info.RequestedModelName)
	assert.Equal(t, "visible-prompt", c.GetString("client_requested_model"))
	assert.Equal(t, "background-model", retryParam.ModelName)

	stored, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	raw, err := stored.Bytes()
	require.NoError(t, err)
	var payload map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &payload))
	assert.Equal(t, "background-model", payload["model"])
	messages := payload["messages"].([]interface{})
	require.Len(t, messages, 2)
	assert.Equal(t, "system", messages[0].(map[string]interface{})["role"])
	assert.Equal(t, "You are a customized assistant.", messages[0].(map[string]interface{})["content"])

	require.True(t, rt.restoreWithInfo(c, info, retryParam))
	assert.Equal(t, "visible-prompt", info.OriginModelName)
	assert.Equal(t, "visible-prompt", retryParam.ModelName)
	stored, err = common.GetBodyStorage(c)
	require.NoError(t, err)
	raw, err = stored.Bytes()
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &payload))
	assert.Equal(t, "visible-prompt", payload["model"])
	restoredMsgs := payload["messages"].([]interface{})
	require.Len(t, restoredMsgs, 1, "system prompt must not leak into the second-phase request")
	assert.Equal(t, "hi", restoredMsgs[0].(map[string]interface{})["content"])
}

func TestPromptModelBackendMembershipCannotBeBypassed(t *testing.T) {
	router := modelAccessFixture(t)
	prices, err := common.Marshal(ratio_setting.GetModelPriceCopy())
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(prices)))
		model.SetPromptModelEntriesForTest(nil)
	})
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"public":0,"premium-a":0}`))
	var calls []string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		calls = append(calls, body["model"].(string))
		assert.NotContains(t, body["messages"], map[string]any{"role": "system", "content": "Private prompt"})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
	}))
	t.Cleanup(provider.Close)
	service.InitHttpClient()
	require.NoError(t, model.DB.Create(&model.Channel{Id: 84, Name: "fixture", Key: "fixture", BaseURL: &provider.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "public,premium-a", Group: "default"}).Error)
	for _, name := range []string{"public", "premium-a"} {
		require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: 84, Enabled: true}).Error)
	}
	model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"public": {ModelName: "public", Backend: "premium-a", SystemPrompt: "Private prompt"}})
	response := accessRequest(router, "/v1/chat/completions", `{"model":"public","messages":[{"role":"user","content":"hi"}]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, []string{"public"}, calls)
}

func TestPromptModelRejectsUnsupportedProtocolWithoutDispatch(t *testing.T) {
	calls := 0
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) { calls++ })
	router.POST("/v1/embeddings", middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatEmbedding) })
	model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: "Private prompt"}})
	t.Cleanup(func() { model.SetPromptModelEntriesForTest(nil) })
	response := accessRequest(router, "/v1/embeddings", `{"model":"window-chat","input":"hi"}`)
	assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	assert.Zero(t, calls)
}

func TestPromptModelContextFallbackReestimatesOriginalBody(t *testing.T) {
	previous := constant.CountToken
	constant.CountToken = false
	t.Cleanup(func() { constant.CountToken = previous })
	var models []string
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		models = append(models, body["model"].(string))
		assert.Len(t, body["messages"], 1, "neither backend prompt nor failed-attempt mutations may leak")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
	})
	settings := `{"capabilities":{"max_context_tokens":100}}`
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("setting", settings).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
	model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: strings.Repeat("Large administrator instruction. ", 100)}})
	t.Cleanup(func() { model.SetPromptModelEntriesForTest(nil) })
	response := postWindowChat(router, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, []string{"window-chat"}, models)
}

func TestPromptModelPaidRelayUsesVisibleBillingContract(t *testing.T) {
	for _, test := range []struct {
		name        string
		visibleMode string
		backendMode string
		price       string
		wantQuota   int
		restore     bool
	}{
		{"input only", "input_only", "output_only", "", 6, false},
		{"output only", "output_only", "input_only", "", 14, false},
		{"per request", "ratio", "characters", "0.02", 20_000, false},
		{"characters", "characters", "ratio", "2", 32, false},
		{"restored characters", "characters", "ratio", "2", 14, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var served []string
			router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model string `json:"model"`
				}
				assert.NoError(t, common.DecodeJson(r.Body, &body))
				served = append(served, body.Model)
				w.Header().Set("Content-Type", "application/json")
				if test.restore && body.Model == "window-backup" {
					w.WriteHeader(http.StatusBadGateway)
					_, _ = w.Write([]byte(`{"error":{"message":"fixture backend unavailable"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"model":"provider-model","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":7,"total_tokens":10}}`))
			}, func(c *gin.Context) {
				common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPriority: []string{"wallet"}})
			})
			require.NoError(t, model.DB.AutoMigrate(&model.UserBalancePackage{}, &model.Token{}, &model.UserSubscription{}))
			oldBatch, oldCount, oldUnit := common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit
			common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit = false, false, 1_000_000
			billing := config.GlobalConfig.Get("billing_setting").(*billing_setting.BillingSetting)
			oldModes := billing_setting.GetBillingModeCopy()
			oldRatios, err := common.Marshal(ratio_setting.GetModelRatioCopy())
			require.NoError(t, err)
			oldCompletions, err := common.Marshal(ratio_setting.GetCompletionRatioCopy())
			require.NoError(t, err)
			t.Cleanup(func() {
				common.BatchUpdateEnabled, constant.CountToken, common.QuotaPerUnit = oldBatch, oldCount, oldUnit
				billing.BillingMode = oldModes
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(oldRatios)))
				require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(string(oldCompletions)))
				model.SetPromptModelEntriesForTest(nil)
			})
			billing.BillingMode = map[string]string{"window-chat": test.visibleMode, "window-backup": test.backendMode}
			prices := `{}`
			if test.price != "" {
				prices = `{"window-chat":` + test.price + `}`
			}
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices))
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"window-chat":2,"window-backup":100}`))
			require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"window-chat":1,"window-backup":9}`))
			require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 954).Update("quota", 1_000_000).Error)
			pkg := &model.UserBalancePackage{UserId: 954, Type: 0, InitialAmount: 1_000_000, RemainingAmount: 1_000_000, ModelFilterMode: "whitelist", Models: "window-chat"}
			require.NoError(t, model.DB.Create(pkg).Error)
			require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
			model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: "A"}})
			req := httptest.NewRequest(http.MethodPost, "/pg/chat/completions", strings.NewReader(`{"model":"window-chat","messages":[{"role":"user","content":"hi"}]}`))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Contains(t, response.Body.String(), `"model":"window-chat"`)
			wantModels := []string{"window-backup"}
			if test.restore {
				wantModels = append(wantModels, "window-chat")
			}
			assert.Equal(t, wantModels, served)
			var user model.User
			require.NoError(t, model.DB.First(&user, 954).Error)
			assert.Equal(t, 1_000_000-test.wantQuota, user.Quota, "wallet must use the visible model's mode and price")
			require.NoError(t, model.DB.First(pkg, pkg.Id).Error)
			assert.EqualValues(t, 1_000_000-test.wantQuota, pkg.RemainingAmount, "redemption ledger must match the wallet exactly")
		})
	}
}

func TestPromptModelDoesNotBypassRelayForHostedVisibleModel(t *testing.T) {
	var models []string
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		models = append(models, body["model"].(string))
		assert.Contains(t, body["messages"], map[string]any{"role": "system", "content": "Administrator prompt"})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
	})
	require.NoError(t, model.DB.AutoMigrate(&model.FineTuningJob{}))
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	oldEnabled := common.OptionMap["model_deployment.fine_tuning.enabled"]
	oldServing := common.OptionMap["model_deployment.fine_tuning.serving_enabled"]
	common.OptionMap["model_deployment.fine_tuning.enabled"] = "true"
	common.OptionMap["model_deployment.fine_tuning.serving_enabled"] = "true"
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap["model_deployment.fine_tuning.enabled"] = oldEnabled
		common.OptionMap["model_deployment.fine_tuning.serving_enabled"] = oldServing
		common.OptionMapRWMutex.Unlock()
		model.SetPromptModelEntriesForTest(nil)
	})
	// A matching private hosted model previously short-circuited Distribute,
	// even returning 402 here before the configured prompt backend was tried.
	require.NoError(t, model.DB.Create(&model.FineTuningJob{
		JobID: "prompt-hosted", UserId: 954, Model: "base", FineTunedModel: "window-chat",
		Status: "succeeded", ServingStatus: "running", ServingEndpointURL: "http://127.0.0.1:1",
	}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
	model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: "Administrator prompt"}})
	response := postWindowChat(router, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, []string{"window-backup"}, models)
}

func TestPromptModelRoutingPrecedesVisibleDirectHandlersAndAffinity(t *testing.T) {
	for _, kind := range []string{"byog", "deployment", "affinity"} {
		t.Run(kind, func(t *testing.T) {
			var served []string
			router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				assert.NoError(t, common.DecodeJson(r.Body, &body))
				served = append(served, body["model"].(string))
				if body["model"] == "window-backup" {
					assert.Contains(t, body["messages"], map[string]any{"role": "system", "content": "Administrator prompt"})
					assert.NotContains(t, body, "visible_affinity_marker")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
			}, func(c *gin.Context) { c.Request.Header.Set("X-Prompt-Affinity-Test", t.Name()) })
			require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
			switch kind {
			case "byog":
				require.NoError(t, model.DB.AutoMigrate(&model.ByogNode{}))
				require.NoError(t, model.DB.Create(&model.ByogSetting{Enabled: true}).Error)
				require.NoError(t, model.DB.Create(&model.ByogModel{ModelId: "window-chat", DownloadUrl: "https://example.invalid/fixture", IsEnabled: true}).Error)
			case "deployment":
				direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					served = append(served, "direct-deployment")
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"direct"}}]}`))
				}))
				t.Cleanup(direct.Close)
				require.NoError(t, model.CreateNotebookDeployment(&model.NotebookDeployment{
					Provider: "fixture", Name: "window-chat", ModelID: "window-chat", ModelRepo: "fixture", TaskType: "text", Accelerator: "cpu",
					Status: "running", EndpointURL: direct.URL, Enabled: 1, Group: "default",
				}))
				common.OptionMapRWMutex.Lock()
				if common.OptionMap == nil {
					common.OptionMap = map[string]string{}
				}
				old, existed := common.OptionMap["model_deployment.priority"]
				common.OptionMap["model_deployment.priority"] = "deployments_first"
				common.OptionMapRWMutex.Unlock()
				t.Cleanup(func() {
					common.OptionMapRWMutex.Lock()
					defer common.OptionMapRWMutex.Unlock()
					if existed {
						common.OptionMap["model_deployment.priority"] = old
					} else {
						delete(common.OptionMap, "model_deployment.priority")
					}
				})
			case "affinity":
				cfg := operation_setting.GetChannelAffinitySetting()
				old := *cfg
				t.Cleanup(func() { service.ClearChannelAffinityCacheAll(); *cfg = old })
				*cfg = operation_setting.ChannelAffinitySetting{Enabled: true, DefaultTTLSeconds: 60, Rules: []operation_setting.ChannelAffinityRule{{
					Name: t.Name(), ModelRegex: []string{"^window-chat$"}, IncludeRuleName: true, IncludeModelName: true,
					KeySources:         []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Prompt-Affinity-Test"}},
					SkipRetryOnFailure: true, ParamOverrideTemplate: map[string]any{"visible_affinity_marker": true},
				}}}
				seed, _ := gin.CreateTestContext(httptest.NewRecorder())
				seed.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				seed.Request.Header.Set("X-Prompt-Affinity-Test", t.Name())
				_, found := service.GetPreferredChannelByAffinity(seed, "window-chat", "default")
				require.False(t, found)
				service.RecordChannelAffinity(seed, 954)
				id, found := service.GetPreferredChannelByAffinity(seed, "window-chat", "default")
				require.True(t, found)
				require.Equal(t, 954, id)
			}
			// A control request proves the colliding route is active without a
			// prompt model, rather than merely having an unused fixture present.
			control := postWindowChat(router, "")
			if kind == "byog" {
				require.Equal(t, http.StatusServiceUnavailable, control.Code, control.Body.String())
				require.Contains(t, control.Body.String(), "no_online_workers")
			} else {
				require.Equal(t, http.StatusOK, control.Code, control.Body.String())
				require.Len(t, served, 1)
				if kind == "deployment" {
					assert.Equal(t, "direct-deployment", served[0])
				}
			}
			served = nil
			model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: "Administrator prompt"}})
			t.Cleanup(func() { model.SetPromptModelEntriesForTest(nil) })
			response := postWindowChat(router, "")
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Equal(t, []string{"window-backup"}, served)
		})
	}
}

func TestSwitchRelayModelPreservesNativeBodyAndRollsBackOnFailure(t *testing.T) {
	for _, test := range []struct {
		name      string
		body      string
		request   dto.Request
		wantError bool
	}{
		{"gemini", `{"contents":[{"parts":[{"text":"hi"}]}]}`, &dto.GeminiChatRequest{}, false},
		{"invalid JSON", `{`, &dto.GeneralOpenAIRequest{Model: "original"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(test.body))
			c.Request.Header.Set("Content-Type", "application/json")
			storage, err := common.CreateBodyStorage([]byte(test.body))
			require.NoError(t, err)
			c.Set(common.KeyBodyStorage, storage)
			t.Cleanup(func() {
				current, _ := common.GetBodyStorage(c)
				if current != nil {
					_ = current.Close()
				}
			})
			info := &relaycommon.RelayInfo{OriginModelName: "original", Request: test.request}
			err = switchRelayModel(c, info, "replacement")
			if test.wantError {
				require.Error(t, err)
				assert.Equal(t, "original", info.OriginModelName)
				assert.Equal(t, "original", info.Request.(*dto.GeneralOpenAIRequest).Model)
				assert.Empty(t, c.GetString("original_model"))
				return
			}
			require.NoError(t, err)
			current, err := common.GetBodyStorage(c)
			require.NoError(t, err)
			raw, err := current.Bytes()
			require.NoError(t, err)
			assert.JSONEq(t, test.body, string(raw), "native Gemini selects the model in its URL, never in the JSON body")
			assert.Equal(t, "replacement", info.OriginModelName)
		})
	}
}

func TestPromptModelBackendBlocklistFallsBackWithoutLeakingPrompt(t *testing.T) {
	var models []string
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		models = append(models, body["model"].(string))
		assert.NotContains(t, body["messages"], map[string]any{"role": "system", "content": "Private administrator prompt"})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
	}, func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BlockedModels: []string{"window-backup"}})
	})
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
	model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: "Private administrator prompt"}})
	t.Cleanup(func() { model.SetPromptModelEntriesForTest(nil) })
	response := postWindowChat(router, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, []string{"window-chat"}, models)
}

func TestPromptModelInjectedInputCountsBeforeWindowReservation(t *testing.T) {
	calls := 0
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
	})
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
	require.NoError(t, setting.SetModelWindows(`[{"group":"default","models":["window-chat"],"seconds":86400,"input":20}]`))
	model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: strings.Repeat("Administrator instruction. ", 50)}})
	t.Cleanup(func() { model.SetPromptModelEntriesForTest(nil) })
	response := postWindowChat(router, "")
	assert.Equal(t, http.StatusTooManyRequests, response.Code, response.Body.String())
	assert.Zero(t, calls, "injected input must be reserved before dispatch")
}

func TestPromptModelNativeInstructionsPreserveTypedBlocks(t *testing.T) {
	for _, test := range []struct {
		name, format, body, key string
		request                 dto.Request
	}{
		{"claude", "claude", `{"model":"visible","messages":[{"role":"user","content":"hi"}],"system":[{"type":"text","text":"Client instruction","cache_control":{"type":"ephemeral"}}],"max_tokens":10}`, "system", &dto.ClaudeRequest{}},
		{"responses", "openai_responses", `{"model":"visible","input":"hi","instructions":"Client instruction","tools":[{"type":"function","name":"fixture","parameters":{"type":"object"}}]}`, "instructions", &dto.OpenAIResponsesRequest{}},
		{"gemini", "gemini", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"system_instruction":{"parts":[{"text":"Client instruction"}]}}`, "systemInstruction", &dto.GeminiChatRequest{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(test.body))
			storage, err := common.CreateBodyStorage([]byte(test.body))
			require.NoError(t, err)
			c.Set(common.KeyBodyStorage, storage)
			require.NoError(t, common.Unmarshal([]byte(test.body), test.request))
			info := &relaycommon.RelayInfo{Request: test.request}
			require.NoError(t, injectPromptModelSystemPrompt(c, info, "Admin instruction"))
			stored, err := common.GetBodyStorage(c)
			require.NoError(t, err)
			defer stored.Close()
			raw, err := stored.Bytes()
			require.NoError(t, err)
			var body map[string]any
			require.NoError(t, common.Unmarshal(raw, &body))
			assert.Contains(t, string(raw), "Admin instruction")
			assert.Contains(t, string(raw), "Client instruction")
			assert.Contains(t, body, test.key)
			assert.Contains(t, info.Request.GetTokenCountMeta().CombineText, "Admin instruction")
			if test.name == "claude" {
				system := body["system"].([]any)
				require.Len(t, system, 2)
				assert.Equal(t, map[string]any{"type": "text", "text": "Admin instruction"}, system[0])
				assert.Contains(t, string(raw), `"cache_control":{"type":"ephemeral"}`)
				assert.Len(t, body["messages"], 1, "Claude messages must not contain a system role")
			}
			if test.name == "gemini" {
				assert.NotContains(t, body, "instructions")
				assert.NotContains(t, body, "system_instruction")
			}
			if test.name == "responses" {
				assert.Contains(t, string(raw), `"name":"fixture"`)
			}
		})
	}
}

func TestPromptModelRejectsInvalidConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	invalid := &model.Model{ModelName: "p", PromptModelEnabled: true, PromptModelBackend: "p", PromptModelSystemPrompt: "x"}
	require.Error(t, normalizePromptModelMeta(invalid))
	invalid.PromptModelBackend = ""
	require.Error(t, normalizePromptModelMeta(invalid))
	invalid.PromptModelBackend = "other"
	invalid.PromptModelSystemPrompt = ""
	require.Error(t, normalizePromptModelMeta(invalid))
	invalid.PromptModelSystemPrompt = "sys"
	require.NoError(t, normalizePromptModelMeta(invalid))
	_ = c
}

func TestPromptModelRelayBackendThenOriginalBeforeGlobalFallback(t *testing.T) {
	for _, test := range []struct {
		name           string
		backendStatus  int
		visibleChannel bool
	}{
		{"backend success", http.StatusOK, true},
		{"backend failure restores original", http.StatusBadGateway, true},
		{"virtual model without direct channel", http.StatusOK, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var attempts []string
			cfg := operation_setting.GetRelayFallbackSetting()
			old := *cfg
			t.Cleanup(func() { *cfg = old; model.SetPromptModelEntriesForTest(nil) })
			*cfg = operation_setting.RelayFallbackSetting{EnableFallback: true, FallbackChatModels: "window-backup"}
			router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				assert.NoError(t, common.DecodeJson(r.Body, &body))
				attempts = append(attempts, "direct")
				assert.Equal(t, "window-chat", body["model"])
				assert.NotContains(t, body["messages"], map[string]any{"role": "system", "content": "Administrator prompt"})
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"model":"window-chat","choices":[{"message":{"role":"assistant","content":"direct answer"}}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
			})
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				assert.NoError(t, common.DecodeJson(r.Body, &body))
				attempts = append(attempts, body["model"].(string))
				assert.Equal(t, "window-backup", body["model"])
				messages, ok := body["messages"].([]any)
				assert.True(t, ok)
				if len(messages) > 0 {
					assert.Equal(t, map[string]any{"role": "system", "content": "Administrator prompt"}, messages[0])
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(test.backendStatus)
				if test.backendStatus != http.StatusOK {
					_, _ = w.Write([]byte(`{"error":{"message":"backend unavailable"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"model":"window-backup","choices":[{"message":{"role":"assistant","content":"custom answer"}}],"usage":{"prompt_tokens":8,"completion_tokens":2,"total_tokens":10}}`))
			}))
			t.Cleanup(provider.Close)
			require.NoError(t, model.DB.Create(&model.Channel{Id: 955, Name: "prompt backend", Key: "fixture", BaseURL: &provider.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "window-backup", Group: "default"}).Error)
			require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 955, Enabled: true}).Error)
			if !test.visibleChannel {
				require.NoError(t, model.DB.Where("model = ?", "window-chat").Delete(&model.Ability{}).Error)
			}
			model.SetPromptModelEntriesForTest(map[string]model.PromptModelConfig{"window-chat": {ModelName: "window-chat", Backend: "window-backup", SystemPrompt: "Administrator prompt"}})
			response := postWindowChat(router, "")
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Contains(t, response.Body.String(), `"model":"window-chat"`)
			if test.backendStatus == http.StatusOK {
				assert.Equal(t, []string{"window-backup"}, attempts)
			} else {
				assert.Equal(t, []string{"window-backup", "direct"}, attempts)
			}
		})
	}
}
