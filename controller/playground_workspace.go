package controller

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	playgroundWorkspacesRootDir = "uploads/playground_workspaces"
	playgroundDownloadsRootDir  = "uploads/playground_downloads"
	playgroundArtifactIdleDays  = 3
	maxPlaygroundUploadBytes    = 50 * 1024 * 1024
)

var safePlaygroundIDRe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

func sanitizePlaygroundID(raw string) string {
	clean := safePlaygroundIDRe.ReplaceAllString(strings.TrimSpace(raw), "")
	if len(clean) > 64 {
		clean = clean[:64]
	}
	return clean
}

func sanitizePlaygroundFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	base = strings.ReplaceAll(base, "..", "_")
	base = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 0x20 || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, base)
	if base == "" || base == "." {
		return "file.txt"
	}
	return base
}

func playgroundWorkspacePath(userId int, chatUUID string) string {
	safeChat := sanitizePlaygroundID(chatUUID)
	if safeChat == "" {
		safeChat = "default"
	}
	return filepath.Join(playgroundWorkspacesRootDir, fmt.Sprintf("%d", userId), safeChat)
}

func ListPlaygroundChats(c *gin.Context) {
	userId := c.GetInt("id")
	chats, err := model.ListPlaygroundChatsByUser(userId, 100)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, chats)
}

func GetPlaygroundChat(c *gin.Context) {
	userId := c.GetInt("id")
	chatUUID := sanitizePlaygroundID(c.Param("chat_uuid"))
	if chatUUID == "" {
		common.ApiErrorMsg(c, "chat_uuid is required")
		return
	}
	chat, err := model.GetPlaygroundChatByUUID(userId, chatUUID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "chat not found"})
			return
		}
		common.ApiError(c, err)
		return
	}
	model.TouchPlaygroundChatLastAccessed(chat.Id)
	common.ApiSuccess(c, chat)
}

type savePlaygroundChatRequest struct {
	ChatUUID          string `json:"chat_uuid"`
	Title             string `json:"title"`
	Model             string `json:"model"`
	MessagesJSON      string `json:"messages_json"`
	ArtifactFilesJSON string `json:"artifact_files_json"`
	ArtifactEnvJSON   string `json:"artifact_env_json"`
}

func SavePlaygroundChat(c *gin.Context) {
	userId := c.GetInt("id")
	var req savePlaygroundChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid chat payload")
		return
	}
	chatUUID := sanitizePlaygroundID(req.ChatUUID)
	if chatUUID == "" {
		chatUUID = model.GenerateShortPlaygroundID(12)
	}
	title := strings.TrimSpace(req.Title)
	if len(title) > 200 {
		title = title[:200]
	}

	chat := &model.PlaygroundChat{
		UserId:            userId,
		ChatUUID:          chatUUID,
		Title:             title,
		Model:             strings.TrimSpace(req.Model),
		MessagesJSON:      req.MessagesJSON,
		ArtifactFilesJSON: req.ArtifactFilesJSON,
		ArtifactEnvJSON:   req.ArtifactEnvJSON,
	}
	if err := model.UpsertPlaygroundChat(chat); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"chat_uuid": chat.ChatUUID,
		"share_id":  chat.ShareId,
		"share_url": "/artifacts/" + chat.ShareId,
		"updated_at": chat.UpdatedAt,
	})
}

func DeletePlaygroundChat(c *gin.Context) {
	userId := c.GetInt("id")
	chatUUID := sanitizePlaygroundID(c.Param("chat_uuid"))
	if chatUUID == "" {
		common.ApiErrorMsg(c, "chat_uuid is required")
		return
	}
	downloadPaths, err := model.DeletePlaygroundChatPermanently(userId, chatUUID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for _, p := range downloadPaths {
		_ = os.Remove(p)
	}
	_ = os.RemoveAll(playgroundWorkspacePath(userId, chatUUID))
	common.ApiSuccess(c, gin.H{"deleted": true, "chat_uuid": chatUUID})
}

// UploadPlaygroundWorkspaceFile saves an uploaded document/binary into the
// user's Playground session workspace AND extracts its readable text purely in
// Go (supporting DOCX, DOC, PDF, PPTX, PPT, XLSX, XLS, ODT, ODS, ODP, PSD,
// RTF, EPUB, CSV, SQL, code, and text files).
func UploadPlaygroundWorkspaceFile(c *gin.Context) {
	userId := c.GetInt("id")
	chatUUID := sanitizePlaygroundID(c.PostForm("chat_uuid"))
	if chatUUID == "" {
		chatUUID = "default"
	}

	fileHeader, err := c.FormFile("file")
	if err != nil || fileHeader == nil {
		common.ApiErrorMsg(c, "file is required")
		return
	}
	if fileHeader.Size > maxPlaygroundUploadBytes {
		common.ApiErrorMsg(c, "file exceeds maximum 50 MB upload size")
		return
	}

	setting := operation_setting.GetPlaygroundSetting()
	maxContainerBytes := int64(setting.CodeExecPerContainerStorageMB) * 1024 * 1024
	if maxContainerBytes <= 0 {
		maxContainerBytes = 128 * 1024 * 1024
	}

	workspaceDir := playgroundWorkspacePath(userId, chatUUID)
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		common.ApiError(c, err)
		return
	}

	src, err := fileHeader.Open()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	defer func() { _ = src.Close() }()

	data, err := io.ReadAll(io.LimitReader(src, maxPlaygroundUploadBytes+1))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if int64(len(data)) > maxPlaygroundUploadBytes {
		common.ApiErrorMsg(c, "file exceeds maximum 50 MB upload size")
		return
	}

	var curSize int64
	_ = filepath.Walk(workspaceDir, func(_ string, info os.FileInfo, wErr error) error {
		if wErr == nil && info != nil && !info.IsDir() {
			curSize += info.Size()
		}
		return nil
	})
	if curSize+int64(len(data)) > maxContainerBytes {
		common.ApiErrorMsg(c, fmt.Sprintf("session workspace storage limit exceeded (%d MB)", setting.CodeExecPerContainerStorageMB))
		return
	}

	safeName := sanitizePlaygroundFilename(fileHeader.Filename)
	dstPath := filepath.Join(workspaceDir, safeName)
	if err := os.WriteFile(dstPath, data, 0o644); err != nil {
		common.ApiError(c, err)
		return
	}

	kind, extractedText, truncated, extractErr := service.ExtractDocumentText(safeName, data)
	if extractErr != nil {
		extractedText = fmt.Sprintf("[Uploaded file %s (%d bytes) saved to workspace; preview extraction note: %s]", safeName, len(data), extractErr.Error())
	}

	common.ApiSuccess(c, gin.H{
		"filename":       safeName,
		"size":           len(data),
		"kind":           kind,
		"workspace_path": safeName,
		"extracted_text": extractedText,
		"truncated":      truncated,
	})
}

type executePlaygroundCodeRequest struct {
	ChatUUID   string            `json:"chat_uuid"`
	Language   string            `json:"language"`
	Code       string            `json:"code"`
	WasmBase64 string            `json:"wasm_base64"`
	Env        map[string]string `json:"env"`
}

func ExecutePlaygroundCode(c *gin.Context) {
	userId := c.GetInt("id")
	var req executePlaygroundCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid code execution request")
		return
	}
	chatUUID := sanitizePlaygroundID(req.ChatUUID)
	if chatUUID == "" {
		chatUUID = "default"
	}

	res, err := service.ExecutePlaygroundCode(c.Request.Context(), service.SandboxExecRequest{
		UserID:       userId,
		ChatUUID:     chatUUID,
		Language:     req.Language,
		Code:         req.Code,
		WasmBase64:   req.WasmBase64,
		WorkspaceDir: playgroundWorkspacePath(userId, chatUUID),
		Env:          req.Env,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	common.ApiSuccess(c, res)
}

type createPlaygroundDownloadRequest struct {
	ChatUUID      string            `json:"chat_uuid"`
	Filename      string            `json:"filename"`
	Content       string            `json:"content"`
	ContentBase64 string            `json:"content_base64"`
	WorkspacePath string            `json:"workspace_path"`
	ZipFiles      map[string]string `json:"zip_files"`
	MimeType      string            `json:"mime_type"`
}

// CreatePlaygroundDownloadFile creates a downloadable file or ZIP package in
// uploads/playground_downloads/<user_id>/ for Claude-style inline download cards.
func CreatePlaygroundDownloadFile(c *gin.Context) {
	userId := c.GetInt("id")
	var req createPlaygroundDownloadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid download file request")
		return
	}
	chatUUID := sanitizePlaygroundID(req.ChatUUID)
	if chatUUID == "" {
		chatUUID = "default"
	}

	safeName := sanitizePlaygroundFilename(req.Filename)
	var data []byte
	var err error

	switch {
	case len(req.ZipFiles) > 0:
		if !strings.HasSuffix(strings.ToLower(safeName), ".zip") {
			safeName += ".zip"
		}
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for path, fileContent := range req.ZipFiles {
			cleanEntry := strings.TrimLeft(filepath.ToSlash(filepath.Clean(path)), "/")
			if cleanEntry == "" || cleanEntry == "." || strings.HasPrefix(cleanEntry, "..") {
				continue
			}
			w, wErr := zw.Create(cleanEntry)
			if wErr != nil {
				continue
			}
			_, _ = w.Write([]byte(fileContent))
		}
		_ = zw.Close()
		data = buf.Bytes()
	case strings.TrimSpace(req.WorkspacePath) != "":
		wsDir := playgroundWorkspacePath(userId, chatUUID)
		rel := filepath.Clean(strings.TrimPrefix(strings.TrimSpace(req.WorkspacePath), "/"))
		if strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			common.ApiErrorMsg(c, "invalid workspace_path")
			return
		}
		data, err = os.ReadFile(filepath.Join(wsDir, rel))
		if err != nil {
			common.ApiErrorMsg(c, "workspace file not found: "+rel)
			return
		}
		if strings.TrimSpace(req.Filename) == "" {
			safeName = sanitizePlaygroundFilename(rel)
		}
	case strings.TrimSpace(req.ContentBase64) != "":
		data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(req.ContentBase64))
		if err != nil {
			common.ApiErrorMsg(c, "invalid content_base64")
			return
		}
	default:
		data = []byte(req.Content)
	}

	if len(data) == 0 {
		common.ApiErrorMsg(c, "file content is empty")
		return
	}
	if len(data) > maxPlaygroundUploadBytes {
		common.ApiErrorMsg(c, "generated download exceeds 50 MB limit")
		return
	}

	setting := operation_setting.GetPlaygroundSetting()
	maxGlobalGB := setting.PlaygroundDownloadsMaxGlobalGB
	if maxGlobalGB <= 0 {
		maxGlobalGB = 20
	}
	maxGlobalBytes := int64(maxGlobalGB * 1024 * 1024 * 1024)
	usedBytes, _ := model.GetTotalPlaygroundDownloadBytes()
	if usedBytes+int64(len(data)) > maxGlobalBytes {
		common.ApiErrorMsg(c, "global playground downloads storage quota reached")
		return
	}

	retentionHours := setting.PlaygroundDownloadsRetentionHr
	if retentionHours <= 0 {
		retentionHours = 72
	}

	fileUUID := model.GenerateShortPlaygroundID(12)
	userDir := filepath.Join(playgroundDownloadsRootDir, fmt.Sprintf("%d", userId))
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		common.ApiError(c, err)
		return
	}
	storagePath := filepath.Join(userDir, fileUUID+"_"+safeName)
	if err := os.WriteFile(storagePath, data, 0o644); err != nil {
		common.ApiError(c, err)
		return
	}

	mimeType := strings.TrimSpace(req.MimeType)
	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(safeName))
		if mimeType == "" {
			mimeType = http.DetectContentType(data)
		}
	}

	now := time.Now().Unix()
	record := &model.PlaygroundDownloadFile{
		UserId:      userId,
		ChatUUID:    chatUUID,
		FileUUID:    fileUUID,
		Filename:    safeName,
		StoragePath: storagePath,
		SizeBytes:   int64(len(data)),
		MimeType:    mimeType,
		ExpiresAt:   now + int64(retentionHours)*3600,
		CreatedAt:   now,
	}
	if err := model.CreatePlaygroundDownloadFile(record); err != nil {
		_ = os.Remove(storagePath)
		common.ApiError(c, err)
		return
	}

	common.ApiSuccess(c, gin.H{
		"file_uuid":    record.FileUUID,
		"filename":     record.Filename,
		"size_bytes":   record.SizeBytes,
		"mime_type":    record.MimeType,
		"download_url": "/api/playground/downloads/" + record.FileUUID,
		"expires_at":   record.ExpiresAt,
	})
}

func DownloadPlaygroundFile(c *gin.Context) {
	fileUUID := sanitizePlaygroundID(c.Param("file_uuid"))
	if fileUUID == "" {
		c.Status(http.StatusBadRequest)
		return
	}
	rec, err := model.GetPlaygroundDownloadFileByUUID(fileUUID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "file not found or expired"})
		return
	}
	if rec.ExpiresAt > 0 && time.Now().Unix() > rec.ExpiresAt {
		c.JSON(http.StatusGone, gin.H{"success": false, "message": "file has expired"})
		return
	}
	if _, err := os.Stat(rec.StoragePath); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "file no longer exists on server"})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitizePlaygroundFilename(rec.Filename)))
	if rec.MimeType != "" {
		c.Header("Content-Type", rec.MimeType)
	}
	c.File(rec.StoragePath)
}

func DownloadPlaygroundArtifactZip(c *gin.Context) {
	userId := c.GetInt("id")
	chatUUID := sanitizePlaygroundID(c.Param("chat_uuid"))
	chat, err := model.GetPlaygroundChatByUUID(userId, chatUUID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "chat not found"})
		return
	}
	files := map[string]string{}
	if strings.TrimSpace(chat.ArtifactFilesJSON) != "" {
		_ = common.UnmarshalJsonStr(chat.ArtifactFilesJSON, &files)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for path, content := range files {
		cleanEntry := strings.TrimLeft(filepath.ToSlash(filepath.Clean(path)), "/")
		if cleanEntry == "" || cleanEntry == "." || strings.HasPrefix(cleanEntry, "..") {
			continue
		}
		if w, err := zw.Create(cleanEntry); err == nil {
			_, _ = w.Write([]byte(content))
		}
	}
	_ = zw.Close()

	zipName := sanitizePlaygroundFilename(chat.Title)
	if zipName == "" || zipName == "file.txt" {
		zipName = "artifact-" + chatUUID
	}
	if !strings.HasSuffix(strings.ToLower(zipName), ".zip") {
		zipName += ".zip"
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, zipName))
	c.Data(http.StatusOK, "application/zip", buf.Bytes())
}

// GetPublicPlaygroundArtifact serves a publicly shareable Artifact preview bundle
// at /api/public/artifacts/:share_id and refreshes its 3-day idle activity timer.
func GetPublicPlaygroundArtifact(c *gin.Context) {
	shareId := sanitizePlaygroundID(c.Param("share_id"))
	if shareId == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "artifact not found"})
		return
	}
	chat, err := model.GetPlaygroundChatByShareId(shareId)
	if err != nil || strings.TrimSpace(chat.ArtifactFilesJSON) == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "artifact not found or expired"})
		return
	}
	idleCutoff := time.Now().Add(-playgroundArtifactIdleDays * 24 * time.Hour).Unix()
	if chat.LastAccessedAt > 0 && chat.LastAccessedAt < idleCutoff {
		c.JSON(http.StatusGone, gin.H{"success": false, "message": "artifact expired after 3 days of inactivity"})
		return
	}
	model.TouchPlaygroundChatLastAccessed(chat.Id)

	files := map[string]string{}
	env := map[string]string{}
	_ = common.UnmarshalJsonStr(chat.ArtifactFilesJSON, &files)
	if strings.TrimSpace(chat.ArtifactEnvJSON) != "" {
		_ = common.UnmarshalJsonStr(chat.ArtifactEnvJSON, &env)
	}

	common.ApiSuccess(c, gin.H{
		"title":      chat.Title,
		"share_id":   chat.ShareId,
		"files":      files,
		"env":        env,
		"updated_at": chat.UpdatedAt,
	})
}

// RunPlaygroundCleanupOnce removes expired download files and purges artifacts/share
// links that have had zero opens or activity for 3 days (no email/warning).
func RunPlaygroundCleanupOnce() {
	now := time.Now().Unix()

	// 1. Delete expired downloadable files
	if expired, err := model.PopExpiredPlaygroundDownloads(now); err == nil {
		for _, f := range expired {
			if f.StoragePath != "" {
				_ = os.Remove(f.StoragePath)
			}
		}
	}

	// 2. Purge artifacts idle for > 3 days
	idleCutoff := now - int64(playgroundArtifactIdleDays*24*3600)
	if staleChats, err := model.ListStaleArtifactChats(idleCutoff); err == nil {
		for _, ch := range staleChats {
			_ = model.ClearChatArtifactsByID(ch.Id)
			_ = os.RemoveAll(playgroundWorkspacePath(ch.UserId, ch.ChatUUID))
		}
	}
}

func StartPlaygroundCleanupWorker() {
	go func() {
		time.Sleep(30 * time.Second)
		RunPlaygroundCleanupOnce()
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			RunPlaygroundCleanupOnce()
		}
	}()
}
