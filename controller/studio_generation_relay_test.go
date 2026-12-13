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

func TestStudioGenerationRealImageRelaySurvivesDisconnectAndDuplicateAcknowledgement(t *testing.T) {
	previousDB := model.DB
	initModelListColumnNames(t)
	model.DB = previousDB
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}, &model.UserIPActivity{}, &model.Log{}))
	oldLogDB := model.LOG_DB
	model.LOG_DB = model.DB
	oldRedis, oldCache := common.RedisEnabled, common.MemoryCacheEnabled
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	t.Cleanup(func() { model.LOG_DB = oldLogDB; common.RedisEnabled, common.MemoryCacheEnabled = oldRedis, oldCache })
	prices, err := common.Marshal(ratio_setting.GetModelPriceCopy())
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"studio-fixture-image":0}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(prices))) })

	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/images/generations", r.URL.Path)
		close(started)
		<-release
		assert.NoError(t, r.Context().Err(), "dashboard disconnect must not cancel accepted work")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"created":1,"data":[{"url":"https://cdn.example/result.png"}]}`))
	}))
	t.Cleanup(provider.Close)
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	service.InitHttpClient()
	require.NoError(t, model.DB.Create(&model.User{Id: 942, Username: "studio-fixture", Group: "default", Status: common.UserStatusEnabled}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 942, Name: "studio-fixture", Key: "fixture-key", BaseURL: &provider.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "studio-fixture-image", Group: "default"}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "studio-fixture-image", ChannelId: 942, Enabled: true}).Error)
	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup(), func(c *gin.Context) {
		c.Set("id", 942)
		c.Set("group", "default")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		c.Next()
	}, middleware.Distribute())
	engine.POST("/pg/images/generations", PlaygroundImages)
	body := []byte(`{"model":"studio-fixture-image","prompt":"sunset","n":1,"metadata":{"studio_async":true,"studio_item_id":"image-a"}}`)
	ctx, disconnect := context.WithCancel(context.Background())
	t.Cleanup(disconnect)
	request := httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(body)).WithContext(ctx)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	row, err := model.GetStudioItem(942, "image-a")
	require.NoError(t, err)
	assert.Equal(t, "running", row.GenerationState)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		row, _ := model.GetStudioItem(942, "image-a")
		t.Fatalf("real image relay never reached provider: %s", row.Payload)
	}
	disconnect()
	duplicate := httptest.NewRecorder()
	retry := httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(body))
	retry.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(duplicate, retry)
	require.Equal(t, http.StatusAccepted, duplicate.Code)
	releaseOnce.Do(func() { close(release) })
	require.Eventually(t, func() bool {
		row, err := model.GetStudioItem(942, "image-a")
		return err == nil && row.GenerationState == "ready"
	}, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, int32(1), calls.Load(), "accepted item must have exactly one provider submission")
	row, err = model.GetStudioItem(942, "image-a")
	require.NoError(t, err)
	assert.Contains(t, row.Payload, "https://cdn.example/result.png")
}
