package controller

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func useDiscordFixture(t *testing.T, endpoint string) {
	t.Helper()
	base, err := url.Parse(endpoint)
	require.NoError(t, err)
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = statusProbeTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "discord.com" {
			req = req.Clone(req.Context())
			req.URL.Scheme, req.URL.Host = base.Scheme, base.Host
			req.URL.Path = strings.TrimPrefix(req.URL.Path, "/api/v10")
		}
		return previous.RoundTrip(req)
	})
}

func modelAccessFixture(t *testing.T) *gin.Engine {
	t.Helper()
	require.NoError(t, i18n.Init())
	previousDB := model.DB
	initModelListColumnNames(t)
	model.DB = previousDB
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}, &model.User{}, &model.Channel{}, &model.Ability{}, &model.UserIPActivity{}, &model.Log{}, &model.UserModelAlias{}, &model.ByogSetting{}, &model.ByogModel{}, &model.NotebookDeployment{}, &model.BatchFile{}))
	oldLog, oldRedis, oldCache := model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled
	model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled = model.DB, false, false
	pg, oauth := operation_setting.GetPlaygroundSetting(), system_setting.GetDiscordSettings()
	prevPG, prevOAuth := *pg, *oauth
	common.OptionMapRWMutex.Lock()
	old := common.OptionMap
	common.OptionMap = maps.Clone(old)
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	common.OptionMap["discord_bot.enabled"] = "true"
	common.OptionMap["discord_bot.token"] = "fixture-bot"
	common.OptionMapRWMutex.Unlock()
	oauth.Enabled, oauth.ClientId = true, "test-client"
	t.Cleanup(func() {
		model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled = oldLog, oldRedis, oldCache
		common.OptionMapRWMutex.Lock()
		common.OptionMap, *pg, *oauth = old, prevPG, prevOAuth
		common.OptionMapRWMutex.Unlock()
	})
	require.NoError(t, model.UpdateOptionsBulk(map[string]string{
		"playground_setting.studio_discord_gate_models":     "members-chat, studio-image",
		"playground_setting.studio_discord_gate_regex":      `^premium-`,
		"playground_setting.studio_discord_gate_guild_id":   "123456789012345678",
		"playground_setting.studio_discord_gate_invite_url": "https://discord.gg/fixture",
	}))
	require.NoError(t, model.DB.Create(&model.User{Id: 84, Username: "access-test", Status: common.UserStatusEnabled, Group: "default"}).Error)
	r := gin.New()
	r.Use(middleware.BodyStorageCleanup(), func(c *gin.Context) {
		// Access checks do not exercise client-IP telemetry. httptest's default
		// address would otherwise start unrelated work past fixture cleanup.
		c.Request.RemoteAddr = ""
		c.Set("id", 84)
		setStudioSessionFixture(c, 84)
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	})
	r.POST("/pg/chat/completions", middleware.Distribute(), Playground)
	r.POST("/v1/chat/completions", middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAI) })
	r.POST("/v1/videos", middleware.Distribute(), RelayTask)
	r.POST("/v1/images/generations", middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAIImage) })
	r.POST("/pg/images/generations", middleware.Distribute(), PlaygroundImages)
	r.POST("/pg/videos/generations", middleware.Distribute(), PlaygroundVideo)
	r.POST("/options", UpdateOptionsBulk)
	r.POST("/v1/batches", CreateBatch)
	r.GET("/api/user/studio/discord-gate/status", GetStudioDiscordGateStatus)
	return r
}

func accessRequest(r *gin.Engine, path, payload string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestModelAccessRequiresDiscordBeforeRelayAndBatch(t *testing.T) {
	r := modelAccessFixture(t)
	file := filepath.Join(t.TempDir(), "batch.jsonl")
	require.NoError(t, os.WriteFile(file, []byte(`{"custom_id":"1","body":{"model":"public"}}
{"custom_id":"2","body":{"model":"premium-b"}}`), 0600))
	require.NoError(t, model.DB.Create(&model.BatchFile{Id: "file-fixture", UserId: 84, StoragePath: file}).Error)
	for _, tc := range []struct{ path, payload string }{
		{"/pg/chat/completions", `{"model":"premium-a","messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/chat/completions", `{"model":"members-chat:floor:online","messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/videos", `{"model":"premium-video","prompt":"hello"}`},
		{"/v1/images/generations", `{"model":"studio-image","prompt":"hello"}`},
		{"/pg/images/generations", `{"model":"studio-image","prompt":"hello"}`},
		{"/pg/videos/generations", `{"model":"premium-video","prompt":"hello"}`},
		{"/v1/batches", `{"input_file_id":"file-fixture","endpoint":"/v1/chat/completions"}`},
	} {
		w := accessRequest(r, tc.path, tc.payload)
		assert.Equal(t, 403, w.Code, tc.path+": "+w.Body.String())
		assert.Contains(t, w.Body.String(), "STUDIO_DISCORD_GATE_REQUIRED")
		assert.Contains(t, w.Body.String(), "https://discord.gg/fixture")
		assert.NotContains(t, w.Body.String(), "fixture-bot")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/user/studio/discord-gate/status?model=premium-video", nil))
	assert.Contains(t, w.Body.String(), `"gated_models":["premium-video"]`)
	assert.NotContains(t, w.Body.String(), "fixture-bot")
	require.Error(t, model.UpdateOption("playground_setting.studio_discord_gate_regex", "["))
	common.OptionMapRWMutex.Lock()
	common.OptionMap["discord_bot.enabled"] = "false"
	common.OptionMapRWMutex.Unlock()
	w = accessRequest(r, "/pg/chat/completions", `{"model":"premium-a"}`)
	assert.Equal(t, 503, w.Code)
	assert.Contains(t, w.Body.String(), "DISCORD_GATE_UNAVAILABLE")
}

func TestModelAccessRegexOnlyRequiresMatchingGuild(t *testing.T) {
	r := modelAccessFixture(t)
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = statusProbeTransport(func(req *http.Request) (*http.Response, error) {
		body := `{"id":"123456789012345678"}`
		if strings.Contains(req.URL.Path, "/invites/") {
			body = `{}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})
	w := accessRequest(r, "/options", `{"options":{"playground_setting.studio_discord_gate_models":"","playground_setting.studio_discord_gate_regex":"^other-"}}`)
	assert.Contains(t, w.Body.String(), `"success":false`)
	w = accessRequest(r, "/pg/chat/completions", `{"model":"members-chat"}`)
	assert.Equal(t, 403, w.Code, w.Body.String())
}

func TestModelAccessSkipsRestrictedFallback(t *testing.T) {
	modelAccessFixture(t)
	c := newFallbackTestContext(context.Background())
	c.Set("id", 84)
	defer common.CleanupBodyStorage(c)
	info := &relaycommon.RelayInfo{OriginModelName: "public", RequestedModelName: "public"}
	retry := &service.RetryParam{Ctx: c, Retry: common.GetPointer(0)}
	fb := &fallbackState{models: []string{"premium-a", "available"}, orig: "public", on: true}
	require.True(t, advanceFallbackModel(c, info, retry, fb, "unavailable"))
	assert.Equal(t, "available", retry.ModelName)
	assert.False(t, c.Writer.Written())
}

func TestModelAccessVerifiedMemberAndPublicChat(t *testing.T) {
	r := modelAccessFixture(t)
	prices, err := common.Marshal(ratio_setting.GetModelPriceCopy())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(prices))) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"members-chat":0,"public":0}`))
	var checks, calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/guilds/123456789012345678/members/123" {
			assert.Equal(t, "Bot fixture-bot", r.Header.Get("Authorization"))
			if checks.Add(1) == 1 {
				_, _ = io.WriteString(w, `{"user":{"id":"123"}}`)
			} else {
				_, _ = io.WriteString(w, `{"user":{"id":"other"}}`)
			}
			return
		}
		calls.Add(1)
		_, _ = io.WriteString(w, `{"id":"chat","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
	}))
	t.Cleanup(server.Close)
	useDiscordFixture(t, server.URL)
	service.InitHttpClient()
	require.NoError(t, model.DB.Create(&model.Channel{Id: 84, Name: "fixture", Key: "fixture", BaseURL: &server.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "members-chat,public", Group: "default"}).Error)
	for _, name := range []string{"public", "members-chat"} {
		require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: 84, Enabled: true}).Error)
	}
	const payload = `{"model":"members-chat","messages":[{"role":"user","content":"hi"}]}`
	w := accessRequest(r, "/pg/chat/completions", strings.Replace(payload, "members-chat", "public", 1))
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Zero(t, checks.Load())
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 84).Update("discord_id", "123").Error)
	w = accessRequest(r, "/v1/chat/completions", payload)
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Equal(t, int32(1), checks.Load())
	w = accessRequest(r, "/pg/chat/completions", payload)
	assert.Equal(t, 503, w.Code, w.Body.String())
	assert.Equal(t, int32(2), checks.Load())
	assert.Equal(t, int32(2), calls.Load())
}
