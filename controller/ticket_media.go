package controller

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

const (
	ticketMediaBaseDir              = "uploads/ticket_medias"
	ticketMediaMaxPerMessageBytes   = int64(100 * 1024 * 1024) // 100 MB per message
	ticketMediaMultipartMemBytes    = int64(4 << 20)           // 4 MB in RAM, rest spooled to temp files
	ticketUploadMaxConcurrentPerIP  = 2
	ticketUploadMaxConcurrentGuests = 8
)

var ticketUploadGate = struct {
	mu          sync.Mutex
	perIP       map[string]int
	guestActive int
}{
	perIP: make(map[string]int),
}

// acquireTicketUploadSlot bounds concurrent multipart uploads per IP (and globally
// for unauthenticated guest tickets) so slow-upload floods cannot exhaust server RAM.
func acquireTicketUploadSlot(clientIP string, isGuest bool) (func(), bool) {
	ip := strings.TrimSpace(clientIP)
	if ip == "" {
		ip = "unknown"
	}
	ticketUploadGate.mu.Lock()
	defer ticketUploadGate.mu.Unlock()

	if isGuest && ticketUploadGate.guestActive >= ticketUploadMaxConcurrentGuests {
		return nil, false
	}
	if ticketUploadGate.perIP[ip] >= ticketUploadMaxConcurrentPerIP {
		return nil, false
	}
	ticketUploadGate.perIP[ip]++
	if isGuest {
		ticketUploadGate.guestActive++
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			ticketUploadGate.mu.Lock()
			defer ticketUploadGate.mu.Unlock()
			if ticketUploadGate.perIP[ip] <= 1 {
				delete(ticketUploadGate.perIP, ip)
			} else {
				ticketUploadGate.perIP[ip]--
			}
			if isGuest && ticketUploadGate.guestActive > 0 {
				ticketUploadGate.guestActive--
			}
		})
	}, true
}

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
	// Strict blocklist covering executables, web active content, scripts, markup,
	// and server config files so uploaded ticket attachments can NEVER trigger
	// same-origin XSS, script execution, or server config tampering.
	ticketMediaBlockedExt = map[string]bool{
		".exe": true, ".dll": true, ".bat": true, ".cmd": true, ".msi": true,
		".com": true, ".scr": true, ".vbs": true, ".vbe": true, ".ps1": true,
		".pif": true, ".jar": true, ".app": true, ".dmg": true, ".deb": true,
		".rpm": true, ".hta": true, ".lnk": true, ".reg": true, ".wsf": true,
		".html": true, ".htm": true, ".xhtml": true, ".shtml": true, ".mhtml": true,
		".mht": true, ".svg": true, ".svgz": true, ".js": true, ".mjs": true,
		".cjs": true, ".jsx": true, ".ts": true, ".tsx": true, ".jse": true,
		".xml": true, ".xsl": true, ".xslt": true, ".swf": true,
		".htaccess": true, ".htpasswd": true, ".php": true, ".phtml": true,
		".phar": true, ".jsp": true, ".jspx": true, ".asp": true, ".aspx": true,
		".cgi": true, ".pl": true, ".py": true, ".rb": true, ".sh": true,
		".bash": true, ".zsh": true,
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
	ticketMediaSafeInlineMIME = map[string]string{
		".png":  "image/png",
		".jpg":  "image/jpeg",
		".jpeg": "image/jpeg",
		".gif":  "image/gif",
		".webp": "image/webp",
		".bmp":  "image/bmp",
		".avif": "image/avif",
		".ico":  "image/x-icon",
		".mp4":  "video/mp4",
		".m4v":  "video/mp4",
		".webm": "video/webm",
		".mov":  "video/quicktime",
		".ogv":  "video/ogg",
		".mp3":  "audio/mpeg",
		".wav":  "audio/wav",
		".ogg":  "audio/ogg",
		".m4a":  "audio/mp4",
		".flac": "audio/flac",
		".aac":  "audio/aac",
	}
)

// hasVerifiedBinaryMediaMagic reports whether the leading bytes match a genuine
// raster image or video container signature. Legitimate PNG/JPEG/WebP/MP4 files
// routinely embed XMP/EXIF chunks containing "<?xml" headers; because we serve
// them with X-Content-Type-Options: nosniff and a strict safe MIME type, we
// must not false-positive reject real photos/screenshots on "<?xml".
func hasVerifiedBinaryMediaMagic(head []byte) bool {
	if len(head) >= 8 && bytes.Equal(head[:8], []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return true // PNG
	}
	if len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF {
		return true // JPEG
	}
	if len(head) >= 6 && (bytes.Equal(head[:6], []byte("GIF87a")) || bytes.Equal(head[:6], []byte("GIF89a"))) {
		return true // GIF
	}
	if len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")) {
		return true // WebP
	}
	if len(head) >= 2 && head[0] == 'B' && head[1] == 'M' {
		return true // BMP
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte{0x00, 0x00, 0x01, 0x00}) {
		return true // ICO
	}
	if len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")) {
		return true // MP4 / MOV / M4V / AVIF / HEIC
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		return true // WebM / MKV (EBML)
	}
	if len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("AVI ")) {
		return true // AVI
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte("OggS")) {
		return true // Ogg / OGV
	}
	if len(head) >= 3 && bytes.Equal(head[:3], []byte("FLV")) {
		return true // FLV
	}
	return false
}

// containsDangerousWebMarkup inspects the leading bytes of an uploaded file to
// block HTML/SVG/XML/PHP/script payloads even when disguised under a benign extension
// such as ".png" or ".txt" (polyglot / null-byte / content-sniffing XSS attacks).
func containsDangerousWebMarkup(head []byte) bool {
	if len(head) == 0 {
		return false
	}
	if hasVerifiedBinaryMediaMagic(head) {
		return false
	}
	detected := strings.ToLower(http.DetectContentType(head))
	if strings.HasPrefix(detected, "text/html") ||
		strings.HasPrefix(detected, "application/xhtml") ||
		strings.HasPrefix(detected, "image/svg") ||
		strings.HasPrefix(detected, "text/xml") ||
		strings.HasPrefix(detected, "application/xml") {
		return true
	}
	lower := strings.ToLower(string(head))
	trimmed := strings.TrimSpace(strings.TrimPrefix(lower, "\xef\xbb\xbf"))
	for _, sig := range []string{
		"<!doctype html",
		"<html",
		"<script",
		"<svg",
		"<iframe",
		"<object",
		"<embed",
		"<?php",
		"<?xml",
		"onerror=",
		"onload=",
		"javascript:",
	} {
		if strings.Contains(trimmed, sig) {
			return true
		}
	}
	return false
}

func isImageOrVideoMagic(head []byte) bool {
	if len(head) == 0 || containsDangerousWebMarkup(head) {
		return false
	}
	detected := strings.ToLower(http.DetectContentType(head))
	if strings.HasPrefix(detected, "image/") && !strings.HasPrefix(detected, "image/svg") {
		return true
	}
	if strings.HasPrefix(detected, "video/") {
		return true
	}
	// ISO BMFF containers: MP4, MOV, M4V, AVIF, HEIF/HEIC ("ftyp" at offset 4)
	if len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")) {
		return true
	}
	// QuickTime MOV variants ("moov", "mdat", "wide", "free" at offset 4)
	if len(head) >= 8 && (bytes.Equal(head[4:8], []byte("moov")) || bytes.Equal(head[4:8], []byte("mdat")) || bytes.Equal(head[4:8], []byte("wide"))) {
		return true
	}
	// WebM / Matroska MKV (EBML header)
	if len(head) >= 4 && head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3 {
		return true
	}
	// AVI / WebP (RIFF container)
	if len(head) >= 12 && bytes.Equal(head[0:4], []byte("RIFF")) &&
		(bytes.Equal(head[8:12], []byte("AVI ")) || bytes.Equal(head[8:12], []byte("WEBP"))) {
		return true
	}
	// OGG video (OggS)
	if len(head) >= 4 && bytes.Equal(head[0:4], []byte("OggS")) {
		return true
	}
	// FLV
	if len(head) >= 3 && bytes.Equal(head[0:3], []byte("FLV")) {
		return true
	}
	// WMV / ASF
	if len(head) >= 4 && head[0] == 0x30 && head[1] == 0x26 && head[2] == 0xB2 && head[3] == 0x75 {
		return true
	}
	return false
}

// isAllowedLiveSupportMedia strictly restricts live support uploads to real
// image and video files (both extension and leading magic bytes must match).
func isAllowedLiveSupportMedia(ext string, rawExt string, head []byte) bool {
	e := strings.ToLower(strings.TrimSpace(ext))
	re := strings.ToLower(strings.TrimSpace(rawExt))
	if e == "" || (re != "" && re != e) {
		return false
	}
	if !ticketMediaImageExt[e] && !ticketMediaVideoExt[e] {
		return false
	}
	if e == ".ico" {
		return false
	}
	return isImageOrVideoMagic(head)
}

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

func handleTicketMediaUploadForTicket(c *gin.Context, ticket *model.Ticket, isAdmin bool) {
	if !operation_setting.IsTicketEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Ticket system is disabled"})
		return
	}
	if ticket == nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket not found"})
		return
	}
	if !isAdmin && ticket.IsLiveSupport && liveSupportDisabledBlocked(c) {
		return
	}
	if !isAdmin && ticket.Status == model.TicketStatusClosed {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Ticket is closed and cannot receive further replies"})
		return
	}
	if !isAdmin {
		releaseSlot, ok := acquireTicketUploadSlot(c.ClientIP(), ticket.IsGuest)
		if !ok {
			c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": "Too many concurrent uploads. Please wait for your current upload to finish."})
			return
		}
		defer releaseSlot()
	}
	ticketId := ticket.Id

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, ticketMediaMaxPerMessageBytes+4*1024*1024)
	if err := c.Request.ParseMultipartForm(ticketMediaMultipartMemBytes); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Uploaded files exceed the 100 MB per-message limit"})
		return
	}
	defer func() {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
	}()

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
		if strings.ContainsAny(fh.Filename, "\x00\r\n") {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid filename"})
			return
		}
		cleanName := sanitizeTicketMediaFilename(fh.Filename)
		ext := strings.ToLower(filepath.Ext(cleanName))
		rawExt := strings.ToLower(filepath.Ext(fh.Filename))
		if ticketMediaBlockedExt[ext] || ticketMediaBlockedExt[rawExt] {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": fmt.Sprintf("File type %s is not permitted", ext)})
			return
		}
		// Inspect file header bytes to reject disguised HTML/SVG/XML/script payloads
		// and enforce image/video-only uploads in Live Support.
		var head []byte
		if fProbe, err := fh.Open(); err == nil {
			buf := make([]byte, 2048)
			n, _ := io.ReadFull(fProbe, buf)
			_ = fProbe.Close()
			if n > 0 {
				head = buf[:n]
			}
		}
		if len(head) > 0 && containsDangerousWebMarkup(head) {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"code":    "TICKET_ATTACHMENT_ACTIVE_CONTENT",
				"message": "Active web or script content is not permitted in support attachments",
			})
			return
		}
		if ticket.IsLiveSupport && !isAllowedLiveSupportMedia(ext, rawExt, head) {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"code":    "LIVE_SUPPORT_MEDIA_TYPE_NOT_ALLOWED",
				"message": "Only image and video files are allowed in live support",
			})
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
	isAdmin := role >= common.RoleAdminUser
	if !isAdmin && ticket.UserId != userId {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Permission denied"})
		return
	}
	if !isAdmin && ticket.IsLiveSupport && restrictedLiveSupportBlocked(c) {
		return
	}
	handleTicketMediaUploadForTicket(c, ticket, isAdmin)
}

func UploadGuestTicketMedia(c *gin.Context) {
	if liveSupportDisabledBlocked(c) {
		return
	}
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
	handleTicketMediaUploadForTicket(c, ticket, false)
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

	// Hardened defense-in-depth headers so ticket attachments can NEVER execute
	// scripts or render active HTML/SVG on the application origin.
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Cache-Control", "private, max-age=3600")
	c.Header("Accept-Ranges", "bytes")

	ext := strings.ToLower(filepath.Ext(rawName))
	safeInlineMIME, allowInline := ticketMediaSafeInlineMIME[ext]
	if allowInline {
		// Double-check leading bytes on disk to defeat disguised polyglots/HTML files.
		if f, err := os.Open(absTarget); err == nil {
			head := make([]byte, 2048)
			n, _ := io.ReadFull(f, head)
			_ = f.Close()
			if n > 0 && containsDangerousWebMarkup(head[:n]) {
				allowInline = false
			}
		}
	}

	if allowInline && safeInlineMIME != "" {
		c.Header("Content-Type", safeInlineMIME)
		c.Header("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, sanitizeTicketMediaFilename(rawName)))
	} else {
		c.Header("Content-Type", "application/octet-stream")
		c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitizeTicketMediaFilename(rawName)))
	}
	c.File(absTarget)
}
