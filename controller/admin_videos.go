package controller

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const (
	maxWatermarkLogoBytes   = 8 << 20  // 8 MiB
	maxWatermarkRenderBytes = 12 << 20 // 12 MiB
)

// UploadVideoWatermarkLogo saves an admin-uploaded raster logo under uploads/videos/watermark/
// after decoding/verifying its image header so active web content cannot be stored.
func UploadVideoWatermarkLogo(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxWatermarkLogoBytes+(64<<10))
	fileHeader, err := c.FormFile("file")
	if err != nil {
		common.ApiErrorMsg(c, "No logo file uploaded")
		return
	}
	if fileHeader.Size <= 0 || fileHeader.Size > maxWatermarkLogoBytes {
		common.ApiErrorMsg(c, "Logo file must be between 1 byte and 8 MB")
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		common.ApiErrorMsg(c, "Failed to read logo file")
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxWatermarkLogoBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxWatermarkLogoBytes {
		common.ApiErrorMsg(c, "Failed to read logo file")
		return
	}

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
	default:
		common.ApiErrorMsg(c, "Only PNG, JPG, WEBP, and GIF logo images are supported")
		return
	}

	// Verify raster image signature (PNG/JPEG/GIF/WEBP)
	if ext == ".webp" {
		if len(raw) < 12 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WEBP" {
			common.ApiErrorMsg(c, "Invalid WEBP image file")
			return
		}
	} else {
		if _, _, decErr := image.DecodeConfig(bytes.NewReader(raw)); decErr != nil {
			common.ApiErrorMsg(c, "Invalid image file")
			return
		}
	}

	if err := service.PreflightVideoWatermarkStorage(); err != nil {
		watermarkStorageError(c, err)
		return
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		watermarkStorageError(c, err)
		return
	}
	fileName := "logo_" + hex.EncodeToString(id[:]) + ext
	dst := filepath.Join(service.VideoWatermarkDir, fileName)
	file, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		watermarkStorageError(c, err)
		return
	}
	_, writeErr := file.Write(raw)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(dst)
		if writeErr != nil {
			watermarkStorageError(c, writeErr)
			return
		}
		watermarkStorageError(c, closeErr)
		return
	}
	common.ApiSuccess(c, gin.H{
		"url": "/" + filepath.ToSlash(dst),
	})
}

func watermarkStorageError(c *gin.Context, err error) {
	common.SysError("watermark storage operation failed: " + err.Error())
	c.JSON(http.StatusOK, gin.H{"success": false, "code": "watermark_storage_unavailable", "message": "Watermark storage is not writable. Ask an administrator to check the uploads volume permissions."})
}

func decodePNGDataURL(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if idx := strings.Index(trimmed, ","); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	data, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxWatermarkRenderBytes {
		return nil, fmt.Errorf("rendered watermark PNG size out of bounds")
	}
	if _, format, decErr := image.DecodeConfig(bytes.NewReader(data)); decErr != nil || format != "png" {
		return nil, fmt.Errorf("rendered watermark must be a valid PNG")
	}
	return data, nil
}

// SaveVideoWatermarkRender stores pre-rendered transparent PNG stamp(s) generated
// by the browser Canvas Watermark Studio so FFmpeg burns in exact WYSIWYG output.
func SaveVideoWatermarkRender(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 3*(maxWatermarkRenderBytes*4/3)+(64<<10))
	var body struct {
		CombinedPNG string `json:"combined_png"`
		LogoPNG     string `json:"logo_png"`
		TextPNG     string `json:"text_png"`
	}
	if err := common.DecodeJson(c.Request.Body, &body); err != nil {
		common.ApiErrorMsg(c, "Invalid request body")
		return
	}
	layers := []struct {
		kind, encoded string
		data          []byte
	}{
		{kind: "logo", encoded: body.LogoPNG}, {kind: "text", encoded: body.TextPNG}, {kind: "combined", encoded: body.CombinedPNG},
	}
	// Validate every layer before creating even a draft file.
	for i := range layers {
		data, err := decodePNGDataURL(layers[i].encoded)
		if err != nil {
			common.ApiErrorMsg(c, "Invalid watermark PNG")
			return
		}
		layers[i].data = data
	}
	if err := service.PreflightVideoWatermarkStorage(); err != nil {
		watermarkStorageError(c, err)
		return
	}
	result := gin.H{"saved": true, "logo_file": "", "text_file": "", "combined_file": ""}
	var created []string
	completed := false
	defer func() {
		if !completed {
			for _, path := range created {
				_ = os.Remove(path)
			}
		}
	}()
	for _, layer := range layers {
		if len(layer.data) == 0 {
			continue
		}
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			watermarkStorageError(c, err)
			return
		}
		name := "stamp_" + layer.kind + "_" + hex.EncodeToString(id[:]) + ".png"
		path := filepath.Join(service.VideoWatermarkDir, name)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			watermarkStorageError(c, err)
			return
		}
		created = append(created, path)
		_, writeErr := file.Write(layer.data)
		closeErr := file.Close()
		if writeErr != nil {
			watermarkStorageError(c, writeErr)
			return
		}
		if closeErr != nil {
			watermarkStorageError(c, closeErr)
			return
		}
		result[layer.kind+"_file"] = name
	}
	completed = true
	common.ApiSuccess(c, result)
}

type adminVideoRow struct {
	Key          string `json:"key"`
	AssetID      int64  `json:"asset_id,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	StudioItemID string `json:"studio_item_id,omitempty"`
	UserID       int    `json:"user_id"`
	Username     string `json:"username"`
	Prompt       string `json:"prompt"`
	Model        string `json:"model"`
	VideoURL     string `json:"video_url"`
	Size         int64  `json:"size"`
	CreatedAt    int64  `json:"created_at"`
	Source       string `json:"source"`
}

func extractTaskPrompt(task *model.Task) string {
	if task == nil {
		return ""
	}
	if p := strings.TrimSpace(task.Properties.Input); p != "" {
		return p
	}
	return extractPromptFromJSON(task.Data)
}

// extractPromptFromJSON walks common task payload shapes (flat or nested under
// input/properties/params) so the moderation table never shows "-" when the
// upstream provider stored the prompt in a nested object.
func extractPromptFromJSON(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]interface{}
	if err := common.Unmarshal(raw, &m); err != nil {
		return ""
	}
	return findPromptInMap(m, 0)
}

func findPromptInMap(m map[string]interface{}, depth int) string {
	if m == nil || depth > 4 {
		return ""
	}
	for _, key := range []string{"prompt", "input", "text", "description", "query"} {
		if s, ok := m[key].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	for _, key := range []string{"input", "properties", "params", "parameters", "request", "payload"} {
		switch nested := m[key].(type) {
		case map[string]interface{}:
			if s := findPromptInMap(nested, depth+1); s != "" {
				return s
			}
		case string:
			var parsed map[string]interface{}
			if err := common.UnmarshalJsonStr(nested, &parsed); err == nil {
				if s := findPromptInMap(parsed, depth+1); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// localVideoURLExists reports whether a local upload path still exists on
// disk. Remote URLs are assumed reachable; local rows whose file vanished are
// hidden from the moderation list so admins cannot click a broken video.
func isLocalVideoURL(rawURL string) bool {
	u := strings.TrimSpace(rawURL)
	return strings.HasPrefix(u, "/uploads/videos/") || strings.HasPrefix(u, "/uploads/merged/")
}

func localVideoURLExists(rawURL string) bool {
	u := strings.TrimSpace(rawURL)
	switch {
	case strings.HasPrefix(u, "/uploads/videos/"):
		parts := strings.Split(strings.TrimPrefix(u, "/uploads/videos/"), "/")
		if len(parts) != 2 || strings.ContainsAny(parts[0], `/\`) || strings.ContainsAny(parts[1], `/\`) ||
			strings.Contains(parts[0], "..") || strings.Contains(parts[1], "..") {
			return false
		}
		info, err := os.Stat(filepath.Join("uploads", "videos", parts[0], parts[1]))
		return err == nil && !info.IsDir()
	case strings.HasPrefix(u, "/uploads/merged/"):
		name := strings.TrimPrefix(u, "/uploads/merged/")
		if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
			return false
		}
		info, err := os.Stat(filepath.Join("uploads", "merged", name))
		return err == nil && !info.IsDir()
	}
	// Legacy rows stored the provider result URL in FailReason. A failed task
	// may instead carry an upstream error string
	// (e.g. "PipelineStatus::DEMUXER_ERROR_COULD_NOT_OPEN") which must never be
	// rendered as a playable video.
	return strings.HasPrefix(u, "http://") ||
		strings.HasPrefix(u, "https://") ||
		strings.HasPrefix(u, "data:")
}

// AdminListVideos lists all generated videos across the installation (merging
// tasks, server-stored video_assets, and Studio history) for moderation.
func AdminListVideos(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	page := pageInfo.GetPage()
	pageSize := pageInfo.GetPageSize()
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 10
	}
	search := strings.ToLower(strings.TrimSpace(c.Query("search")))
	modelFilter := strings.ToLower(strings.TrimSpace(c.Query("model")))

	// Index Studio items for prompt/model/url enrichment and Studio-only records.
	type studioMeta struct {
		ItemID    string
		UserID    int
		Prompt    string
		Model     string
		URLs      []string
		TaskID    string
		CreatedAt int64
	}
	studioByTask := map[string]studioMeta{}
	studioByURL := map[string]studioMeta{}
	var allStudio []studioMeta

	if model.DB.Migrator().HasTable(&model.StudioItem{}) {
		var sRows []model.StudioItem
		_ = model.DB.Order("created_at DESC").Limit(2000).Find(&sRows).Error
		for _, sr := range sRows {
			var payload map[string]interface{}
			if err := common.UnmarshalJsonStr(sr.Payload, &payload); err != nil {
				continue
			}
			mode, _ := payload["mode"].(string)
			if mode != "" && mode != "video" {
				continue
			}
			prompt, _ := payload["prompt"].(string)
			taskID, _ := payload["taskId"].(string)
			modelName := ""
			if settings, ok := payload["settings"].(map[string]interface{}); ok {
				if m, ok := settings["model"].(string); ok {
					modelName = strings.TrimSpace(m)
				}
			}
			var urls []string
			if rawURLs, ok := payload["urls"].([]interface{}); ok {
				for _, u := range rawURLs {
					if s, ok := u.(string); ok && strings.TrimSpace(s) != "" && !strings.HasPrefix(s, "indexeddb:") {
						urls = append(urls, strings.TrimSpace(s))
					}
				}
			}
			meta := studioMeta{
				ItemID:    sr.ItemId,
				UserID:    sr.UserId,
				Prompt:    strings.TrimSpace(prompt),
				Model:     modelName,
				URLs:      urls,
				TaskID:    strings.TrimSpace(taskID),
				CreatedAt: sr.CreatedAt,
			}
			if meta.TaskID != "" {
				studioByTask[meta.TaskID] = meta
			}
			for _, u := range urls {
				studioByURL[u] = meta
			}
			if len(urls) > 0 {
				allStudio = append(allStudio, meta)
			}
		}
	}

	// Index active server-stored VideoAssets by task_id and public URL.
	assetByTask := map[string]model.VideoAsset{}
	assetByURL := map[string]model.VideoAsset{}
	var activeAssets []model.VideoAsset
	if model.DB.Migrator().HasTable(&model.VideoAsset{}) {
		_ = model.DB.Where("deleted = ? AND kind = ?", false, "video").Order("created_at DESC").Limit(2000).Find(&activeAssets).Error
		for _, a := range activeAssets {
			pubURL := fmt.Sprintf("/uploads/videos/%d/%s", a.UserId, a.FileName)
			if strings.TrimSpace(a.TaskId) != "" {
				assetByTask[a.TaskId] = a
			}
			assetByURL[pubURL] = a
		}
	}

	rowsByKey := map[string]*adminVideoRow{}
	usedAssetIDs := map[int64]bool{}
	usedURLs := map[string]bool{}

	// 1. Completed video tasks (covers both Studio & Playground & API)
	if model.DB.Migrator().HasTable(&model.Task{}) {
		var tasks []model.Task
		_ = model.DB.Where("status = ? AND platform NOT IN ?", model.TaskStatusSuccess, []string{"suno", "mj"}).
			Order("created_at DESC").Limit(2000).Find(&tasks).Error
		for i := range tasks {
			tk := &tasks[i]
			resultURL := strings.TrimSpace(tk.GetResultURL())
			upstreamID := strings.TrimSpace(tk.GetUpstreamTaskID())
			asset, hasAsset := assetByTask[upstreamID]
			if !hasAsset && tk.TaskID != "" {
				asset, hasAsset = assetByTask[tk.TaskID]
			}
			if !hasAsset && resultURL != "" {
				asset, hasAsset = assetByURL[resultURL]
			}
			if hasAsset {
				usedAssetIDs[asset.ID] = true
				if resultURL == "" {
					resultURL = fmt.Sprintf("/uploads/videos/%d/%s", asset.UserId, asset.FileName)
				}
			}
			if resultURL == "" {
				// Skip rows whose video URL was permanently deleted
				continue
			}
			if !localVideoURLExists(resultURL) {
				continue
			}
			modelName := strings.TrimSpace(tk.Properties.OriginModelName)
			if modelName == "" {
				modelName = strings.TrimSpace(tk.Properties.UpstreamModelName)
			}
			prompt := extractTaskPrompt(tk)
			studioItemID := ""
			if sm, ok := studioByTask[tk.TaskID]; ok {
				studioItemID = sm.ItemID
				if prompt == "" {
					prompt = sm.Prompt
				}
				if modelName == "" {
					modelName = sm.Model
				}
			} else if sm, ok := studioByURL[resultURL]; ok {
				studioItemID = sm.ItemID
				if prompt == "" {
					prompt = sm.Prompt
				}
				if modelName == "" {
					modelName = sm.Model
				}
			}
			// The storage page lists videos that exist on this server. A
			// successful task that only carries a provider URL (never stored,
			// no Studio entry) is an API result, not storage; keeping it showed
			// month-old rows whose upstream file had long expired.
			if !hasAsset && studioItemID == "" && !isLocalVideoURL(resultURL) {
				continue
			}
			row := &adminVideoRow{
				Key:          "task:" + tk.TaskID,
				AssetID:      asset.ID,
				TaskID:       tk.TaskID,
				StudioItemID: studioItemID,
				UserID:       tk.UserId,
				Prompt:       prompt,
				Model:        modelName,
				VideoURL:     resultURL,
				Size:         asset.Size,
				CreatedAt:    tk.CreatedAt,
				Source:       string(tk.Platform),
			}
			rowsByKey[row.Key] = row
			usedURLs[resultURL] = true
		}
	}

	// 2. Remaining active VideoAssets not linked to an active task row
	for _, a := range activeAssets {
		if usedAssetIDs[a.ID] {
			continue
		}
		pubURL := fmt.Sprintf("/uploads/videos/%d/%s", a.UserId, a.FileName)
		if usedURLs[pubURL] {
			continue
		}
		if !localVideoURLExists(pubURL) {
			continue
		}
		sm := studioByURL[pubURL]
		if sm.ItemID == "" && a.TaskId != "" {
			sm = studioByTask[a.TaskId]
		}
		key := fmt.Sprintf("asset:%d", a.ID)
		rowsByKey[key] = &adminVideoRow{
			Key:          key,
			AssetID:      a.ID,
			TaskID:       a.TaskId,
			StudioItemID: sm.ItemID,
			UserID:       a.UserId,
			Prompt:       sm.Prompt,
			Model:        sm.Model,
			VideoURL:     pubURL,
			Size:         a.Size,
			CreatedAt:    a.CreatedAt,
			Source:       "storage",
		}
		usedURLs[pubURL] = true
	}

	// 3. Studio items that have a video URL not already represented
	for _, sm := range allStudio {
		if len(sm.URLs) == 0 {
			continue
		}
		u := sm.URLs[0]
		if usedURLs[u] {
			continue
		}
		if !localVideoURLExists(u) {
			continue
		}
		key := "studio:" + sm.ItemID
		rowsByKey[key] = &adminVideoRow{
			Key:          key,
			TaskID:       sm.TaskID,
			StudioItemID: sm.ItemID,
			UserID:       sm.UserID,
			Prompt:       sm.Prompt,
			Model:        sm.Model,
			VideoURL:     u,
			CreatedAt:    sm.CreatedAt,
			Source:       "studio",
		}
		usedURLs[u] = true
	}

	// Hydrate usernames in one batch query. Anonymous Discord media is owned
	// by the shared billing account, so its Discord username is provenance and
	// must override the shared site username in this admin-only storage view.
	userIDSet := map[int]bool{}
	taskIDSet := map[string]bool{}
	allRows := make([]*adminVideoRow, 0, len(rowsByKey))
	for _, r := range rowsByKey {
		allRows = append(allRows, r)
		if r.UserID > 0 {
			userIDSet[r.UserID] = true
		}
		if r.TaskID != "" {
			taskIDSet[r.TaskID] = true
		}
	}
	userIDs := make([]int, 0, len(userIDSet))
	for id := range userIDSet {
		userIDs = append(userIDs, id)
	}
	usernameMap, _ := model.GetSiteStatsUsernames(userIDs)
	taskIDs := make([]string, 0, len(taskIDSet))
	for id := range taskIDSet {
		taskIDs = append(taskIDs, id)
	}
	discordUsernameMap, _ := model.DiscordMediaUsernamesByTaskIDs(taskIDs)
	for _, r := range allRows {
		if name := discordUsernameMap[r.TaskID]; name != "" {
			r.Username = name
			continue
		}
		if name := usernameMap[r.UserID]; name != "" {
			r.Username = name
		} else if r.UserID > 0 {
			r.Username = fmt.Sprintf("#%d", r.UserID)
		}
	}

	// Apply search & model filter.
	filtered := make([]*adminVideoRow, 0, len(allRows))
	for _, r := range allRows {
		if modelFilter != "" && !strings.Contains(strings.ToLower(r.Model), modelFilter) {
			continue
		}
		if search != "" {
			haystack := strings.ToLower(r.Username + " " + r.Prompt + " " + r.Model + " " + r.TaskID)
			if !strings.Contains(haystack, search) {
				continue
			}
		}
		filtered = append(filtered, r)
	}

	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].CreatedAt == filtered[j].CreatedAt {
			return filtered[i].Key > filtered[j].Key
		}
		return filtered[i].CreatedAt > filtered[j].CreatedAt
	})

	total := len(filtered)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}

	common.ApiSuccess(c, gin.H{
		"items":     filtered[start:end],
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// AdminDeleteVideo permanently removes a generated video from both disk storage
// (uploads/videos, uploads/merged, watermark proxy cache) and database tables
// (video_assets, studio_items, and tasks result URL).
func AdminDeleteVideo(c *gin.Context) {
	var body struct {
		AssetID      int64  `json:"asset_id"`
		TaskID       string `json:"task_id"`
		StudioItemID string `json:"studio_item_id"`
		UserID       int    `json:"user_id"`
		VideoURL     string `json:"video_url"`
	}
	if err := common.DecodeJson(c.Request.Body, &body); err != nil {
		common.ApiErrorMsg(c, "Invalid request body")
		return
	}

	taskID := strings.TrimSpace(body.TaskID)
	videoURL := strings.TrimSpace(body.VideoURL)
	studioItemID := strings.TrimSpace(body.StudioItemID)
	fileNames := map[string]bool{}

	removeLocalVideoURL := func(rawURL string) {
		u := strings.TrimSpace(rawURL)
		switch {
		case strings.HasPrefix(u, "/uploads/videos/"):
			parts := strings.Split(strings.TrimPrefix(u, "/uploads/videos/"), "/")
			if len(parts) == 2 && !strings.ContainsAny(parts[0], `/\`) && !strings.Contains(parts[0], "..") &&
				!strings.ContainsAny(parts[1], `/\`) && !strings.Contains(parts[1], "..") {
				_ = os.Remove(filepath.Join("uploads", "videos", parts[0], parts[1]))
				fileNames[parts[1]] = true
			}
		case strings.HasPrefix(u, "/uploads/merged/"):
			name := strings.TrimPrefix(u, "/uploads/merged/")
			if name != "" && !strings.ContainsAny(name, `/\`) && !strings.Contains(name, "..") {
				_ = os.Remove(filepath.Join("uploads", "merged", name))
				fileNames[name] = true
			}
		}
	}

	if videoURL != "" {
		removeLocalVideoURL(videoURL)
	}

	// 1. Hard-delete matching VideoAsset rows and their physical files.
	if model.DB.Migrator().HasTable(&model.VideoAsset{}) {
		var assets []model.VideoAsset
		q := model.DB.Model(&model.VideoAsset{})
		condAdded := false
		if body.AssetID > 0 {
			q = q.Or("id = ?", body.AssetID)
			condAdded = true
		}
		if taskID != "" {
			q = q.Or("task_id = ?", taskID)
			condAdded = true
		}
		for fn := range fileNames {
			q = q.Or("file_name = ?", fn)
			condAdded = true
		}
		if condAdded {
			_ = q.Find(&assets).Error
			for _, a := range assets {
				_ = os.Remove(filepath.Join("uploads", "videos", fmt.Sprint(a.UserId), a.FileName))
				_ = os.Remove(filepath.Join("uploads", "merged", a.FileName))
				fileNames[a.FileName] = true
				_ = model.DB.Unscoped().Delete(&model.VideoAsset{}, a.ID).Error
			}
		}
	}

	// 2. Purge matching task record(s) and watermark proxy cache.
	if taskID != "" && model.DB.Migrator().HasTable(&model.Task{}) {
		_ = os.Remove(service.WatermarkedProxyCachePath(taskID))
		var tasks []model.Task
		_ = model.DB.Where("task_id = ?", taskID).Find(&tasks).Error
		for i := range tasks {
			tk := &tasks[i]
			if ru := strings.TrimSpace(tk.GetResultURL()); ru != "" {
				removeLocalVideoURL(ru)
			}
			_ = model.DB.Unscoped().Delete(&model.Task{}, tk.ID).Error
		}
	}

	// 3. Purge matching StudioItem rows from DB so it disappears from user's history too.
	if model.DB.Migrator().HasTable(&model.StudioItem{}) {
		if studioItemID != "" {
			q := model.DB.Where("item_id = ?", studioItemID)
			if body.UserID > 0 {
				q = q.Where("user_id = ?", body.UserID)
			}
			_ = q.Delete(&model.StudioItem{}).Error
		}
		if body.UserID > 0 {
			for fn := range fileNames {
				_ = model.DB.Where("user_id = ? AND payload LIKE ?", body.UserID, "%"+fn+"%").Delete(&model.StudioItem{}).Error
			}
			if taskID != "" {
				_ = model.DB.Where("user_id = ? AND payload LIKE ?", body.UserID, "%"+taskID+"%").Delete(&model.StudioItem{}).Error
			}
		}
	}

	recordManageAudit(c, "video.admin_delete", map[string]interface{}{
		"asset_id":       body.AssetID,
		"task_id":        taskID,
		"studio_item_id": studioItemID,
		"user_id":        body.UserID,
		"video_url":      videoURL,
	})
	common.ApiSuccess(c, gin.H{"deleted": true})
}
