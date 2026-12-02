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
	"net/http"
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
	items, err := model.ListStudioItems(userId, studioListLimit)
	if err != nil {
		common.SysError("list studio items failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "failed to list studio items"})
		return
	}
	reconcilePendingStudioItems(userId, items)
	out := make([]gin.H, 0, len(items))
	for _, item := range items {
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
		idx       int
		payload   map[string]interface{}
		taskId    string
		modelName string
		createdAt int64 // unix seconds
	}

	var pending []pendingEntry
	taskIdSet := make(map[string]struct{})
	claimedTaskIds := make(map[string]struct{})
	needFallbackLookup := false
	var minCreatedAt int64

	for i := range items {
		var payload map[string]interface{}
		if err := common.Unmarshal([]byte(items[i].Payload), &payload); err != nil || payload == nil {
			continue
		}
		tid, _ := payload["taskId"].(string)
		tid = strings.TrimSpace(tid)
		if tid != "" {
			claimedTaskIds[tid] = struct{}{}
		}
		status, _ := payload["status"].(string)
		mode, _ := payload["mode"].(string)
		if status != "pending" || mode != "video" {
			continue
		}
		var modelName string
		if settings, ok := payload["settings"].(map[string]interface{}); ok {
			if m, ok := settings["model"].(string); ok {
				modelName = strings.TrimSpace(m)
			}
		}
		var createdSec int64
		if rawCreated, ok := payload["createdAt"].(float64); ok && rawCreated > 0 {
			if rawCreated > 1e12 {
				createdSec = int64(rawCreated / 1000)
			} else {
				createdSec = int64(rawCreated)
			}
		} else {
			createdSec = items[i].CreatedAt
		}
		if tid != "" {
			taskIdSet[tid] = struct{}{}
		} else {
			needFallbackLookup = true
			if minCreatedAt == 0 || (createdSec > 0 && createdSec < minCreatedAt) {
				minCreatedAt = createdSec
			}
		}
		pending = append(pending, pendingEntry{
			idx:       i,
			payload:   payload,
			taskId:    tid,
			modelName: modelName,
			createdAt: createdSec,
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

	// Fallback matching for pending items whose browser disconnected before saving taskId.
	var orphanTasks []model.Task
	if needFallbackLookup && model.DB.Migrator().HasTable(&model.Task{}) {
		q := model.DB.Where("user_id = ? AND platform NOT IN ?", userId, []string{"suno", "mj"}).Order("created_at DESC").Limit(50)
		if minCreatedAt > 0 {
			q = q.Where("created_at >= ?", minCreatedAt-120)
		}
		_ = q.Find(&orphanTasks).Error
		for i := range pending {
			if pending[i].taskId != "" {
				continue
			}
			for j := range orphanTasks {
				t := &orphanTasks[j]
				if _, used := claimedTaskIds[t.TaskID]; used {
					continue
				}
				if pending[i].modelName != "" && t.Properties.OriginModelName != "" && !strings.EqualFold(t.Properties.OriginModelName, pending[i].modelName) {
					continue
				}
				diff := t.CreatedAt - pending[i].createdAt
				if diff < -120 || diff > 600 {
					continue
				}
				pending[i].taskId = t.TaskID
				claimedTaskIds[t.TaskID] = struct{}{}
				taskIdSet[t.TaskID] = struct{}{}
				taskById[t.TaskID] = t
				break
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
		if asset != nil && strings.TrimSpace(asset.FileName) != "" {
			resolvedURL = "/uploads/videos/" + strings.TrimPrefix(asset.FileName, "/")
		} else if task != nil && task.Status == model.TaskStatusSuccess {
			resolvedURL = strings.TrimSpace(task.GetResultURL())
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
			_ = model.UpsertStudioItem(userId, items[entry.idx].ItemId, items[entry.idx].Payload, now)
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
	if err := model.DeleteStudioItem(userId, id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "failed to delete studio item"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
