package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioVideoFullStorageStopsBeforeOptimizer(t *testing.T) {
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.VideoAsset{}))
	require.NoError(t, model.DB.Create(&model.User{Id: 42, Username: "studio", Role: common.RoleCommonUser}).Error)
	require.NoError(t, model.DB.Create(&model.VideoAsset{UserId: 42, TaskId: "old", FileName: "old.mp4", Size: service.VideoMaxQuotaBytes(), ExpiresAt: time.Now().Unix() + 3600}).Error)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 42)
	setStudioSessionFixture(c, 42)
	c.Set("studio_generation_worker", true)
	c.Set("group", "default")
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", strings.NewReader(`{"model":"seedance-2.0-fast","prompt":"lake","metadata":{"studio_optimize":true}}`))
	PlaygroundVideo(c)
	assert.Equal(t, http.StatusForbidden, response.Code)
	assert.Contains(t, response.Body.String(), "Video storage quota is full")
}

func TestStudioHistoryRetainsStorageFailureAndTaskIdentity(t *testing.T) {
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}, &model.VideoAsset{}))
	now := time.Now().Unix()
	require.NoError(t, model.UpsertStudioItem(42, "storage-failed", `{"id":"storage-failed","mode":"video","status":"pending","taskId":"public-video","urls":["https://media.example/expired"]}`, now))
	reason := (&service.VideoStorageError{Stage: "disk"}).Error()
	require.NoError(t, model.DB.Create(&model.Task{UserId: 42, TaskID: "public-video", Status: model.TaskStatusFailure, FailReason: reason}).Error)
	require.NoError(t, model.DB.Create(&model.VideoAsset{UserId: 42, TaskId: "public-video", FileName: "uncommitted.mp4", ExpiresAt: now + 3600}).Error)

	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/studio/items?item_id=storage-failed", nil)
	GetStudioItems(c)

	require.Equal(t, http.StatusOK, response.Code)
	item, err := model.GetStudioItem(42, "storage-failed")
	require.NoError(t, err)
	var payload map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(item.Payload, &payload))
	assert.Equal(t, "error", payload["status"])
	assert.Equal(t, "public-video", payload["taskId"])
	assert.Equal(t, reason, payload["error"])
	assert.Empty(t, payload["urls"])
	assert.Contains(t, response.Body.String(), "disk space")
}
