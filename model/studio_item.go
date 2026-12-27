package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/QuantumNous/new-api/common"
)

// StudioItem is a per-user row for one Studio generation item. The Studio
// keeps its working set in the browser; this table mirrors the item payload
// so the "Previous Generations" view is account-based: deleting a browser or
// switching devices never loses the history, and the payload carries the
// generation details (plan, settings) so they render on any device.
//
// The payload is the StudioItem JSON the client sends. It is capped server-side
// and must never embed media bytes - blob references point at /uploads/... URLs
// or at browser-local IndexedDB entries instead.
type StudioItem struct {
	ID        int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId    int    `json:"-" gorm:"index;not null;uniqueIndex:uk_studio_item_user"`
	ItemId    string `json:"item_id" gorm:"size:64;not null;uniqueIndex:uk_studio_item_user"`
	Payload   string `json:"payload" gorm:"type:text;not null"`
	CreatedAt int64  `json:"created_at" gorm:"not null;index"`
	UpdatedAt int64  `json:"updated_at" gorm:"not null;index"`
	// Set only by the server. Browser history synchronization cannot roll a
	// completed generation back to pending or submit the same item twice.
	GenerationState          string `json:"-" gorm:"size:16"`
	GenerationExpiresAt      int64  `json:"-"`
	GenerationReplacesItemID string `json:"-" gorm:"size:64"`
}

func (StudioItem) TableName() string { return "studio_items" }

// DiscordStudioVideoItemID is the stable Studio item id of a Discord video.
func DiscordStudioVideoItemID(taskID string) string {
	id := "discord-" + strings.TrimSpace(taskID)
	if len(id) <= 64 {
		return id
	}
	sum := sha256.Sum256([]byte(taskID))
	return "discord-" + hex.EncodeToString(sum[:16])
}

// EnsureDiscordStudioVideo records a Discord generation as a pending Studio
// item. The existing reconcile pass resolves the task/video_asset to ready or
// error when the Studio page loads, so the video appears in the account's
// Studio history without any browser tab having started it.
func EnsureDiscordStudioVideo(userID int, taskID, prompt, modelName string, now int64) {
	if DB == nil || userID <= 0 || strings.TrimSpace(taskID) == "" {
		return
	}
	itemID := DiscordStudioVideoItemID(taskID)
	var count int64
	if err := DB.Model(&StudioItem{}).Where("user_id = ? AND item_id = ?", userID, itemID).Count(&count).Error; err != nil || count > 0 {
		return
	}
	settings := map[string]interface{}{"model": modelName}
	details := map[string]interface{}{}
	payload := map[string]interface{}{
		"id":            itemID,
		"mode":          "video",
		"prompt":        prompt,
		"status":        "pending",
		"progress":      "0%",
		"urls":          []string{},
		"settings":      settings,
		"details":       details,
		"inputs":        map[string]interface{}{"prompt": prompt, "settings": settings, "details": details},
		"createdAt":     now * 1000,
		"updatedAt":     now * 1000,
		"taskId":        taskID,
		"serverManaged": false,
		"source":        "discord",
	}
	raw, err := common.Marshal(payload)
	if err != nil {
		return
	}
	_ = UpsertStudioItem(userID, itemID, string(raw), now)
}

// SetDiscordStudioVideoMessages records the Discord message ids of a video
// panel on the Studio item payload so the creator-only Delete button can also
// remove the attached video message.
func SetDiscordStudioVideoMessages(userID int, itemID, channelID, messageID, fileMessageID string) {
	if DB == nil || userID <= 0 || itemID == "" {
		return
	}
	item, err := GetStudioItem(userID, itemID)
	if err != nil || item == nil {
		return
	}
	payload := map[string]interface{}{}
	if common.UnmarshalJsonStr(item.Payload, &payload) != nil {
		return
	}
	payload["discord"] = map[string]interface{}{
		"channel_id":      channelID,
		"message_id":      messageID,
		"file_message_id": fileMessageID,
	}
	encoded, err := common.Marshal(payload)
	if err != nil {
		return
	}
	_ = DB.Model(&StudioItem{}).Where("user_id = ? AND item_id = ?", userID, itemID).Updates(map[string]interface{}{
		"payload":    string(encoded),
		"updated_at": common.GetTimestamp(),
	}).Error
}

// DiscordVideoPublicURL resolves the local public URL of a completed video
// task of the user. Empty when no stored file exists.
func DiscordVideoPublicURL(userID int, taskID string) string {
	if DB == nil || userID <= 0 || strings.TrimSpace(taskID) == "" {
		return ""
	}
	var task Task
	if err := DB.Where("user_id = ? AND task_id = ?", userID, taskID).Limit(1).Find(&task).Error; err == nil {
		if url := strings.TrimSpace(task.GetResultURL()); strings.HasPrefix(url, "/uploads/videos/") {
			return url
		}
	}
	var asset VideoAsset
	if err := DB.Where("user_id = ? AND task_id = ? AND deleted = ?", userID, taskID, false).Order("id DESC").Limit(1).Find(&asset).Error; err == nil && strings.TrimSpace(asset.FileName) != "" {
		return fmt.Sprintf("/uploads/videos/%d/%s", userID, asset.FileName)
	}
	return ""
}

// ListStudioItems returns the caller's stored items, newest first.
func ListStudioItems(userId int, limit int) ([]StudioItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var items []StudioItem
	err := DB.Where("user_id = ?", userId).
		Where("generation_state IS NULL OR generation_state <> ?", "replaced").
		Order("updated_at DESC").
		Limit(limit).
		Find(&items).Error
	return items, err
}

// VisitStudioPayloads streams all live cards, including those outside the UI's
// display window. A partial scan must never be used to infer a file is unused.
func VisitStudioPayloads(userID int, visit func(string) error) error {
	rows, err := DB.Model(&StudioItem{}).Select("payload").Where("user_id = ?", userID).
		Where("generation_state IS NULL OR generation_state <> ?", "replaced").Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return err
		}
		if err := visit(payload); err != nil {
			return err
		}
	}
	return rows.Err()
}

// GetStudioItem looks up one item belonging to the authenticated user.
func GetStudioItem(userID int, itemID string) (*StudioItem, error) {
	var item StudioItem
	err := DB.Where("user_id = ? AND item_id = ?", userID, itemID).
		Where("generation_state IS NULL OR generation_state <> ?", "replaced").First(&item).Error
	return &item, err
}

// UpsertStudioItem stores or refreshes one item payload for the user.
// The client's payload is the source of truth for what it knows; the
// server-side optimizer facts (optimizedPrompt, merged references and
// negativePrompt in `details`, plus the taskId) are preserved when the client
// did not carry them - the client never sees the optimizer's merged output.
func UpsertStudioItem(userId int, itemId, payload string, now int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var item StudioItem
		err := lockForUpdate(tx).Where("user_id = ? AND item_id = ?", userId, itemId).First(&item).Error
		if err == nil {
			// Once claimed, all generation facts (including settings, original
			// inputs and normalized/optimizer references) belong to the server.
			// A delayed tab snapshot must never prune or replace any of them.
			if item.GenerationState != "" {
				return nil
			}
			merged, mergeErr := mergeStudioPayloadPreservingServerFacts(item.Payload, payload)
			if mergeErr == nil {
				payload = merged
			}
			item.Payload = payload
			item.UpdatedAt = now
			return tx.Save(&item).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		created := StudioItem{
			UserId:    userId,
			ItemId:    itemId,
			Payload:   payload,
			CreatedAt: now,
			UpdatedAt: now,
		}
		return tx.Create(&created).Error
	})
}

var ErrInvalidStudioReplacement = errors.New("invalid Studio replacement")

// BeginStudioGeneration atomically claims an item once, including concurrent
// retries on different application instances. An expired claim is never replayed:
// the upstream may already have accepted (and billed) it.
func BeginStudioGeneration(userID int, itemID string, initial map[string]interface{}, now, expiresAt int64) (bool, error) {
	encoded, err := common.Marshal(initial)
	if err != nil {
		return false, err
	}
	claimed := false
	err = DB.Transaction(func(tx *gorm.DB) error {
		row := StudioItem{UserId: userID, ItemId: itemID, Payload: string(encoded), CreatedAt: now, UpdatedAt: now}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		if err := lockForUpdate(tx).Where("user_id = ? AND item_id = ?", userID, itemID).First(&row).Error; err != nil {
			return err
		}
		if row.GenerationState != "" {
			return nil
		}
		replacesID, _ := initial["replacesItemId"].(string)
		if replacesID != "" {
			if len(replacesID) > 64 || replacesID == itemID {
				return ErrInvalidStudioReplacement
			}
			var original StudioItem
			err := lockForUpdate(tx).Where("user_id = ? AND item_id = ?", userID, replacesID).First(&original).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalidStudioReplacement
			}
			if err != nil {
				return err
			}
			var saved struct {
				Mode   string `json:"mode"`
				Status string `json:"status"`
			}
			if common.UnmarshalJsonStr(original.Payload, &saved) != nil || original.GenerationState == "replaced" || (saved.Status != "ready" && saved.Status != "error") || saved.Mode != initial["mode"] {
				return ErrInvalidStudioReplacement
			}
		}
		var payload map[string]interface{}
		if err := common.Unmarshal(encoded, &payload); err != nil {
			return err
		}
		payload["status"] = "pending"
		payload["serverManaged"] = true
		delete(payload, "replacesItemId")
		if replacesID != "" {
			payload["replacesItemId"] = replacesID
		}
		payload["urls"] = []string{}
		delete(payload, "error")
		encoded, err := common.Marshal(payload)
		if err != nil {
			return err
		}
		result := tx.Model(&StudioItem{}).Where("id = ? AND (generation_state = ? OR generation_state IS NULL)", row.ID, "").Updates(map[string]interface{}{
			"payload": string(encoded), "generation_state": "running", "generation_expires_at": expiresAt, "updated_at": now, "generation_replaces_item_id": replacesID,
		})
		claimed = result.RowsAffected == 1
		return result.Error
	})
	return claimed, err
}

// UpdateStudioGeneration merges authoritative worker/task results into the latest
// payload. Updating an existing row (not upserting) prevents deleted cards from
// being resurrected by a late completion.
func UpdateStudioGeneration(userID int, itemID, state string, patch map[string]interface{}, now int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var row StudioItem
		err := lockForUpdate(tx).Where("user_id = ? AND item_id = ?", userID, itemID).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if row.GenerationState == "replaced" {
			return nil
		}
		var payload map[string]interface{}
		if err := common.UnmarshalJsonStr(row.Payload, &payload); err != nil {
			return err
		}
		for key, value := range patch {
			payload[key] = value
		}
		if state == "ready" {
			delete(payload, "error")
			delete(payload, "queuePosition")
		}
		payload["updatedAt"] = now * 1000
		encoded, err := common.Marshal(payload)
		if err != nil {
			return err
		}
		if err := tx.Model(&StudioItem{}).Where("id = ?", row.ID).Updates(map[string]interface{}{"payload": string(encoded), "generation_state": state, "updated_at": now}).Error; err != nil {
			return err
		}
		if state == "ready" && row.GenerationReplacesItemID != "" {
			// Keep a small server-only tombstone so delayed browser writes cannot
			// resurrect the replaced card or retain its media references.
			return tx.Model(&StudioItem{}).Where("user_id = ? AND item_id = ?", userID, row.GenerationReplacesItemID).Updates(map[string]interface{}{"payload": "{}", "generation_state": "replaced", "updated_at": now}).Error
		}
		return nil
	})
}

// mergeStudioPayloadPreservingServerFacts merges the incoming client payload
// with the stored one, keeping server-side facts the client does not have:
// taskId, details.optimizedPrompt, details.negativePrompt and
// details.referenceImages fall back to the stored values when the incoming
// payload omits them.
func mergeStudioPayloadPreservingServerFacts(stored, incoming string) (string, error) {
	storedMap := map[string]interface{}{}
	if trimmed := strings.TrimSpace(stored); trimmed != "" {
		_ = common.UnmarshalJsonStr(trimmed, &storedMap)
	}
	incomingMap := map[string]interface{}{}
	if trimmed := strings.TrimSpace(incoming); trimmed != "" {
		if err := common.UnmarshalJsonStr(trimmed, &incomingMap); err != nil {
			return "", err
		}
	}
	if len(incomingMap) == 0 {
		return stored, nil
	}
	// taskId - the client learns it from submit/resume callbacks, but the
	// server writes it down at submission time; prefer whichever is present,
	// falling back to the stored one.
	if taskID, _ := incomingMap["taskId"].(string); strings.TrimSpace(taskID) == "" {
		if taskId, ok := storedMap["taskId"]; ok {
			incomingMap["taskId"] = taskId
		}
	}
	// details - the client never carries the optimizer's output (it only
	// knows the user's raw brief and locally uploaded references): keep the
	// server-known optimizer facts, never resurrect referenceImages the user
	// may have pruned deliberately.
	storedDetails, storedOk := storedMap["details"].(map[string]interface{})
	incomingDetails, _ := incomingMap["details"].(map[string]interface{})
	mergedDetails := map[string]interface{}{}
	for key, value := range incomingDetails {
		mergedDetails[key] = value
	}
	if storedOk {
		for _, key := range []string{"optimizedPrompt", "negativePrompt"} {
			if value, ok := mergedDetails[key]; ok && value != nil {
				continue
			}
			if value, ok := storedDetails[key]; ok && value != nil {
				mergedDetails[key] = value
			}
		}
	}
	if len(mergedDetails) > 0 {
		incomingMap["details"] = mergedDetails
	} else {
		delete(incomingMap, "details")
	}
	serialized, err := common.Marshal(incomingMap)
	if err != nil {
		return "", err
	}
	return string(serialized), nil
}

// OverlayStudioItem merges the server-side facts of a generation into the
// studio_items row for the user - used when the prompt optimizer and the task
// submission run entirely server-side. It preserves the client's own fields
// (prompt, settings, localOnly, createdAt, urls) and fills in what the server
// knows: the task id, the optimized prompt, and the merged reference images.
func OverlayStudioItem(userId int, itemId string, overlay StudioItemOverlay, now int64) error {
	if DB == nil {
		return nil
	}
	if strings.TrimSpace(itemId) == "" {
		return fmt.Errorf("studio item id is required")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var row StudioItem
		fetchErr := lockForUpdate(tx).Where("user_id = ? AND item_id = ?", userId, itemId).First(&row).Error
		if fetchErr != nil && !errors.Is(fetchErr, gorm.ErrRecordNotFound) {
			return fetchErr
		}
		if overlay.Media != nil && (fetchErr != nil || row.GenerationState != "running") {
			return fmt.Errorf("Studio generation is no longer running")
		}
		if fetchErr == nil && (row.GenerationState == "replaced" || (row.GenerationState != "" && !overlay.ExistingOnly)) {
			return nil
		}
		if errors.Is(fetchErr, gorm.ErrRecordNotFound) && overlay.ExistingOnly {
			return nil
		}
		payload := map[string]interface{}{}
		if fetchErr == nil {
			if strings.TrimSpace(row.Payload) != "" {
				if err := common.UnmarshalJsonStr(row.Payload, &payload); err != nil || payload == nil {
					return fmt.Errorf("invalid Studio item payload")
				}
			}
		}
		// Base fields the client owns - never invent them on the server side
		// when they are missing (the client supplies its own on first sync).
		if _, ok := payload["id"]; !ok {
			payload["id"] = itemId
		}
		if _, ok := payload["mode"]; !ok {
			payload["mode"] = "video"
		}
		if _, ok := payload["prompt"]; !ok && overlay.Prompt != "" {
			payload["prompt"] = overlay.Prompt
		}
		if _, ok := payload["createdAt"]; !ok {
			payload["createdAt"] = now * 1000
		}
		if _, ok := payload["urls"]; !ok {
			payload["urls"] = []string{}
		}
		status, _ := payload["status"].(string)
		if status != "ready" && status != "error" {
			payload["status"] = "pending"
		}
		if overlay.TaskID != "" {
			payload["taskId"] = overlay.TaskID
		}
		if len(overlay.Settings) > 0 {
			settings, _ := payload["settings"].(map[string]interface{})
			if settings == nil {
				settings = map[string]interface{}{}
			}
			for key, value := range overlay.Settings {
				if strings.TrimSpace(value) == "" {
					continue
				}
				settings[key] = value
			}
			payload["settings"] = settings
		}
		details, _ := payload["details"].(map[string]interface{})
		if details == nil {
			details = map[string]interface{}{}
		}
		if overlay.Media != nil {
			for key, value := range overlay.Media {
				details[key] = value
			}
			if overlay.OriginalInputs {
				inputs, ok := payload["inputs"].(map[string]interface{})
				if !ok {
					return fmt.Errorf("missing Studio generation inputs")
				}
				inputs["details"] = details
			}
		}
		if overlay.OptimizedPrompt != "" {
			details["optimizedPrompt"] = overlay.OptimizedPrompt
		}
		if overlay.NegativePrompt != "" {
			details["negativePrompt"] = overlay.NegativePrompt
		}
		if len(overlay.References) > 0 {
			kept := make([]string, 0, len(overlay.References))
			for _, ref := range overlay.References {
				// data: URLs are enormous - never persist media bytes in the
				// payload (same rule as the client's own sync).
				if strings.HasPrefix(ref, "data:") {
					continue
				}
				kept = append(kept, ref)
			}
			details["referenceImages"] = kept
		}
		payload["details"] = details
		payload["updatedAt"] = now * 1000
		serialized, err := common.Marshal(payload)
		if err != nil {
			return err
		}
		encoded := string(serialized)
		if fetchErr == nil {
			row.Payload = encoded
			row.UpdatedAt = now
			return tx.Save(&row).Error
		}
		created := StudioItem{
			UserId:    userId,
			ItemId:    itemId,
			Payload:   encoded,
			CreatedAt: now,
			UpdatedAt: now,
		}
		return tx.Create(&created).Error
	})
}

// StudioItemOverlay carries the server-side facts of one generation.
type StudioItemOverlay struct {
	Media           map[string]interface{}
	OriginalInputs  bool
	ExistingOnly    bool
	TaskID          string
	Prompt          string
	NegativePrompt  string
	OptimizedPrompt string
	References      []string
	Settings        map[string]string
}

// DeleteStudioItem removes one stored item payload for the user.
func DeleteStudioItem(userId int, itemId string) error {
	return DB.Where("user_id = ? AND item_id = ?", userId, itemId).Delete(&StudioItem{}).Error
}
