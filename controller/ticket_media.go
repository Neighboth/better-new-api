package controller

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

const (
	ticketMediaBaseDir            = "uploads/ticket_medias"
	ticketMediaMaxPerMessageBytes = int64(100 * 1024 * 1024) // 100 MB per message
)

type TicketAttachmentItem struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
	Kind     string `json:"kind"` // "image" | "video" | "audio" | "file"
}

var (
	ticketMediaSafeNameRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
	ticketMediaBlockedExt = map[string]bool{
		".exe": true, ".dll": true, ".bat": true, ".cmd": true, ".msi": true,
		".com": true, ".scr": true, ".vbs": true, ".ps1": true, ".pif": true,
		".jar": true, ".app": true, ".dmg": true, ".deb": true, ".rpm": true,
	}
	ticketMediaImageExt = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
		".webp": true, ".bmp": true, ".avif": true, ".ico": true,
	}
	ticketMediaVideoExt = map[string]bool{
		".mp4": true, ".webm": true, ".mov": true, ".m4v": true,
		".mkv": true, ".avi": true, ".ogv": true, ".flv": true, ".wmv": true,
	}
	ticketMediaAudioExt = map[string]bool{
		".mp3": true, ".wav": true, ".ogg": true, ".m4a": true, ".flac": true, ".aac": true,
	}
)

func classifyTicketAttachmentKind(ext string, mimeType string) string {
	ext = strings.ToLower(ext)
	mt := strings.ToLower(mimeType)
	if ticketMediaImageExt[ext] || strings.HasPrefix(mt, "image/") {
		return "image"
	}
	if ticketMediaVideoExt[ext] || strings.HasPrefix(mt, "video/") {
		return "video"
	}
	if ticketMediaAudioExt[ext] || strings.HasPrefix(mt, "audio/") {
		return "audio"
	}
	return "file"
}

func sanitizeTicketMediaFilename(orig string) string {
	base := filepath.Base(strings.TrimSpace(orig))
	if base == "" || base == "." || base == "/" {
		base = "attachment"
	}
	ext := strings.ToLower(filepath.Ext(base))
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	stem = ticketMediaSafeNameRe.ReplaceAllString(stem, "_")
	stem = strings.Trim(stem, "._-")
	if stem == "" {
		stem = "file"
	}
	if len(stem) > 64 {
		stem = stem[:64]
	}
	return stem + ext
}

func dirTotalSizeBytes(root string) int64 {
	var total int64
	_ = filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

func handleTicketMediaUploadForTicket(c *gin.Context, ticketId int) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, ticketMediaMaxPerMessageBytes+4*1024*1024)
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Uploaded files exceed the 100 MB per-message limit"})
		return
	}

	files := c.Request.MultipartForm.File["files"]
	if len(files) == 0 {
		files = c.Request.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "No files selected"})
		return
	}

	var incomingTotal int64
	for _, fh := range files {
		if fh.Size <= 0 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(fh.Filename))
		if ticketMediaBlockedExt[ext] {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": fmt.Sprintf("File type %s is not permitted", ext)})
			return
		}
		incomingTotal += fh.Size
	}
	if incomingTotal > ticketMediaMaxPerMessageBytes {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Total attachment size per message cannot exceed 100 MB"})
		return
	}

	ts := operation_setting.GetTicketSetting()
	ticketDir := filepath.Join(ticketMediaBaseDir, strconv.Itoa(ticketId))

	if ts.MediaMaxPerTicketMB > 0 {
		perTicketLimit := int64(ts.MediaMaxPerTicketMB * 1024 * 1024)
		usedTicket := dirTotalSizeBytes(ticketDir)
		if usedTicket+incomingTotal > perTicketLimit {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket media storage limit exceeded"})
			return
		}
	}
	if ts.MediaMaxGlobalGB > 0 {
		globalLimit := int64(ts.MediaMaxGlobalGB * 1024 * 1024 * 1024)
		usedGlobal := dirTotalSizeBytes(ticketMediaBaseDir)
		if usedGlobal+incomingTotal > globalLimit {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Global ticket media storage limit exceeded"})
			return
		}
	}

	if err := os.MkdirAll(ticketDir, 0o755); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Failed to prepare media storage directory"})
		return
	}

	uploaded := make([]TicketAttachmentItem, 0, len(files))
	for _, fh := range files {
		if fh.Size <= 0 {
			continue
		}
		safeName := sanitizeTicketMediaFilename(fh.Filename)
		ext := strings.ToLower(filepath.Ext(safeName))
		uniqueID := common.GetUUID()[:12]
		storedName := uniqueID + "_" + safeName
		destPath := filepath.Join(ticketDir, storedName)

		src, err := fh.Open()
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Failed to read uploaded file"})
			return
		}
		dst, err := os.Create(destPath)
		if err != nil {
			_ = src.Close()
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Failed to save uploaded file"})
			return
		}
		written, copyErr := io.Copy(dst, io.LimitReader(src, ticketMediaMaxPerMessageBytes+1))
		_ = src.Close()
		_ = dst.Close()
		if copyErr != nil || written > ticketMediaMaxPerMessageBytes {
			_ = os.Remove(destPath)
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Failed to persist uploaded file"})
			return
		}

		mimeType := fh.Header.Get("Content-Type")
		if mimeType == "" || mimeType == "application/octet-stream" {
			if guessed := mime.TypeByExtension(ext); guessed != "" {
				mimeType = guessed
			}
		}
		uploaded = append(uploaded, TicketAttachmentItem{
			ID:       uniqueID,
			Filename: fh.Filename,
			URL:      fmt.Sprintf("/api/ticket/media/%d/%s", ticketId, storedName),
			MimeType: mimeType,
			Size:     written,
			Kind:     classifyTicketAttachmentKind(ext, mimeType),
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    uploaded,
	})
}

func UploadTicketMedia(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")
	ticketId, err := strconv.Atoi(c.Param("id"))
	if err != nil || ticketId <= 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid ticket ID"})
		return
	}
	ticket, err := model.GetTicketById(ticketId)
	if err != nil || ticket == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	if role < common.RoleAdminUser && ticket.UserId != userId {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Permission denied"})
		return
	}
	handleTicketMediaUploadForTicket(c, ticketId)
}

func UploadGuestTicketMedia(c *gin.Context) {
	sessionKey := strings.TrimSpace(c.Param("sessionKey"))
	if sessionKey == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Missing session key"})
		return
	}
	ticket, err := model.GetTicketBySessionKey(sessionKey)
	if err != nil || ticket == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	handleTicketMediaUploadForTicket(c, ticket.Id)
}

func ServeTicketMedia(c *gin.Context) {
	ticketId, err := strconv.Atoi(c.Param("ticketId"))
	if err != nil || ticketId <= 0 {
		c.Status(http.StatusNotFound)
		return
	}
	rawName := filepath.Base(strings.TrimSpace(c.Param("filename")))
	if rawName == "" || rawName == "." || rawName == ".." || strings.Contains(rawName, "/") || strings.Contains(rawName, "\\") {
		c.Status(http.StatusNotFound)
		return
	}
	target := filepath.Join(ticketMediaBaseDir, strconv.Itoa(ticketId), rawName)
	absRoot, err1 := filepath.Abs(ticketMediaBaseDir)
	absTarget, err2 := filepath.Abs(target)
	if err1 != nil || err2 != nil || !strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) {
		c.Status(http.StatusForbidden)
		return
	}
	info, statErr := os.Stat(absTarget)
	if statErr != nil || info.IsDir() {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "public, max-age=86400")
	c.Header("Accept-Ranges", "bytes")
	c.File(absTarget)
}
