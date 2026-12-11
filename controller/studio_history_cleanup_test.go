package controller

import (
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
)

func TestStudioDeleteCleansUnsharedInputsAndResultButKeepsSharedEditSource(t *testing.T) {
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.VideoAsset{}))
	previousRoot := studioReferenceRoot
	studioReferenceRoot = t.TempDir()
	t.Cleanup(func() { studioReferenceRoot = previousRoot })
	names := []string{"studio-ref-start.png", "studio-ref-end.png", "studio-ref-audio.wav", "studio-ref-video.mp4", "studio-ref-original.png", "result.mp4", "unrelated.mp4"}
	require.NoError(t, os.MkdirAll(filepath.Join(studioReferenceRoot, "42"), 0755))
	for _, name := range names {
		require.NoError(t, os.WriteFile(filepath.Join(studioReferenceRoot, "42", name), []byte("fixture"), 0644))
	}
	asset := model.VideoAsset{UserId: 42, TaskId: "task", FileName: "result.mp4", Size: 7}
	require.NoError(t, model.DB.Create(&asset).Error)
	payload := `{"id":"original","urls":["/uploads/videos/42/result.mp4"],"details":{"startFrame":"/uploads/videos/42/studio-ref-start.png","endFrame":"/uploads/videos/42/studio-ref-end.png","referenceAudios":["/uploads/videos/42/studio-ref-audio.wav"],"referenceVideos":["/uploads/videos/42/studio-ref-video.mp4"]},"inputs":{"details":{"referenceImages":["/uploads/videos/42/studio-ref-original.png"]}}}`
	require.NoError(t, model.UpsertStudioItem(42, "original", payload, 100))
	require.NoError(t, model.UpsertStudioItem(42, "edit", `{"id":"edit","inputs":{"details":{"sourceMedia":{"url":"/uploads/videos/42/result.mp4"}}}}`, 101))
	for _, id := range []string{"original", "edit"} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Set("id", 42)
		c.Params = gin.Params{{Key: "id", Value: id}}
		c.Request = httptest.NewRequest(http.MethodDelete, "/api/studio/items/"+id, nil)
		DeleteStudioItem(c)
		require.Equal(t, http.StatusOK, recorder.Code)
		require.NoError(t, model.DB.First(&asset, asset.ID).Error)
		if id == "original" {
			_, err := os.Stat(filepath.Join(studioReferenceRoot, "42", "result.mp4"))
			require.NoError(t, err)
			assert.False(t, asset.Deleted)
			for _, name := range names[:5] {
				_, err := os.Stat(filepath.Join(studioReferenceRoot, "42", name))
				assert.True(t, os.IsNotExist(err), name)
			}
		} else {
			_, err := os.Stat(filepath.Join(studioReferenceRoot, "42", "result.mp4"))
			assert.True(t, os.IsNotExist(err))
			assert.True(t, asset.Deleted)
		}
	}
	_, err := os.Stat(filepath.Join(studioReferenceRoot, "42", "unrelated.mp4"))
	assert.NoError(t, err)
}

func TestStudioDeleteCannotRemoveAnotherUsersAssets(t *testing.T) {
	setupStudioGenerationDB(t)
	require.NoError(t, model.UpsertStudioItem(42, "private", `{"id":"private"}`, 100))
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 43)
	c.Params = gin.Params{{Key: "id", Value: "private"}}
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/studio/items/private", nil)
	DeleteStudioItem(c)
	_, err := model.GetStudioItem(42, "private")
	assert.NoError(t, err)
}

func TestStudioAcknowledgementPersistsOriginalInputsAndModalityBoundaries(t *testing.T) {
	setupStudioGenerationDB(t)
	body := []byte(`{"model":"editor","prompt":"lake","duration":5,"image_url":"/uploads/videos/42/input.mp4","metadata":{"studio_async":true,"studio_item_id":"saved","operation":"edit","audio":false,"seed":0,"start_frame":"/start.png","end_frame":"/end.png","reference_images":["/image.png","/audio.wav","/video.mp4"],"reference_image_count":1,"reference_audio_count":1,"reference_video_count":1}}`)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("id", 42)
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", nil)
	done := make(chan struct{})
	require.True(t, acknowledgeStudioGeneration(c, body, "video", func(worker *gin.Context) {
		defer close(done)
		worker.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "test failure"}})
	}))
	<-done
	require.Eventually(t, func() bool {
		row, err := model.GetStudioItem(42, "saved")
		return err == nil && row.GenerationState == "error"
	}, 5*time.Second, 10*time.Millisecond)
	row, err := model.GetStudioItem(42, "saved")
	require.NoError(t, err)
	var payload map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(row.Payload, &payload))
	inputs := payload["inputs"].(map[string]interface{})
	details := inputs["details"].(map[string]interface{})
	assert.Equal(t, []interface{}{"/image.png"}, details["referenceImages"])
	assert.Equal(t, []interface{}{"/audio.wav"}, details["referenceAudios"])
	assert.Equal(t, []interface{}{"/video.mp4"}, details["referenceVideos"])
	assert.Equal(t, false, details["audioEnabled"])
	assert.Equal(t, float64(0), details["seed"])
	assert.Equal(t, "video", details["sourceMedia"].(map[string]interface{})["type"])
	require.NoError(t, model.UpsertStudioItem(42, "saved", `{"id":"saved","inputs":{"prompt":"stale"}}`, 200))
	row, err = model.GetStudioItem(42, "saved")
	require.NoError(t, err)
	require.NoError(t, common.UnmarshalJsonStr(row.Payload, &payload))
	assert.Equal(t, "lake", payload["inputs"].(map[string]interface{})["prompt"])
}
