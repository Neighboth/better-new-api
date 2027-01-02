package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func modelWindowRouter(t *testing.T, upstream http.HandlerFunc, before ...gin.HandlerFunc) *gin.Engine {
	t.Helper()
	previousDB := model.DB
	initModelListColumnNames(t)
	model.DB = previousDB
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.ModelWindow{}, &model.Model{}, &model.User{}, &model.Channel{}, &model.Ability{}, &model.UserIPActivity{}, &model.Log{}, &model.UserModelAlias{}, &model.ByogSetting{}, &model.ByogModel{}, &model.NotebookDeployment{}))
	oldLog, oldRedis, oldCache := model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled
	model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled = model.DB, false, false
	prices, err := common.Marshal(ratio_setting.GetModelPriceCopy())
	require.NoError(t, err)
	t.Cleanup(func() {
		model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled = oldLog, oldRedis, oldCache
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(prices)))
		require.NoError(t, setting.SetModelWindows(`[]`))
	})
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"window-chat":0,"window-backup":0}`))
	provider := httptest.NewServer(upstream)
	t.Cleanup(provider.Close)
	service.InitHttpClient()
	require.NoError(t, model.DB.Create(&model.User{Id: 954, Username: "window-fixture", Group: "default", Status: common.UserStatusEnabled}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 954, Name: "fixture", Key: "fixture", BaseURL: &provider.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "window-chat", Group: "default"}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-chat", ChannelId: 954, Enabled: true}).Error)
	r := gin.New()
	r.Use(middleware.BodyStorageCleanup(), func(c *gin.Context) {
		// These quota/routing fixtures have no client network identity. Do not
		// enqueue IP tracking against a database restored at test cleanup.
		c.Request.RemoteAddr = ""
		c.Set("id", 954)
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	})
	r.Use(before...)
	r.POST("/pg/chat/completions", middleware.Distribute(), Playground)
	r.POST("/v1/chat/completions", middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAI) })
	r.GET("/api/user/rate_limit", GetUserRateLimit)
	return r
}

func TestModelWindowPlaygroundAndAPIShareProviderUsage(t *testing.T) {
	var calls atomic.Int32
	r := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chat","model":"window-chat","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
	})
	require.NoError(t, setting.SetModelWindows(`[{"group":"default","regex":"^window-chat$","seconds":86400,"output":5}]`))
	for i, path := range []string{"/pg/chat/completions", "/v1/chat/completions", "/pg/chat/completions"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"window-chat","messages":[{"role":"user","content":"hi"}],"max_tokens":3}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if i < 2 {
			require.Equal(t, 200, w.Code, w.Body.String())
			continue
		}
		assert.Equal(t, 429, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "output tokens")
		wait, err := strconv.Atoi(w.Header().Get("Retry-After"))
		require.NoError(t, err)
		assert.Positive(t, wait)
		assert.LessOrEqual(t, wait, 86400)
	}
	assert.Equal(t, int32(2), calls.Load())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/user/rate_limit?model=window-chat&group=other", nil))
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/user/rate_limit?model=window-chat&group=default", nil))
	assert.JSONEq(t, `{"success":true,"data":[{"seconds":86400,"input":0,"output":5,"total":0,"requests":0}]}`, w.Body.String())
}

func postWindowChat(r *gin.Engine, extra string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"window-chat","messages":[{"role":"user","content":"hi"}]`+extra+`}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestModelWindowOmittedCapAndMissingUsage(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		t.Run("passthrough="+strconv.FormatBool(passthrough), func(t *testing.T) {
			cfg := model_setting.GetGlobalSettings()
			old := cfg.PassThroughRequestEnabled
			t.Cleanup(func() { cfg.PassThroughRequestEnabled = old })
			cfg.PassThroughRequestEnabled = passthrough
			var calls atomic.Int32
			r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
				var body struct {
					Cap int `json:"max_tokens"`
				}
				assert.NoError(t, common.DecodeJson(req.Body, &body))
				w.Header().Set("Content-Type", "application/json")
				if calls.Add(1) == 1 {
					assert.Equal(t, 5, body.Cap)
					_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
					return
				}
				assert.Equal(t, 8, body.Cap)
				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
			})
			require.NoError(t, setting.SetModelWindows(`[{"group":"default","models":["window-chat"],"seconds":86400,"output":10},{"group":"default","regex":"^window-","seconds":86400,"output":50}]`))
			assert.Equal(t, 429, postWindowChat(r, `,"n":2,"max_completion_tokens":6`).Code)
			assert.Equal(t, 200, postWindowChat(r, `,"n":2`).Code)
			assert.Equal(t, 200, postWindowChat(r, "").Code)
			assert.Equal(t, 429, postWindowChat(r, `,"max_tokens":1`).Code)
			assert.EqualValues(t, 2, calls.Load())
			var rows []model.ModelWindow
			require.NoError(t, model.DB.Find(&rows).Error)
			require.Len(t, rows, 2)
			for _, row := range rows {
				assert.EqualValues(t, 10, row.Output)
				assert.EqualValues(t, 2, row.Requests)
			}
		})
	}
}

func TestModelWindowFallbackChecksTargetBeforeDispatch(t *testing.T) {
	cfg := operation_setting.GetRelayFallbackSetting()
	old := *cfg
	t.Cleanup(func() { *cfg = old })
	*cfg = operation_setting.RelayFallbackSetting{EnableFallback: true, FallbackChatModels: "window-backup"}
	var backupCalls atomic.Int32
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Model string `json:"model"`
			Cap   int    `json:"max_tokens"`
		}
		assert.NoError(t, common.DecodeJson(req.Body, &body))
		w.Header().Set("Content-Type", "application/json")
		if body.Model == "window-chat" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"model not available"}}`)
			return
		}
		backupCalls.Add(1)
		assert.Equal(t, "window-backup", body.Model)
		assert.Equal(t, 3, body.Cap)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"yes"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`)
	})
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
	require.NoError(t, setting.SetModelWindows(`[{"group":"default","models":["window-backup"],"seconds":86400,"requests":1,"output":3},{"group":"default","regex":"^window-","seconds":86400,"output":15}]`))
	w := postWindowChat(r, "")
	require.Equal(t, 200, w.Code, w.Body.String())
	w = postWindowChat(r, "")
	assert.Equal(t, 429, w.Code, w.Body.String())
	assert.NotEmpty(t, w.Header().Get("Retry-After"))
	assert.EqualValues(t, 1, backupCalls.Load())
	var rows []model.ModelWindow
	require.NoError(t, model.DB.Find(&rows).Error)
	require.Len(t, rows, 2)
	for _, row := range rows {
		assert.EqualValues(t, 1, row.Output)
		assert.EqualValues(t, 1, row.Requests)
	}
}
