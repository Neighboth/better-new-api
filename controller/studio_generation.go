package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const studioGenerationTimeout = 10 * time.Minute

// Bound detached work rather than creating an unbounded goroutine per request.
var studioGenerationSlots = make(chan struct{}, 32)

// acknowledgeStudioGeneration handles only explicitly asynchronous Studio calls.
// The normal playground API retains its synchronous response contract.
func acknowledgeStudioGeneration(c *gin.Context, body []byte, mode string, run gin.HandlerFunc) bool {
	if c.GetBool("studio_generation_worker") {
		return false
	}
	var request struct {
		Model    string                 `json:"model"`
		Prompt   string                 `json:"prompt"`
		Metadata map[string]interface{} `json:"metadata"`
	}
	if common.Unmarshal(body, &request) != nil || !metadataStudioFlag(request.Metadata, "studio_async") {
		return false
	}
	userID := c.GetInt("id")
	itemID := metadataStringValue(request.Metadata, "studio_item_id")
	if userID <= 0 || itemID == "" || len(itemID) > 64 || len(body) > studioPayloadCap {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "invalid asynchronous Studio request"}})
		return true
	}
	if row, err := model.GetStudioItem(userID, itemID); err == nil && row.GenerationState != "" {
		c.JSON(http.StatusAccepted, gin.H{"success": true, "studio_item_id": itemID})
		return true
	}
	select {
	case studioGenerationSlots <- struct{}{}:
	default:
		c.Header("Retry-After", "5")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{"message": "Studio generation capacity is busy; try again shortly"}})
		return true
	}
	var raw map[string]interface{}
	_ = common.Unmarshal(body, &raw)
	// Inspect only media fields: the prompt may legitimately mention "data:".
	for _, values := range []map[string]interface{}{raw, request.Metadata} {
		for _, key := range []string{"image", "images", "input_reference", "image_url", "source", "input_video", "video_url", "startFrame", "endFrame", "start_frame", "end_frame", "reference_images", "reference_audios", "reference_videos"} {
			refs := []interface{}{values[key]}
			if list, ok := values[key].([]interface{}); ok {
				refs = list
			}
			for _, ref := range refs {
				text, _ := ref.(string)
				text = strings.ToLower(strings.TrimSpace(text))
				if strings.HasPrefix(text, "data:") || strings.HasPrefix(text, "blob:") {
					<-studioGenerationSlots
					c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "upload Studio references before generating"}})
					return true
				}
			}
		}
	}
	settings := map[string]interface{}{"model": request.Model}
	for _, key := range []string{"size", "quality", "duration", "ratio", "group"} {
		if value, ok := raw[key]; ok {
			settings[key] = value
		}
	}
	if mode == "image" {
		if value, ok := raw["aspect_ratio"]; ok {
			settings["ratio"] = value
		}
	}
	if value, ok := raw["n"]; ok {
		settings["count"] = value
	}
	details := map[string]interface{}{}
	for key, target := range map[string]string{"start_frame": "startFrame", "end_frame": "endFrame", "reference_images": "referenceImages", "reference_audios": "referenceAudios", "reference_videos": "referenceVideos", "negative_prompt": "negativePrompt"} {
		if value, ok := request.Metadata[key]; ok {
			details[target] = value
		} else if value, ok := raw[key]; ok {
			details[target] = value
		}
	}
	// Video submits a combined reference list; preserve modalities in saved inputs.
	if mode == "video" {
		refs := metadataReferenceImages(request.Metadata)
		if _, supplied := request.Metadata["reference_images"]; !supplied {
			refs = metadataReferenceImages(raw)
		}
		imageCount, audioCount, videoCount := referenceCounts(request.Metadata, refs)
		if imageCount >= 0 && imageCount <= len(refs) && audioCount >= 0 && audioCount <= len(refs)-imageCount && videoCount == len(refs)-imageCount-audioCount {
			details["referenceImages"] = refs[:imageCount]
			details["referenceAudios"] = refs[imageCount : imageCount+audioCount]
			details["referenceVideos"] = refs[imageCount+audioCount:]
		}
	}
	for key, target := range map[string]string{"audio": "audioEnabled", "optimizer_model": "optimizerModel", "engine": "engine", "seed": "seed"} {
		if value, ok := request.Metadata[key]; ok {
			details[target] = value
		}
	}
	if source, ok := raw["image_url"].(string); ok && source != "" {
		kind := "image"
		if metadataStringValue(request.Metadata, "operation") == "edit" {
			kind = "video"
		}
		details["sourceMedia"] = map[string]interface{}{"url": source, "type": kind, "name": ""}
	}
	now := time.Now()
	initial := map[string]interface{}{"id": itemID, "mode": mode, "prompt": request.Prompt, "status": "pending", "urls": []string{}, "settings": settings, "details": details, "createdAt": now.UnixMilli()}
	initial["inputs"] = map[string]interface{}{"prompt": request.Prompt, "settings": settings, "details": details}
	if replacesID := metadataStringValue(request.Metadata, "studio_replaces_item_id"); replacesID != "" {
		initial["replacesItemId"] = replacesID
	}
	claimed, err := model.BeginStudioGeneration(userID, itemID, initial, now.Unix(), now.Add(studioGenerationTimeout).Unix())
	if err != nil || !claimed {
		<-studioGenerationSlots
		if errors.Is(err, model.ErrInvalidStudioReplacement) {
			c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "the original Studio generation is unavailable or cannot be replaced"}})
		} else if err != nil {
			common.SysError("studio: generation acknowledgement could not be persisted: " + err.Error())
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": "could not save Studio generation"}})
		} else {
			c.JSON(http.StatusAccepted, gin.H{"success": true, "studio_item_id": itemID})
		}
		return true
	}
	// Never share Gin's pooled context, response writer or reusable body storage
	// with the detached worker. Channel/authentication facts are copied after the
	// route's normal auth, wallet guard and channel selection have succeeded.
	recorder := httptest.NewRecorder()
	worker, _ := gin.CreateTestContext(recorder)
	worker.Keys = c.Copy().Keys
	delete(worker.Keys, common.KeyBodyStorage)
	delete(worker.Keys, common.KeyRequestBody)
	workerCtx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), studioGenerationTimeout)
	worker.Request = c.Request.Clone(workerCtx)
	worker.Request.Body = io.NopCloser(bytes.NewReader(bytes.Clone(body)))
	worker.Request.ContentLength = int64(len(body))
	worker.Set("studio_generation_worker", true)
	worker.Set("internal_relay_cancel_with_parent", true)
	c.JSON(http.StatusAccepted, gin.H{"success": true, "studio_item_id": itemID})
	go func() {
		defer func() { <-studioGenerationSlots; cancel(); common.CleanupBodyStorage(worker) }()
		defer func() {
			if recover() != nil {
				common.SysError("studio: detached generation worker panicked")
				_ = model.UpdateStudioGeneration(userID, itemID, "error", map[string]interface{}{"status": "error", "error": "The generation failed"}, time.Now().Unix())
			}
		}()
		run(worker)
		patch := map[string]interface{}{}
		state := "error"
		var result struct {
			Data []struct {
				URL    string `json:"url"`
				Base64 string `json:"b64_json"`
			} `json:"data"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Message string `json:"message"`
		}
		_ = common.Unmarshal(recorder.Body.Bytes(), &result)
		if recorder.Code < 400 && mode == "video" && worker.GetString("studio_public_task_id") != "" {
			state = "submitted"
			patch["status"] = "pending"
			patch["taskId"] = worker.GetString("studio_public_task_id")
		} else if recorder.Code < 400 && mode == "image" {
			urls, err := storeStudioGeneratedImages(userID, result.Data)
			if err == nil && len(urls) > 0 {
				state = "ready"
				patch["status"], patch["urls"], patch["progress"] = "ready", urls, "100%"
			}
		}
		if state == "error" {
			message := strings.TrimSpace(result.Error.Message)
			if message == "" {
				message = strings.TrimSpace(result.Message)
			}
			if message == "" {
				message = "The generation failed"
			}
			if workerCtx.Err() != nil {
				message = "The generation timed out; check Previous Generations before retrying"
			}
			patch["status"], patch["error"] = "error", message
		}
		if err := updateStudioGenerationResult(userID, itemID, state, patch, time.Now().Unix()); err != nil {
			common.SysError("studio: generation completion could not be persisted: " + err.Error())
		}
	}()
	return true
}

// Replacement cleanup runs only after the new result and the old card's
// tombstone commit together. Failure and task submission keep the old result.
func updateStudioGenerationResult(userID int, itemID, state string, patch map[string]interface{}, now int64) error {
	var candidates []string
	if state == "ready" {
		if item, err := model.GetStudioItem(userID, itemID); err == nil && item.GenerationReplacesItemID != "" {
			if original, err := model.GetStudioItem(userID, item.GenerationReplacesItemID); err == nil {
				candidates = studioItemReferenceURLs(original.Payload)
			}
		}
	}
	if err := model.UpdateStudioGeneration(userID, itemID, state, patch, now); err != nil {
		return err
	}
	cleanupUnusedStudioReferences(userID, candidates)
	return nil
}

// Persist base64-only provider responses as media files, not oversized history
// payloads. URL responses already have the same contract as synchronous images.
func storeStudioGeneratedImages(userID int, images []struct {
	URL    string `json:"url"`
	Base64 string `json:"b64_json"`
}) ([]string, error) {
	urls := make([]string, 0, len(images))
	for _, image := range images {
		if image.URL != "" && !strings.HasPrefix(image.URL, "data:") {
			urls = append(urls, image.URL)
			continue
		}
		if image.Base64 == "" || len(image.Base64) > 44<<20 {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(image.Base64)
		if err != nil {
			return nil, err
		}
		ext := ""
		switch http.DetectContentType(data) {
		case "image/png":
			ext = ".png"
		case "image/jpeg":
			ext = ".jpg"
		case "image/webp":
			ext = ".webp"
		case "image/gif":
			ext = ".gif"
		default:
			return nil, fmt.Errorf("unsupported generated image")
		}
		var randomID [16]byte
		if _, err := rand.Read(randomID[:]); err != nil {
			return nil, err
		}
		dir := filepath.Join(studioReferenceRoot, strconv.Itoa(userID))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		name := "studio-image-" + hex.EncodeToString(randomID[:]) + ext
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return nil, err
		}
		urls = append(urls, fmt.Sprintf("/uploads/videos/%d/%s", userID, name))
	}
	return urls, nil
}
