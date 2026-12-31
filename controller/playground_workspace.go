package controller

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	playgroundWorkspacesRootDir       = "uploads/playground_workspaces"
	playgroundDownloadsRootDir        = "uploads/playground_downloads"
	playgroundArtifactIdleDays        = 3
	maxPlaygroundUploadBytes          = 50 * 1024 * 1024
	maxPlaygroundChatSaveBytes        = 64 * 1024 * 1024
	maxPlaygroundArtifactRequestBytes = 16 * 1024 * 1024
	// Base64 expands a 50 MiB download by roughly 4/3; leave room for JSON fields.
	maxPlaygroundDownloadRequestBytes = 72 * 1024 * 1024
)

var (
	safePlaygroundIDRe        = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	playgroundDownloadQuotaMu sync.Mutex
)

func decodePlaygroundJSONBody(c *gin.Context, dst any, limit int64) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	if err := common.DecodeJson(c.Request.Body, dst); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			playgroundExecutionError(c, http.StatusRequestEntityTooLarge, "sandbox_payload_too_large", "Request payload is too large.")
			return false
		}
		message := "invalid JSON request"
		if _, execution := dst.(*executePlaygroundCodeRequest); execution {
			message = "invalid code execution request"
		}
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_request", message)
		return false
	}
	return true
}

func respondPlaygroundExecutionError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSandboxDisabled):
		playgroundExecutionError(c, http.StatusForbidden, "sandbox_disabled", "Code execution is disabled by the administrator.")
	case errors.Is(err, service.ErrSandboxBusy):
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_busy", "The sandbox is busy. Try again later.")
	case errors.Is(err, service.ErrSandboxWorkspaceFull):
		playgroundExecutionError(c, http.StatusRequestEntityTooLarge, "sandbox_workspace_full", "Sandbox storage is full. Free space or start a new chat.")
	case errors.Is(err, service.ErrSandboxWorkspaceUnavailable):
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_workspace_unavailable", "The sandbox workspace is unavailable. Ask an administrator to check storage and permissions.")
	case errors.Is(err, service.ErrSandboxArtifactInvalid):
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_artifact", "The artifact project or request is invalid.")
	case errors.Is(err, service.ErrSandboxResourceLimitInvalid):
		common.SysError("playground sandbox resource configuration invalid: " + err.Error())
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_configuration_invalid", "The sandbox resource limits are misconfigured. Ask an administrator to review them.")
	default:
		common.SysError("playground sandbox unavailable: " + err.Error())
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_unavailable", "OS isolation is required. Ask an administrator to check the sandbox worker.")
	}
}

func sanitizePlaygroundID(raw string) string {
	if !safePlaygroundIDRe.MatchString(raw) {
		return ""
	}
	return raw
}

func sanitizePlaygroundFilename(name string) string {
	trimmed := strings.TrimSpace(name)
	// Support both forward and backward slashes from Windows/Unix clients
	trimmed = strings.ReplaceAll(trimmed, "\\", "/")
	base := filepath.Base(trimmed)
	if base == "" || base == "." || base == "/" {
		return "file.txt"
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	cleanPart := func(s string) string {
		s = strings.ReplaceAll(s, "..", "_")
		return strings.Map(func(r rune) rune {
			if r == '/' || r == '\\' || r < 0x20 || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
				return '_'
			}
			return r
		}, s)
	}
	stem = strings.TrimSpace(cleanPart(stem))
	ext = strings.TrimSpace(cleanPart(ext))
	if stem == "" && ext == "" {
		return "file.txt"
	}
	if stem == "" {
		stem = "file"
	}
	result := stem + ext
	if len(result) > 180 {
		maxStem := 180 - len(ext)
		if maxStem < 1 {
			maxStem = 1
		}
		if len(stem) > maxStem {
			stem = stem[:maxStem]
		}
		result = stem + ext
	}
	return result
}

func formatContentDispositionAttachment(filename string) string {
	safe := sanitizePlaygroundFilename(filename)
	var asciiBuf strings.Builder
	for _, r := range safe {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' && r != ';' {
			asciiBuf.WriteRune(r)
		} else {
			asciiBuf.WriteByte('_')
		}
	}
	asciiName := strings.TrimSpace(asciiBuf.String())
	if asciiName == "" {
		asciiName = "download"
	}
	encoded := url.PathEscape(safe)
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, asciiName, encoded)
}

func playgroundWorkspacePath(userId int, chatUUID string) string {
	safeChat := sanitizePlaygroundID(chatUUID)
	if safeChat == "" || userId <= 0 {
		return ""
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
	if !decodePlaygroundJSONBody(c, &req, maxPlaygroundChatSaveBytes) {
		return
	}
	chatUUID := sanitizePlaygroundID(req.ChatUUID)
	if req.ChatUUID == "" {
		chatUUID = model.GenerateShortPlaygroundID(12)
	} else if chatUUID == "" {
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_request", "invalid chat_uuid")
		return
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
		"chat_uuid":  chat.ChatUUID,
		"share_id":   chat.ShareId,
		"share_url":  "/artifacts/" + chat.ShareId,
		"updated_at": chat.UpdatedAt,
	})
}

func DeletePlaygroundChat(c *gin.Context) {
	userId := c.GetInt("id")
	chatUUID := sanitizePlaygroundID(c.Param("chat_uuid"))
	if chatUUID == "" || userId <= 0 {
		common.ApiErrorMsg(c, "chat_uuid is required")
		return
	}
	path := playgroundWorkspacePath(userId, chatUUID)
	release, err := service.LockSandboxWorkspace(c.Request.Context(), path)
	if err != nil {
		common.ApiErrorMsg(c, "workspace is unavailable")
		return
	}
	defer release()
	downloadPaths, err := model.DeletePlaygroundChatPermanently(userId, chatUUID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for _, p := range downloadPaths {
		_ = os.Remove(p)
	}
	if err := service.RemoveSandboxWorkspace(path); err != nil {
		common.SysError("playground workspace cleanup failed: " + err.Error())
	}
	common.ApiSuccess(c, gin.H{"deleted": true, "chat_uuid": chatUUID})
}

// UploadPlaygroundWorkspaceFile saves an uploaded document/binary into the
// user's Playground session workspace AND extracts its readable text purely in
// Go (supporting DOCX, DOC, PDF, PPTX, PPT, XLSX, XLS, ODT, ODS, ODP, PSD,
// RTF, EPUB, CSV, SQL, code, and text files).
func UploadPlaygroundWorkspaceFile(c *gin.Context) {
	userId := c.GetInt("id")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPlaygroundUploadBytes+1024*1024)
	rawChat := c.PostForm("chat_uuid")
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	chatUUID := sanitizePlaygroundID(rawChat)
	if rawChat == "" {
		chatUUID = "default"
	}
	if chatUUID == "" || userId <= 0 {
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_request", "invalid chat_uuid")
		return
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
	release, err := service.LockSandboxWorkspace(c.Request.Context(), workspaceDir)
	if err != nil {
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_workspace_unavailable", "Sandbox workspace is unavailable.")
		return
	}
	defer release()

	src, err := fileHeader.Open()
	if err != nil {
		common.SysError("playground upload could not open multipart file: " + err.Error())
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_upload", "Uploaded file could not be read.")
		return
	}
	defer func() { _ = src.Close() }()

	data, err := io.ReadAll(io.LimitReader(src, maxPlaygroundUploadBytes+1))
	if err != nil {
		common.SysError("playground upload read failed: " + err.Error())
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_upload", "Uploaded file could not be read.")
		return
	}
	if int64(len(data)) > maxPlaygroundUploadBytes {
		common.ApiErrorMsg(c, "file exceeds maximum 50 MB upload size")
		return
	}

	rawFilename := strings.TrimSpace(c.PostForm("filename"))
	if rawFilename == "" {
		rawFilename = fileHeader.Filename
	}
	safeName := sanitizePlaygroundFilename(rawFilename)
	if err := service.WriteSandboxWorkspaceFile(workspaceDir, safeName, data, maxContainerBytes); err != nil {
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_workspace_unavailable", "Workspace upload was refused: invalid file or storage limit.")
		return
	}

	rich, extractErr := service.ExtractDocumentRich(safeName, data)
	kind := "binary"
	extractedText := ""
	truncated := false
	var extractedImages []service.ExtractedDocumentImage
	if rich != nil {
		kind = rich.Kind
		extractedText = rich.Text
		truncated = rich.Truncated
		extractedImages = rich.Images
	}
	if extractErr != nil {
		extractedText = fmt.Sprintf("[Uploaded file %s (%d bytes) saved to workspace at /workspace/%s; preview extraction note: %s]", safeName, len(data), safeName, extractErr.Error())
	}

	common.ApiSuccess(c, gin.H{
		"filename":       safeName,
		"size":           len(data),
		"kind":           kind,
		"workspace_path": safeName,
		"extracted_text": extractedText,
		"truncated":      truncated,
		"images":         extractedImages,
	})
}

type executePlaygroundCodeRequest struct {
	ChatUUID   string            `json:"chat_uuid"`
	Language   string            `json:"language"`
	Code       string            `json:"code"`
	WasmBase64 string            `json:"wasm_base64"`
	Env        map[string]string `json:"env"`
}

// Keep the dashboard envelope for older clients. Never forward an OS path,
// worker stderr or broker error into the tool transcript.
func playgroundExecutionError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{
		"success": false,
		"message": message,
		"error":   gin.H{"code": code, "message": message},
	})
}

func ExecutePlaygroundCode(c *gin.Context) {
	userId := c.GetInt("id")
	var req executePlaygroundCodeRequest
	if !decodePlaygroundJSONBody(c, &req, maxPlaygroundArtifactRequestBytes) {
		return
	}
	chatUUID := sanitizePlaygroundID(req.ChatUUID)
	if req.ChatUUID == "" {
		chatUUID = "default"
	}
	if chatUUID == "" || userId <= 0 {
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_request", "invalid chat_uuid")
		return
	}

	// Reject a disabled sandbox before creating any workspace directory, so a
	// request that cannot run leaves no storage side effect behind.
	if !operation_setting.GetPlaygroundSetting().CodeExecutionEnabled {
		playgroundExecutionError(c, http.StatusForbidden, "sandbox_disabled", "Code execution is disabled by the administrator.")
		return
	}

	workspaceDir := playgroundWorkspacePath(userId, chatUUID)
	res, err := service.ExecutePlaygroundCode(c.Request.Context(), service.SandboxExecRequest{
		UserID:       userId,
		ChatUUID:     chatUUID,
		Language:     req.Language,
		Code:         req.Code,
		WasmBase64:   req.WasmBase64,
		WorkspaceDir: workspaceDir,
		Env:          req.Env,
	})
	if err != nil {
		respondPlaygroundExecutionError(c, err)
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
	if !decodePlaygroundJSONBody(c, &req, maxPlaygroundDownloadRequestBytes) {
		return
	}
	chatUUID := sanitizePlaygroundID(req.ChatUUID)
	if req.ChatUUID == "" {
		chatUUID = "default"
	}
	if chatUUID == "" || userId <= 0 {
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_request", "invalid chat_uuid")
		return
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
		rel := strings.TrimPrefix(strings.TrimSpace(req.WorkspacePath), "/workspace/")
		if !filepath.IsLocal(rel) || strings.Contains(rel, "\\") || strings.Contains(rel, ":") {
			common.ApiErrorMsg(c, "invalid workspace_path")
			return
		}
		release, lockErr := service.LockSandboxWorkspace(c.Request.Context(), wsDir)
		if lockErr != nil {
			common.ApiErrorMsg(c, "workspace is unavailable")
			return
		}
		data, err = service.ReadSandboxWorkspaceFile(wsDir, rel, maxPlaygroundUploadBytes)
		release()
		if err != nil {
			common.ApiErrorMsg(c, "workspace file is unavailable or exceeds the download limit")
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
	retentionHours := setting.PlaygroundDownloadsRetentionHr
	if retentionHours <= 0 {
		retentionHours = 72
	}

	// Serialize quota check, file publication and metadata insert in this
	// process. Multi-instance deployments still need a shared quota/lock store.
	playgroundDownloadQuotaMu.Lock()
	defer playgroundDownloadQuotaMu.Unlock()

	usedBytes, err := model.GetTotalPlaygroundDownloadBytes()
	if err != nil {
		common.SysError("playground download quota lookup failed: " + err.Error())
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_download_unavailable", "Download storage is unavailable.")
		return
	}
	if usedBytes+int64(len(data)) > maxGlobalBytes {
		common.ApiErrorMsg(c, "global playground downloads storage quota reached")
		return
	}

	fileUUID := model.GenerateShortPlaygroundID(12)
	userDir := filepath.Join(playgroundDownloadsRootDir, strconv.Itoa(userId))
	if err := service.EnsureWritableStorageDir(userDir); err != nil {
		common.SysError("playground download storage unavailable: " + err.Error())
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_workspace_unavailable", "Download storage is unavailable.")
		return
	}
	storagePath := filepath.Join(userDir, fileUUID+"_"+safeName)
	if err := os.WriteFile(storagePath, data, 0o644); err != nil {
		common.SysError("playground download write failed: " + err.Error())
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_workspace_unavailable", "Download could not be stored.")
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
		common.SysError("playground download metadata create failed: " + err.Error())
		playgroundExecutionError(c, http.StatusServiceUnavailable, "sandbox_download_unavailable", "Download could not be saved.")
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

func playgroundDownloadPathAllowed(userID int, storagePath string) (string, bool) {
	if userID <= 0 || strings.TrimSpace(storagePath) == "" {
		return "", false
	}
	rootAbs, err := filepath.Abs(playgroundDownloadsRootDir)
	if err != nil {
		return "", false
	}
	pathAbs, err := filepath.Abs(storagePath)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(rootAbs, pathAbs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 || parts[0] != strconv.Itoa(userID) {
		return "", false
	}
	return filepath.Join(parts[1:]...), true
}

func DownloadPlaygroundFile(c *gin.Context) {
	userId := c.GetInt("id")
	fileUUID := sanitizePlaygroundID(c.Param("file_uuid"))
	if fileUUID == "" || userId <= 0 {
		c.Status(http.StatusBadRequest)
		return
	}
	rec, err := model.GetPlaygroundDownloadFileByUUID(fileUUID)
	if err != nil || rec.UserId != userId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "file not found or expired"})
		return
	}
	if rec.ExpiresAt > 0 && time.Now().Unix() >= rec.ExpiresAt {
		c.JSON(http.StatusGone, gin.H{"success": false, "message": "file has expired"})
		return
	}
	storagePath, allowed := playgroundDownloadPathAllowed(userId, rec.StoragePath)
	if !allowed {
		common.SysError("playground download path outside user storage: user=" + strconv.Itoa(userId) + " file=" + rec.FileUUID)
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "file not found or expired"})
		return
	}
	file, err := os.OpenInRoot(filepath.Join(playgroundDownloadsRootDir, strconv.Itoa(userId)), storagePath)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "file no longer exists on server"})
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "file no longer exists on server"})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Content-Disposition", formatContentDispositionAttachment(rec.Filename))
	c.Header("Content-Type", "application/octet-stream")
	http.ServeContent(c.Writer, c.Request, rec.Filename, info.ModTime(), file)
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
	c.Header("Content-Disposition", formatContentDispositionAttachment(zipName))
	c.Data(http.StatusOK, "application/zip", buf.Bytes())
}

// GetPublicPlaygroundArtifact serves a publicly shareable Artifact preview bundle
// at /api/public/artifacts/:share_id and refreshes its 3-day idle activity timer.
func GetPublicPlaygroundArtifact(c *gin.Context) {
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
	c.Header("Pragma", "no-cache")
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
	active, touchErr := model.TouchPlaygroundChatArtifact(chat.Id)
	if touchErr != nil {
		common.ApiError(c, touchErr)
		return
	}
	if !active {
		c.JSON(http.StatusGone, gin.H{"success": false, "message": "artifact expired after 3 days of inactivity"})
		return
	}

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

type renderPlaygroundArtifactRequest struct {
	ChatUUID string            `json:"chat_uuid"`
	Files    map[string]string `json:"files"`
	Env      map[string]string `json:"env"`
	Entry    string            `json:"entry"`
	Method   string            `json:"method"`
	Path     string            `json:"path"`
	Query    map[string]string `json:"query"`
	Body     map[string]string `json:"body"`
}

// RenderPlaygroundArtifact executes server-side Artifact projects (PHP, Python,
// Go, Ruby, Lua, SQL, Node/JS) inside the isolated sandbox and returns rendered HTML/output.
func RenderPlaygroundArtifact(c *gin.Context) {
	userId := c.GetInt("id")
	var req renderPlaygroundArtifactRequest
	if !decodePlaygroundJSONBody(c, &req, maxPlaygroundArtifactRequestBytes) {
		return
	}
	chatUUID := sanitizePlaygroundID(req.ChatUUID)
	if req.ChatUUID == "" {
		chatUUID = "default"
	}
	if chatUUID == "" || userId <= 0 {
		playgroundExecutionError(c, http.StatusBadRequest, "sandbox_invalid_request", "invalid chat_uuid")
		return
	}
	res, err := service.RenderPlaygroundArtifact(
		c.Request.Context(),
		playgroundWorkspacePath(userId, chatUUID),
		req.Files,
		req.Env,
		req.Entry,
		service.RenderArtifactOptions{
			Method: req.Method,
			Path:   req.Path,
			Query:  req.Query,
			Body:   req.Body,
		},
	)
	if err != nil {
		respondPlaygroundExecutionError(c, err)
		return
	}
	common.ApiSuccess(c, res)
}

// RenderPublicPlaygroundArtifact executes a shared server-side Artifact (e.g. PHP)
// in an isolated sandbox for the public /artifacts/:share_id page.
func RenderPublicPlaygroundArtifact(c *gin.Context) {
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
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
	var req struct {
		Entry  string            `json:"entry"`
		Method string            `json:"method"`
		Path   string            `json:"path"`
		Query  map[string]string `json:"query"`
		Body   map[string]string `json:"body"`
	}
	if !decodePlaygroundJSONBody(c, &req, maxPlaygroundArtifactRequestBytes) {
		return
	}

	active, touchErr := model.TouchPlaygroundChatArtifact(chat.Id)
	if touchErr != nil {
		common.ApiError(c, touchErr)
		return
	}
	if !active {
		c.JSON(http.StatusGone, gin.H{"success": false, "message": "artifact expired after 3 days of inactivity"})
		return
	}

	files := map[string]string{}
	env := map[string]string{}
	_ = common.UnmarshalJsonStr(chat.ArtifactFilesJSON, &files)
	if strings.TrimSpace(chat.ArtifactEnvJSON) != "" {
		_ = common.UnmarshalJsonStr(chat.ArtifactEnvJSON, &env)
	}
	res, err := service.RenderPlaygroundArtifact(
		c.Request.Context(),
		playgroundWorkspacePath(chat.UserId, chat.ChatUUID),
		files,
		env,
		req.Entry,
		service.RenderArtifactOptions{
			Method: req.Method,
			Path:   req.Path,
			Query:  req.Query,
			Body:   req.Body,
		},
	)
	if err != nil {
		respondPlaygroundExecutionError(c, err)
		return
	}
	common.ApiSuccess(c, res)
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
			path := playgroundWorkspacePath(ch.UserId, ch.ChatUUID)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			release, err := service.LockSandboxWorkspace(ctx, path)
			if err == nil {
				cleared, clearErr := model.ClearStalePlaygroundArtifacts(ch.Id, idleCutoff)
				if clearErr == nil && cleared {
					if removeErr := service.RemoveSandboxWorkspace(path); removeErr != nil {
						common.SysError("playground artifact workspace cleanup failed: " + removeErr.Error())
					}
				}
				release()
			}
			cancel()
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
