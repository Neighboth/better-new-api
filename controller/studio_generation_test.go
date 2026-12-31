package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupStudioGenerationDB(t *testing.T) {
	t.Helper()
	oldDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.StudioItem{}))
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close() })
}

func TestStudioGenerationAcknowledgesBeforeWorkAndSurvivesDisconnect(t *testing.T) {
	setupStudioGenerationDB(t)

	requestBody := []byte(`{"model":"image-model","prompt":"sunset","n":1,"aspect_ratio":"9:16","metadata":{"studio_item_id":"image-a","studio_async":true}}`)
	requestContext, disconnect := context.WithCancel(context.Background())
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(requestBody)).WithContext(requestContext)
	c.Set("id", 42)
	started := make(chan struct{})
	continueWork := make(chan struct{})
	finished := make(chan struct{})
	acknowledgeStudioGeneration(c, requestBody, "image", func(worker *gin.Context) {
		defer close(finished)
		close(started)
		<-continueWork
		assert.NoError(t, worker.Request.Context().Err())
		worker.JSON(http.StatusOK, gin.H{"data": []gin.H{{"url": "https://cdn.example/image.png"}}})
	})
	require.Equal(t, http.StatusAccepted, response.Code)
	<-started
	disconnect()
	item, err := model.GetStudioItem(42, "image-a")
	require.NoError(t, err)
	assert.Contains(t, item.Payload, `"status":"pending"`)
	var accepted struct {
		Settings map[string]interface{} `json:"settings"`
		Inputs   struct {
			Settings map[string]interface{} `json:"settings"`
		} `json:"inputs"`
	}
	require.NoError(t, common.UnmarshalJsonStr(item.Payload, &accepted))
	assert.Equal(t, "9:16", accepted.Settings["ratio"])
	assert.Equal(t, "9:16", accepted.Inputs.Settings["ratio"])
	close(continueWork)
	<-finished
	// Wait for the durable completion, not a wall-clock delay.
	require.Eventually(t, func() bool {
		row, err := model.GetStudioItem(42, "image-a")
		return err == nil && row.GenerationState == "ready"
	}, 5*time.Second, 10*time.Millisecond)
	item, err = model.GetStudioItem(42, "image-a")
	require.NoError(t, err)
	assert.Contains(t, item.Payload, "https://cdn.example/image.png")
	// A delayed browser sync must not resurrect a finished job as pending.
	require.NoError(t, model.UpsertStudioItem(42, "image-a", `{"id":"image-a","status":"pending","urls":[]}`, 10))
	item, err = model.GetStudioItem(42, "image-a")
	require.NoError(t, err)
	var payload map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(item.Payload, &payload))
	assert.Equal(t, "ready", payload["status"])
	assert.Equal(t, []interface{}{"https://cdn.example/image.png"}, payload["urls"])
	duplicate := httptest.NewRecorder()
	retry, _ := gin.CreateTestContext(duplicate)
	retry.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(requestBody))
	retry.Set("id", 42)
	acknowledgeStudioGeneration(retry, requestBody, "image", func(*gin.Context) { t.Error("duplicate must not run billable work") })
	assert.Equal(t, http.StatusAccepted, duplicate.Code)
}

func TestStudioGenerationPersistsVideoTaskAndProviderFailures(t *testing.T) {
	for _, tc := range []struct {
		name, mode, expectedState string
		status                    int
		message, taskID           string
	}{
		{"video accepted", "video", "submitted", http.StatusAccepted, "", "public-video-1"},
		{"optimizer failed", "image", "error", http.StatusBadRequest, "Prompt optimizer is not configured", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupStudioGenerationDB(t)
			body := []byte(`{"model":"model-a","prompt":"sunset","metadata":{"studio_item_id":"item-a","studio_async":true}}`)
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewReader(body))
			c.Set("id", 42)
			acknowledgeStudioGeneration(c, body, tc.mode, func(worker *gin.Context) {
				worker.Set("studio_public_task_id", tc.taskID)
				worker.JSON(tc.status, gin.H{"error": gin.H{"message": tc.message}})
			})
			require.Equal(t, http.StatusAccepted, response.Code)
			require.Eventually(t, func() bool {
				row, err := model.GetStudioItem(42, "item-a")
				return err == nil && row.GenerationState == tc.expectedState
			}, 5*time.Second, 10*time.Millisecond)
			row, err := model.GetStudioItem(42, "item-a")
			require.NoError(t, err)
			var payload map[string]interface{}
			require.NoError(t, common.UnmarshalJsonStr(row.Payload, &payload))
			if tc.taskID != "" {
				assert.Equal(t, tc.taskID, payload["taskId"])
			} else {
				assert.Equal(t, tc.message, payload["error"])
			}
			_, err = model.GetStudioItem(43, "item-a")
			assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
		})
	}
}

func TestStudioGenerationRejectsEmbeddedReferenceBytesBeforeWork(t *testing.T) {
	setupStudioGenerationDB(t)
	body := []byte(`{"prompt":"sunset","metadata":{"studio_item_id":"item-a","studio_async":true,"reference_images":["data:image/png;base64,AAAA"]}}`)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(body))
	c.Set("id", 42)
	acknowledgeStudioGeneration(c, body, "image", func(*gin.Context) { t.Error("invalid references must not reach work") })
	assert.Equal(t, http.StatusBadRequest, response.Code)
	items, err := model.ListStudioItems(42, 10)
	require.NoError(t, err)
	assert.Empty(t, items)
}

func TestStudioGenerationStoresBase64ImageAsURL(t *testing.T) {
	setupStudioGenerationDB(t)
	oldRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = oldRoot })
	image := []byte("\x89PNG\r\n\x1a\nsynthetic image")
	body := []byte(`{"prompt":"sunset","metadata":{"studio_item_id":"item-a","studio_async":true}}`)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(body))
	c.Set("id", 42)
	acknowledgeStudioGeneration(c, body, "image", func(worker *gin.Context) {
		worker.JSON(http.StatusOK, gin.H{"data": []gin.H{{"b64_json": base64.StdEncoding.EncodeToString(image)}}})
	})
	require.Eventually(t, func() bool {
		row, err := model.GetStudioItem(42, "item-a")
		return err == nil && row.GenerationState == "ready"
	}, 5*time.Second, 10*time.Millisecond)
	row, err := model.GetStudioItem(42, "item-a")
	require.NoError(t, err)
	assert.NotContains(t, row.Payload, "b64_json")
	assert.NotContains(t, row.Payload, "data:image")
	files, err := os.ReadDir(filepath.Join(studioReferenceRoot, "42"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	saved, err := os.ReadFile(filepath.Join(studioReferenceRoot, "42", files[0].Name()))
	require.NoError(t, err)
	assert.Equal(t, image, saved)
}

func TestStudioGenerationExpiresInterruptedWorkWithoutReplayOrResurrection(t *testing.T) {
	setupStudioGenerationDB(t)
	initial := map[string]interface{}{"id": "item-a", "mode": "image", "status": "pending", "prompt": "sunset", "settings": map[string]interface{}{}, "urls": []string{}, "createdAt": 1000}
	claimed, err := model.BeginStudioGeneration(42, "item-a", initial, 1, 2)
	require.NoError(t, err)
	require.True(t, claimed)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/studio/items?item_id=item-a", nil)
	c.Set("id", 42)
	GetStudioItems(c)
	assert.Contains(t, response.Body.String(), `"status":"error"`)
	claimed, err = model.BeginStudioGeneration(42, "item-a", initial, 10, 20)
	require.NoError(t, err)
	assert.False(t, claimed, "an ambiguous upstream submission must never be replayed")
	require.NoError(t, model.DeleteStudioItem(42, "item-a"))
	require.NoError(t, model.UpdateStudioGeneration(42, "item-a", "ready", map[string]interface{}{"status": "ready"}, 30))
	_, err = model.GetStudioItem(42, "item-a")
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestStudioGenerationHandlersAcknowledgeBeforeOptimizerFailure(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		handler    gin.HandlerFunc
	}{
		{"image", "/pg/images/generations", PlaygroundImages},
		{"video", "/pg/videos/generations", PlaygroundVideo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupStudioGenerationDB(t)
			settings := operation_setting.GetPlaygroundSetting()
			previous := settings.PromptOptimizerModel
			settings.PromptOptimizerModel = ""
			t.Cleanup(func() { settings.PromptOptimizerModel = previous })
			body := []byte(`{"model":"test-model","prompt":"sunset","metadata":{"studio_async":true,"studio_optimize":true,"studio_item_id":"item-a"}}`)
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set("id", 42)
			c.Set("group", "default")
			setStudioSessionFixture(c, 42)
			tc.handler(c)
			require.Equal(t, http.StatusAccepted, response.Code)
			require.Eventually(t, func() bool {
				row, err := model.GetStudioItem(42, "item-a")
				return err == nil && row.GenerationState == "error"
			}, 5*time.Second, 10*time.Millisecond)
			row, err := model.GetStudioItem(42, "item-a")
			require.NoError(t, err)
			assert.Contains(t, row.Payload, "Prompt optimizer is not configured")
		})
	}
}

func TestStudioGenerationClaimAndLateSyncCannotReplaceAuthoritativeInputsOrOptimizerFacts(t *testing.T) {
	setupStudioGenerationDB(t)
	require.NoError(t, model.UpsertStudioItem(42, "item-a", `{"id":"item-a","mode":"video","prompt":"stale","settings":{"model":"wrong"},"details":{"referenceImages":["https://stale.example/ref.png"]}}`, 1))
	initial := map[string]interface{}{
		"id": "item-a", "mode": "image", "prompt": "sunset", "createdAt": 2000,
		"settings": map[string]interface{}{"model": "chosen-model", "count": 1},
		"details":  map[string]interface{}{"referenceImages": []string{"/uploads/videos/42/original.png"}},
		"inputs":   map[string]interface{}{"prompt": "sunset"},
	}
	claimed, err := model.BeginStudioGeneration(42, "item-a", initial, 2, 600)
	require.NoError(t, err)
	require.True(t, claimed)
	row, err := model.GetStudioItem(42, "item-a")
	require.NoError(t, err)
	var accepted map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(row.Payload, &accepted))
	assert.Equal(t, "image", accepted["mode"])
	assert.Equal(t, "sunset", accepted["prompt"])
	assert.Equal(t, "chosen-model", accepted["settings"].(map[string]interface{})["model"])
	require.NoError(t, model.OverlayStudioItem(42, "item-a", model.StudioItemOverlay{ExistingOnly: true, OptimizedPrompt: "optimized", References: []string{"/uploads/videos/42/normalized.png"}}, 3))
	require.NoError(t, model.UpdateStudioGeneration(42, "item-a", "ready", map[string]interface{}{"status": "ready", "urls": []string{"https://cdn.example/result.png"}}, 4))
	before, err := model.GetStudioItem(42, "item-a")
	require.NoError(t, err)
	require.NoError(t, model.UpsertStudioItem(42, "item-a", `{"id":"item-a","mode":"video","prompt":"stale","status":"pending","urls":[],"settings":{"model":"wrong"},"details":{"referenceImages":[]},"localOnly":true}`, 5))
	after, err := model.GetStudioItem(42, "item-a")
	require.NoError(t, err)
	assert.JSONEq(t, before.Payload, after.Payload, "browser synchronization cannot change an acknowledged generation or its derived references")
}

func TestStudioGenerationRejectsVolatileMediaAliasesBeforePersistence(t *testing.T) {
	for _, field := range []string{"image", "images", "input_reference", "source", "input_video", "video_url", "startFrame"} {
		t.Run(field, func(t *testing.T) {
			setupStudioGenerationDB(t)
			metadata := map[string]interface{}{"studio_item_id": "item-a", "studio_async": true}
			request := map[string]interface{}{"prompt": "data: is legitimate prompt text", "metadata": metadata}
			value := interface{}("data:image/png;base64,AAAA")
			if field == "images" {
				value = []string{"blob:https://site.example/temporary"}
			}
			if field == "startFrame" {
				metadata[field] = value
			} else {
				request[field] = value
			}
			body, err := common.Marshal(request)
			require.NoError(t, err)
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(body))
			c.Set("id", 42)
			finished := make(chan struct{})
			require.True(t, acknowledgeStudioGeneration(c, body, "image", func(worker *gin.Context) {
				defer close(finished)
				worker.JSON(http.StatusBadRequest, gin.H{"message": "unexpected volatile media"})
			}))
			if response.Code == http.StatusAccepted {
				<-finished
				require.Eventually(t, func() bool {
					row, err := model.GetStudioItem(42, "item-a")
					return err == nil && row.GenerationState == "error"
				}, 5*time.Second, 10*time.Millisecond)
			}
			assert.Equal(t, http.StatusBadRequest, response.Code)
			items, err := model.ListStudioItems(42, 10)
			require.NoError(t, err)
			assert.Empty(t, items, "volatile bytes/URLs must not enter durable history")
		})
	}
}

func TestStudioGenerationDoesNotAcknowledgeOrStartWorkWhenPersistenceFails(t *testing.T) {
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.Migrator().DropTable(&model.StudioItem{}))
	body := []byte(`{"prompt":"sunset","metadata":{"studio_item_id":"item-a","studio_async":true}}`)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", bytes.NewReader(body))
	c.Set("id", 42)
	require.True(t, acknowledgeStudioGeneration(c, body, "image", func(*gin.Context) { t.Error("unpersisted work must not run") }))
	assert.Equal(t, http.StatusInternalServerError, response.Code)
	assert.NotContains(t, response.Body.String(), `"success":true`)
}
