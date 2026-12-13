package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestStudioRecreateReplacesOnlyAfterSuccessAndProtectsSharedInputs(t *testing.T) {
	for _, succeeds := range []bool{true, false} {
		name := "failure preserves original"
		if succeeds {
			name = "success removes old result"
		}
		t.Run(name, func(t *testing.T) {
			setupStudioGenerationDB(t)
			previousRoot := studioReferenceRoot
			studioReferenceRoot = t.TempDir()
			t.Cleanup(func() { studioReferenceRoot = previousRoot })
			dir := filepath.Join(studioReferenceRoot, "42")
			require.NoError(t, os.MkdirAll(dir, 0755))
			for _, name := range []string{"studio-image-old.png", "studio-ref-shared.png", "unrelated.txt"} {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0644))
			}
			original := `{"id":"old","mode":"image","prompt":"lake","status":"ready","urls":["/uploads/videos/42/studio-image-old.png"],"details":{"referenceImages":["/uploads/videos/42/studio-ref-shared.png"]}}`
			require.NoError(t, model.UpsertStudioItem(42, "old", original, 1))
			body := []byte(`{"model":"image-model","prompt":"lake","metadata":{"studio_async":true,"studio_item_id":"new","studio_replaces_item_id":"old","reference_images":["/uploads/videos/42/studio-ref-shared.png"]}}`)
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(body))
			proceed := make(chan struct{})
			require.True(t, acknowledgeStudioGeneration(c, body, "image", func(worker *gin.Context) {
				<-proceed
				if succeeds {
					worker.JSON(http.StatusOK, gin.H{"data": []gin.H{{"url": "https://cdn.example/new.png"}}})
				} else {
					worker.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "provider refused"}})
				}
			}))
			require.Equal(t, http.StatusAccepted, response.Code)
			_, err := model.GetStudioItem(42, "old")
			require.NoError(t, err, "acknowledgement must not destroy the only successful result")
			close(proceed)
			state := "error"
			if succeeds {
				state = "ready"
			}
			require.Eventually(t, func() bool {
				row, err := model.GetStudioItem(42, "new")
				if err != nil || row.GenerationState != state {
					return false
				}
				if succeeds {
					_, err = os.Stat(filepath.Join(dir, "studio-image-old.png"))
					return os.IsNotExist(err)
				}
				return true
			}, 5*time.Second, 10*time.Millisecond)
			_, err = model.GetStudioItem(42, "old")
			if succeeds {
				assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
				require.NoError(t, model.UpsertStudioItem(42, "old", original, 9))
				_, err = model.GetStudioItem(42, "old")
				assert.ErrorIs(t, err, gorm.ErrRecordNotFound, "late history sync cannot resurrect a replaced result")
			} else {
				assert.NoError(t, err)
				_, err = os.Stat(filepath.Join(dir, "studio-image-old.png"))
				assert.NoError(t, err)
			}
			for _, name := range []string{"studio-ref-shared.png", "unrelated.txt"} {
				_, err = os.Stat(filepath.Join(dir, name))
				assert.NoError(t, err, name)
			}
		})
	}
}

func TestStudioRecreateCannotReplaceAnotherAccountOrPendingItem(t *testing.T) {
	for _, tc := range []struct {
		name   string
		owner  int
		status string
	}{
		{"another account", 43, "ready"}, {"pending", 42, "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupStudioGenerationDB(t)
			payload, err := common.Marshal(map[string]interface{}{"id": "old", "mode": "image", "status": tc.status})
			require.NoError(t, err)
			require.NoError(t, model.UpsertStudioItem(tc.owner, "old", string(payload), 1))
			body := []byte(`{"prompt":"lake","metadata":{"studio_async":true,"studio_item_id":"new","studio_replaces_item_id":"old"}}`)
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(body))
			acknowledgeStudioGeneration(c, body, "image", func(*gin.Context) { t.Error("invalid replacement must not start work") })
			assert.Equal(t, http.StatusBadRequest, response.Code)
			_, err = model.GetStudioItem(tc.owner, "old")
			assert.NoError(t, err)
			_, err = model.GetStudioItem(42, "new")
			assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
		})
	}
}

func TestStudioRecreateVideoSurvivesRemountAndReplacesOnTaskCompletion(t *testing.T) {
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}, &model.VideoAsset{}))
	previousRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = previousRoot })
	dir := filepath.Join(studioReferenceRoot, "42")
	require.NoError(t, os.MkdirAll(dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "old.mp4"), []byte("old video"), 0644))
	asset := model.VideoAsset{UserId: 42, TaskId: "old-task", FileName: "old.mp4", Size: 9}
	require.NoError(t, model.DB.Create(&asset).Error)
	require.NoError(t, model.UpsertStudioItem(42, "old", `{"id":"old","mode":"video","status":"ready","urls":["/uploads/videos/42/old.mp4"]}`, 1))
	initial := map[string]interface{}{"id": "new", "mode": "video", "status": "pending", "taskId": "new-task", "replacesItemId": "old"}
	claimed, err := model.BeginStudioGeneration(42, "new", initial, 10, time.Now().Add(time.Hour).Unix())
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, model.UpdateStudioGeneration(42, "new", "submitted", map[string]interface{}{"taskId": "new-task"}, 11))
	_, err = model.GetStudioItem(42, "old")
	require.NoError(t, err, "task submission alone cannot discard the old result")
	require.NoError(t, model.DB.Create(&model.Task{UserId: 42, TaskID: "new-task", Status: model.TaskStatusSuccess}).Error)
	require.NoError(t, model.DB.Create(&model.VideoAsset{UserId: 42, TaskId: "new-task", FileName: "new.mp4"}).Error)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/studio/items", nil)
	GetStudioItems(c)
	var result struct {
		Data struct {
			Items []struct {
				ItemID  string `json:"item_id"`
				Payload struct {
					URLs []string `json:"urls"`
				} `json:"payload"`
			} `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
	require.Len(t, result.Data.Items, 1)
	assert.Equal(t, "new", result.Data.Items[0].ItemID)
	assert.Equal(t, []string{"/uploads/videos/42/new.mp4"}, result.Data.Items[0].Payload.URLs)
	_, err = os.Stat(filepath.Join(dir, "old.mp4"))
	assert.True(t, os.IsNotExist(err))
	require.NoError(t, model.DB.First(&asset, asset.ID).Error)
	assert.True(t, asset.Deleted)
	_, err = model.GetStudioItem(42, "old")
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
