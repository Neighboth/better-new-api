package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGetStudioItemsReconcilesPendingVideoWithCompletedTaskAndAsset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	origDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.StudioItem{}, &model.Task{}, &model.VideoAsset{}))
	model.DB = db
	defer func() { model.DB = origDB }()

	now := time.Now().Unix()
	// Studio item stuck at pending 1%
	pendingPayload := `{"id":"item-stuck-1","mode":"video","status":"pending","progress":"1%","taskId":"task-done-1","prompt":"sunset","urls":[],"createdAt":` + jsonNumber(now*1000) + `}`
	require.NoError(t, model.UpsertStudioItem(42, "item-stuck-1", pendingPayload, now))

	// Task completed in DB and stored in video_assets
	task := &model.Task{
		TaskID:    "task-done-1",
		UserId:    42,
		Status:    model.TaskStatusSuccess,
		Progress:  "100%",
		CreatedAt: now,
		PrivateData: model.TaskPrivateData{
			UpstreamTaskID: "up-done-1",
			ResultURL:      "/uploads/videos/42/completed.mp4",
		},
	}
	require.NoError(t, db.Create(task).Error)
	require.NoError(t, db.Create(&model.VideoAsset{
		UserId:    42,
		TaskId:    "up-done-1",
		FileName:  "completed.mp4",
		Size:      1024,
		Kind:      "video",
		CreatedAt: now,
		ExpiresAt: now + 86400,
	}).Error)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/studio/items", nil)
	GetStudioItems(c)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Items []struct {
				ItemID  string         `json:"item_id"`
				Payload map[string]any `json:"payload"`
			} `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	require.Len(t, resp.Data.Items, 1)
	assert.Equal(t, "ready", resp.Data.Items[0].Payload["status"], "pending studio item must reconcile to ready when task/asset succeeded")
	urls, _ := resp.Data.Items[0].Payload["urls"].([]any)
	require.NotEmpty(t, urls)
	assert.Equal(t, "/uploads/videos/42/completed.mp4", urls[0])
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestSyncUploadsDirDoesNotCopyBlobsIntoDB(t *testing.T) {
	origDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.ManagedFile{}))
	model.DB = db
	defer func() { model.DB = origDB }()

	tmpDir := t.TempDir()
	sampleFile := filepath.Join(tmpDir, "demo.mp4")
	require.NoError(t, os.WriteFile(sampleFile, []byte("big-video-bytes-should-not-go-to-db"), 0o644))

	syncDiskDirToDB(tmpDir, "uploads")

	var rec model.ManagedFile
	require.NoError(t, db.Where("path = ?", "uploads/demo.mp4").First(&rec).Error)
	assert.Empty(t, rec.Content, "uploads/ files must stay on disk and never be duplicated into managed_files.content BLOBs")
	assert.Equal(t, int64(len("big-video-bytes-should-not-go-to-db")), rec.Size)
}
