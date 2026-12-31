package controller

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Business-rule unit fixtures bypass UserAuth deliberately. Authentication is
// exercised separately below through real issued dashboard credentials.
func setStudioSessionFixture(c *gin.Context, userID int) {
	c.Set("id", userID)
	c.Set("session_id", "business-rule-session")
	c.Set("auth_version", int64(1))
	c.Set("session_version", int64(1))
}

func TestStudioVideoRequiresSessionIdentityBeforeDetachedWork(t *testing.T) {
	for _, worker := range []bool{false, true} {
		t.Run(map[bool]string{false: "public", true: "forged worker"}[worker], func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Set("id", 42)
			c.Set("studio_generation_worker", worker)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewBufferString(`invalid`))
			PlaygroundVideo(c)
			assert.Equal(t, http.StatusUnauthorized, w.Code, w.Body.String())
		})
	}
}

func setupStudioVideoAuth(t *testing.T, handler http.HandlerFunc) (*gin.Engine, *service.AuthBundle) {
	t.Helper()
	oldDB, oldLog := model.DB, model.LOG_DB
	initModelListColumnNames(t)
	model.DB = oldDB
	setupStudioGenerationDB(t)
	model.LOG_DB = model.DB
	oldRedis, oldCache, oldSecret := common.RedisEnabled, common.MemoryCacheEnabled, common.SessionSecret
	common.RedisEnabled, common.MemoryCacheEnabled, common.SessionSecret = false, false, "studio-session-fixture"
	t.Cleanup(func() {
		model.LOG_DB = oldLog
		common.RedisEnabled, common.MemoryCacheEnabled, common.SessionSecret = oldRedis, oldCache, oldSecret
	})
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.UserSession{}, &model.Token{}, &model.Model{}, &model.Channel{}, &model.Ability{}, &model.Task{}, &model.VideoAsset{}, &model.WalletTransferHold{}, &model.WalletHoldEvent{}, &model.UserIPActivity{}, &model.Log{}, &model.UserModelAlias{}, &model.ByogSetting{}, &model.ByogModel{}, &model.NotebookDeployment{}))
	prices, err := common.Marshal(ratio_setting.GetModelPriceCopy())
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"seedance-2.0-fast":0}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(prices))) })
	provider := httptest.NewServer(handler)
	t.Cleanup(provider.Close)
	service.InitHttpClient()
	user := &model.User{Id: 945, Username: "studio-session", AffCode: "studio-owner", Group: "default", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1, Quota: 1000000}
	require.NoError(t, model.DB.Create(user).Error)
	session, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "studio-fixture")
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 945, Name: "studio-provider", Type: constant.ChannelTypeAepi, Key: "provider-fixture", BaseURL: &provider.URL, Group: "default", Status: common.ChannelStatusEnabled, Models: "seedance-2.0-fast"}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{ChannelId: 945, Group: "default", Model: "seedance-2.0-fast", Enabled: true}).Error)
	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup())
	engine.POST("/pg/videos/generations", middleware.UserAuth(), middleware.WalletTransferGuard(), middleware.Distribute(), PlaygroundVideo)
	engine.GET("/api/studio/items", middleware.UserAuth(), GetStudioItems)
	engine.GET("/api/task/self", middleware.UserAuth(), GetUserTask)
	engine.GET("/v1/videos/:task_id/content", middleware.TokenOrUserAuth(), VideoProxy)
	return engine, session
}

func TestStudioVideoDashboardSessionReachesProviderAndOwnsTask(t *testing.T) {
	var calls atomic.Int32
	engine, session := setupStudioVideoAuth(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/jobs", r.URL.Path)
		assert.Equal(t, "Bearer provider-fixture", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"studio-provider-job","status":"queued"}`))
	})
	request := httptest.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewBufferString(`{"model":"seedance-2.0-fast","prompt":"blue"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+session.AccessToken)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, request)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.EqualValues(t, 1, calls.Load())
	var task model.Task
	require.NoError(t, model.DB.First(&task).Error)
	assert.Equal(t, 945, task.UserId)
	assert.Equal(t, "studio-provider-job", task.GetUpstreamTaskID())
	assert.Zero(t, task.PrivateData.TokenId, "dashboard path must not create a reusable API token")
	var tokens int64
	require.NoError(t, model.DB.Model(&model.Token{}).Count(&tokens).Error)
	assert.Zero(t, tokens)
}

func TestStudioVideoAsyncSessionSurvivesDisconnectAndKeepsTaskPrivate(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var calls atomic.Int32
	engine, session := setupStudioVideoAuth(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "Bearer provider-fixture", r.Header.Get("Authorization"))
		close(started)
		<-release
		assert.NoError(t, r.Context().Err(), "dashboard disconnect must not orphan an accepted task")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"studio-async-job","status":"queued"}`))
	})
	defer releaseOnce.Do(func() { close(release) })
	ctx, disconnect := context.WithCancel(context.Background())
	t.Cleanup(disconnect)
	request := httptest.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewBufferString(`{"model":"seedance-2.0-fast","prompt":"blue","metadata":{"studio_async":true,"studio_item_id":"async-private"}}`)).WithContext(ctx)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+session.AccessToken)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, request)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("detached submission did not reach provider")
	}
	disconnect()
	releaseOnce.Do(func() { close(release) })
	require.Eventually(t, func() bool {
		row, err := model.GetStudioItem(945, "async-private")
		return err == nil && row.GenerationState == "submitted"
	}, 5*time.Second, 10*time.Millisecond)
	var task model.Task
	require.NoError(t, model.DB.First(&task).Error)
	assert.Equal(t, 945, task.UserId)
	assert.Equal(t, "studio-async-job", task.GetUpstreamTaskID())
	assert.EqualValues(t, 1, calls.Load())
	require.NoError(t, model.DB.Create(&model.User{Id: 946, Username: "other-studio", AffCode: "studio-other", Group: "default", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1}).Error)
	other, err := service.CreateLoginSession(946, "password", "127.0.0.1", "studio-other")
	require.NoError(t, err)
	for _, tc := range []struct {
		name, token string
		owned       bool
	}{
		{"owner", session.AccessToken, true}, {"other account", other.AccessToken, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, path := range []string{"/api/studio/items?item_id=async-private", "/api/task/self?task_id=" + task.TaskID} {
				get := httptest.NewRequest(http.MethodGet, path, nil)
				get.Header.Set("Authorization", "Bearer "+tc.token)
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, get)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				if tc.owned {
					assert.Contains(t, response.Body.String(), task.TaskID)
				} else {
					assert.NotContains(t, response.Body.String(), task.TaskID)
				}
				assert.NotContains(t, response.Body.String(), "provider-fixture")
			}
			get := httptest.NewRequest(http.MethodGet, "/v1/videos/"+task.TaskID+"/content", nil)
			get.Header.Set("Authorization", "Bearer "+tc.token)
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, get)
			if tc.owned {
				assert.Equal(t, http.StatusBadRequest, response.Code, "owner reaches pending-task check, not auth rejection")
			} else {
				assert.Equal(t, http.StatusNotFound, response.Code)
			}
		})
	}
}

func TestStudioVideoRejectsMissingAndExpiredSessionBeforeProvider(t *testing.T) {
	var calls atomic.Int32
	engine, session := setupStudioVideoAuth(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	pat := "studio-personal-access-fixture"
	require.NoError(t, model.UpdateUserAccessToken(945, pat))
	require.NoError(t, model.DB.Model(&model.UserSession{}).Where("sid = ?", session.Session.SID).Update("expires_at", time.Now().Add(-time.Minute).Unix()).Error)
	for _, token := range []string{"", session.AccessToken} {
		request := httptest.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewBufferString(`{"model":"seedance-2.0-fast","prompt":"blue"}`))
		request.Header.Set("Content-Type", "application/json")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		assert.Equal(t, http.StatusUnauthorized, response.Code, response.Body.String())
	}
	assert.Zero(t, calls.Load())
	var tasks int64
	require.NoError(t, model.DB.Model(&model.Task{}).Count(&tasks).Error)
	assert.Zero(t, tasks)
}

func TestStudioVideoDistinguishesProviderUnauthorizedFromGatewayAuth(t *testing.T) {
	var calls atomic.Int32
	engine, session := setupStudioVideoAuth(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"upstream provider key rejected","type":"invalid_request_error","code":"invalid_api_key"}}`))
	})
	request := httptest.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewBufferString(`{"model":"seedance-2.0-fast","prompt":"blue"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+session.AccessToken)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)

	assert.EqualValues(t, 1, calls.Load(), "an authenticated dashboard request must reach the provider")
	assert.NotContains(t, response.Body.String(), `"error_code":"unauthorized"`)
	assert.Equal(t, http.StatusBadGateway, response.Code)
	assert.Contains(t, response.Body.String(), "upstream authentication rejected (HTTP 401)")
}

func TestStudioVideoDashboardPATReachesProvider(t *testing.T) {
	var calls atomic.Int32
	engine, _ := setupStudioVideoAuth(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("{\"id\":\"pat-job\",\"status\":\"queued\"}"))
	})
	pat := "studio-personal-access-fixture"
	require.NoError(t, model.UpdateUserAccessToken(945, pat))
	request := httptest.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewBufferString("{\"model\":\"seedance-2.0-fast\",\"prompt\":\"blue\"}"))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+pat)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.EqualValues(t, 1, calls.Load())
}
