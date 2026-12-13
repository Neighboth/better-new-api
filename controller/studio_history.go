// Studio generation history sync.
//
// The Studio renders the Previous Generations view from a working set kept in
// the browser. This endpoint group mirrors the item payloads server-side so
// the view is account-based: the same items (with their generation details)
// follow the user across browsers and devices. Item media itself lives on
// /uploads/... - the payload is metadata only and is size-capped.
package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const (
	studioPayloadCap = 32 * 1024 // 32 KiB per item payload
	studioBulkCap    = 100
	studioListLimit  = 200
)

// GetStudioItems handles GET /api/studio/items - the caller's stored items,
// newest first.
func GetStudioItems(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "authentication required"})
		return
	}
	// A keyed lookup never guesses from the latest job of the same model.
	// This is used to recover an in-flight submission after a lost response.
	if itemID := strings.TrimSpace(c.Query("item_id")); itemID != "" {
		item, err := model.GetStudioItem(userId, itemID)
		items := []gin.H{}
		if err == nil {
			rows := []model.StudioItem{*item}
			reconcilePendingStudioItems(userId, rows)
			items = append(items, gin.H{"item_id": item.ItemId, "payload": json.RawMessage(rows[0].Payload)})
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items}})
		return
	}
	items, err := model.ListStudioItems(userId, studioListLimit)
	if err != nil {
		common.SysError("list studio items failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "failed to list studio items"})
		return
	}
	reconcilePendingStudioItems(userId, items)
	replaced := make(map[string]bool)
	for _, item := range items {
		if item.GenerationReplacesItemID == "" {
			continue
		}
		var payload struct {
			Status string `json:"status"`
		}
		if common.UnmarshalJsonStr(item.Payload, &payload) == nil && payload.Status == "ready" {
			replaced[item.GenerationReplacesItemID] = true
		}
	}
	out := make([]gin.H, 0, len(items))
	for _, item := range items {
		if replaced[item.ItemId] {
			continue
		}
		out = append(out, gin.H{
			"item_id":    item.ItemId,
			"payload":    json.RawMessage(item.Payload),
			"created_at": item.CreatedAt,
			"updated_at": item.UpdatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": out}})
}

// reconcilePendingStudioItems updates stale pending video items against the
// authoritative tasks and video_assets tables so generations that completed
// while the user was away show ready/error (or live progress) immediately.
func reconcilePendingStudioItems(userId int, items []model.StudioItem) {
	if userId <= 0 || len(items) == 0 || model.DB == nil {
		return
	}

	type pendingEntry struct {
		idx     int
		payload map[string]interface{}
		taskId  string
	}

	var pending []pendingEntry
	taskIdSet := make(map[string]struct{})

	for i := range items {
		var payload map[string]interface{}
		if err := common.Unmarshal([]byte(items[i].Payload), &payload); err != nil || payload == nil {
			continue
		}
		tid, _ := payload["taskId"].(string)
		tid = strings.TrimSpace(tid)
		status, _ := payload["status"].(string)
		mode, _ := payload["mode"].(string)
		if status == "pending" && items[i].GenerationState == "running" && items[i].GenerationExpiresAt > 0 && time.Now().Unix() > items[i].GenerationExpiresAt && tid == "" {
			patch := map[string]interface{}{"status": "error", "error": "The generation was interrupted; check Previous Generations before retrying"}
			if err := model.UpdateStudioGeneration(userId, items[i].ItemId, "error", patch, time.Now().Unix()); err == nil {
				for key, value := range patch {
					payload[key] = value
				}
				encoded, _ := common.Marshal(payload)
				items[i].Payload = string(encoded)
			}
			continue
		}
		if status != "pending" || mode != "video" {
			continue
		}
		// Submission persists the public task ID against this exact item.
		// A same-model task created nearby may belong to another tab or job.
		if tid == "" {
			continue
		}
		taskIdSet[tid] = struct{}{}
		pending = append(pending, pendingEntry{
			idx:     i,
			payload: payload,
			taskId:  tid,
		})
	}
	if len(pending) == 0 {
		return
	}

	taskById := make(map[string]*model.Task)
	if len(taskIdSet) > 0 && model.DB.Migrator().HasTable(&model.Task{}) {
		ids := make([]string, 0, len(taskIdSet))
		for id := range taskIdSet {
			ids = append(ids, id)
		}
		var tasks []model.Task
		if err := model.DB.Where("user_id = ? AND task_id IN ?", userId, ids).Find(&tasks).Error; err == nil {
			for i := range tasks {
				t := tasks[i]
				taskById[t.TaskID] = &t
			}
		}
	}

	assetByTaskId := make(map[string]*model.VideoAsset)
	if len(taskIdSet) > 0 && model.DB.Migrator().HasTable(&model.VideoAsset{}) {
		ids := make([]string, 0, len(taskIdSet))
		for id := range taskIdSet {
			ids = append(ids, id)
		}
		var assets []model.VideoAsset
		if err := model.DB.Where("user_id = ? AND task_id IN ? AND deleted = ?", userId, ids, false).Order("id DESC").Find(&assets).Error; err == nil {
			for i := range assets {
				a := assets[i]
				if _, exists := assetByTaskId[a.TaskId]; !exists && strings.TrimSpace(a.FileName) != "" {
					assetByTaskId[a.TaskId] = &a
				}
			}
		}
	}

	now := time.Now().Unix()
	for _, entry := range pending {
		if entry.taskId == "" {
			continue
		}
		task := taskById[entry.taskId]
		asset := assetByTaskId[entry.taskId]
		if task == nil && asset == nil {
			continue
		}

		changed := false
		persist := false
		if prevTid, _ := entry.payload["taskId"].(string); strings.TrimSpace(prevTid) != entry.taskId {
			entry.payload["taskId"] = entry.taskId
			changed = true
			persist = true
		}

		var resolvedURL string
		if task != nil && task.Status == model.TaskStatusSuccess {
			resolvedURL = strings.TrimSpace(task.GetResultURL())
		}
		if resolvedURL == "" && (task == nil || task.Status == model.TaskStatusSuccess) && asset != nil && strings.TrimSpace(asset.FileName) != "" {
			resolvedURL = "/uploads/videos/" + strconv.Itoa(userId) + "/" + filepath.Base(asset.FileName)
		}

		if resolvedURL != "" {
			entry.payload["status"] = "ready"
			entry.payload["progress"] = "100%"
			entry.payload["urls"] = []string{resolvedURL}
			delete(entry.payload, "error")
			delete(entry.payload, "queuePosition")
			changed = true
			persist = true
		} else if task != nil && task.Status == model.TaskStatusFailure {
			entry.payload["status"] = "error"
			entry.payload["urls"] = []string{}
			entry.payload["progress"] = "100%"
			reason := strings.TrimSpace(task.FailReason)
			if reason == "" {
				reason = "Video generation failed"
			}
			entry.payload["error"] = reason
			delete(entry.payload, "queuePosition")
			changed = true
			persist = true
		} else if task != nil && strings.TrimSpace(task.Progress) != "" {
			prevProg, _ := entry.payload["progress"].(string)
			if strings.TrimSpace(prevProg) != strings.TrimSpace(task.Progress) {
				entry.payload["progress"] = strings.TrimSpace(task.Progress)
				changed = true
			}
		}

		if !changed {
			continue
		}
		rawBytes, mErr := common.Marshal(entry.payload)
		if mErr != nil || len(rawBytes) == 0 || len(rawBytes) > studioPayloadCap {
			continue
		}
		items[entry.idx].Payload = string(rawBytes)
		items[entry.idx].UpdatedAt = now
		if persist {
			if items[entry.idx].GenerationState != "" {
				state, _ := entry.payload["status"].(string)
				_ = updateStudioGenerationResult(userId, items[entry.idx].ItemId, state, entry.payload, now)
			} else {
				_ = model.UpsertStudioItem(userId, items[entry.idx].ItemId, items[entry.idx].Payload, now)
			}
		}
	}
}

// PutStudioItems handles PUT /api/studio/items - upsert a batch of item
// payloads. The client derives the id from the payload's own `id` field;
// anything else is rejected.
func PutStudioItems(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "authentication required"})
		return
	}
	var body struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := common.DecodeJson(c.Request.Body, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request body"})
		return
	}
	if len(body.Items) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "items are required"})
		return
	}
	if len(body.Items) > studioBulkCap {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "too many items in one request (max 100)"})
		return
	}

	now := time.Now().Unix()
	accepted := 0
	for _, raw := range body.Items {
		if len(raw) == 0 || len(raw) > studioPayloadCap {
			continue
		}
		var probe struct {
			ID string `json:"id"`
		}
		if err := common.Unmarshal(raw, &probe); err != nil {
			continue
		}
		id := strings.TrimSpace(probe.ID)
		if id == "" || len(id) > 64 {
			continue
		}
		if err := model.UpsertStudioItem(userId, id, string(raw), now); err != nil {
			common.SysError("upsert studio item failed: " + err.Error())
			continue
		}
		accepted++
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"accepted": accepted}})
}

// DeleteStudioItem handles DELETE /api/studio/items/:id
func DeleteStudioItem(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "authentication required"})
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" || len(id) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid item id"})
		return
	}
	item, itemErr := model.GetStudioItem(userId, id)
	if err := model.DeleteStudioItem(userId, id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "failed to delete studio item"})
		return
	}
	if itemErr == nil {
		cleanupUnusedStudioReferences(userId, studioItemReferenceURLs(item.Payload))
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func studioItemReferenceURLs(payload string) []string {
	type savedReferences struct {
		SourceMedia struct {
			URL string `json:"url"`
		} `json:"sourceMedia"`
		StartFrame      string   `json:"startFrame"`
		EndFrame        string   `json:"endFrame"`
		ReferenceImages []string `json:"referenceImages"`
		ReferenceAudios []string `json:"referenceAudios"`
		ReferenceVideos []string `json:"referenceVideos"`
	}
	var item *struct {
		URLs    []string        `json:"urls"`
		Details savedReferences `json:"details"`
		Inputs  struct {
			Details savedReferences `json:"details"`
		} `json:"inputs"`
	}
	if err := common.UnmarshalJsonStr(payload, &item); err != nil || item == nil {
		return nil
	}
	urls := item.URLs
	for _, details := range []savedReferences{item.Details, item.Inputs.Details} {
		urls = append(urls, details.StartFrame, details.EndFrame, details.SourceMedia.URL)
		urls = append(urls, details.ReferenceImages...)
		urls = append(urls, details.ReferenceAudios...)
		urls = append(urls, details.ReferenceVideos...)
	}
	return urls
}

func cleanupUnusedStudioReferences(userID int, candidates []string) {
	if userID <= 0 || len(candidates) == 0 {
		return
	}
	unused := make(map[string]string)
	for _, rawURL := range candidates {
		parsed, err := url.Parse(rawURL)
		if err != nil || !strings.HasPrefix(parsed.Path, "/uploads/videos/") {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(parsed.Path, "/uploads/videos/"), "/")
		if len(parts) != 2 || parts[0] != strconv.Itoa(userID) || filepath.Base(parts[1]) != parts[1] || strings.ContainsAny(parts[1], `/\`) || strings.Contains(parts[1], "..") {
			continue
		}
		unused[parsed.Path] = parts[1]
	}
	if len(unused) == 0 || model.DB == nil {
		return
	}
	err := model.VisitStudioPayloads(userID, func(payload string) error {
		refs := studioItemReferenceURLs(payload)
		if refs == nil {
			return errors.New("unreadable Studio reference list")
		}
		for _, reference := range refs {
			parsed, err := url.Parse(reference)
			if err != nil {
				return err
			}
			delete(unused, parsed.Path)
		}
		return nil
	})
	if err != nil || len(unused) == 0 {
		return
	}
	hasAssets := model.DB.Migrator().HasTable(&model.VideoAsset{})
	for _, name := range unused {
		generated := strings.HasPrefix(name, "studio-ref-") || strings.HasPrefix(name, "studio-image-")
		if !generated && hasAssets {
			var count int64
			if err := model.DB.Model(&model.VideoAsset{}).Where("user_id = ? AND file_name = ?", userID, name).Count(&count).Error; err != nil {
				continue
			}
			generated = count > 0
		}
		if !generated {
			continue
		}
		if err := os.Remove(filepath.Join(studioReferenceRoot, strconv.Itoa(userID), name)); err != nil && !os.IsNotExist(err) {
			common.SysError("studio: could not remove unused generated media: " + err.Error())
			continue
		}
		if hasAssets {
			if err := model.DB.Model(&model.VideoAsset{}).Where("user_id = ? AND file_name = ? AND deleted = ?", userID, name, false).Updates(map[string]interface{}{"deleted": true, "deleted_reason": "user_delete"}).Error; err != nil {
				common.SysError("studio: could not release deleted media quota: " + err.Error())
			}
		}
	}
}
