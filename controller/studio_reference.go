package controller

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

const maxStudioReferenceBytes = 8 << 20

var studioReferenceRoot = filepath.Join("uploads", "videos")

var studioReferenceTypes = map[string]struct {
	mime string
	kind string
}{
	".png":  {mime: "image/png", kind: "image"},
	".jpg":  {mime: "image/jpeg", kind: "image"},
	".jpeg": {mime: "image/jpeg", kind: "image"},
	".webp": {mime: "image/webp", kind: "image"},
	".gif":  {mime: "image/gif", kind: "image"},
	".mp4":  {mime: "video/mp4", kind: "video"},
	".webm": {mime: "video/webm", kind: "video"},
	".mov":  {mime: "video/quicktime", kind: "video"},
	".mp3":  {mime: "audio/mpeg", kind: "audio"},
	".wav":  {mime: "audio/wav", kind: "audio"},
	".ogg":  {mime: "audio/ogg", kind: "audio"},
	".m4a":  {mime: "audio/mp4", kind: "audio"},
}

// UploadStudioReference stores one small Studio reference file and returns a
// public same-site URL, so generation requests carry a URL instead of base64.
func UploadStudioReference(c *gin.Context) {
	userID := c.GetInt("id")
	if userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "authentication required"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxStudioReferenceBytes+(64<<10))
	fileHeader, err := c.FormFile("file")
	if err != nil || fileHeader == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "file is required"})
		return
	}
	if fileHeader.Size <= 0 || fileHeader.Size > maxStudioReferenceBytes {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "reference file exceeds 8 MB"})
		return
	}

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	fileType, supported := studioReferenceTypes[ext]
	if !supported {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": "unsupported Studio reference file type"})
		return
	}
	declaredType, _, _ := mime.ParseMediaType(fileHeader.Header.Get("Content-Type"))
	if declaredType != "" && declaredType != "application/octet-stream" && declaredType != fileType.mime && !(ext == ".wav" && (declaredType == "audio/wave" || declaredType == "audio/x-wav")) {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": "reference file type does not match its extension"})
		return
	}
	source, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "could not read reference file"})
		return
	}
	defer source.Close()
	data, err := io.ReadAll(io.LimitReader(source, maxStudioReferenceBytes+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "could not read reference file"})
		return
	}
	if len(data) == 0 || len(data) > maxStudioReferenceBytes {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "reference file exceeds 8 MB"})
		return
	}
	if !studioReferenceContentMatches(ext, data) {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": "reference file content is not supported"})
		return
	}

	var randomID [16]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not store reference file"})
		return
	}
	userDir := filepath.Join(studioReferenceRoot, strconv.Itoa(userID))
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not store reference file"})
		return
	}
	name := "studio-ref-" + hex.EncodeToString(randomID[:]) + ext
	path := filepath.Join(userDir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not store reference file"})
		return
	}
	url := fmt.Sprintf("%s/uploads/videos/%d/%s", siteBaseURL(c), userID, name)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"url": url, "kind": fileType.kind}})
}

func studioReferenceContentMatches(ext string, data []byte) bool {
	switch ext {
	case ".mp4", ".mov", ".m4a":
		// ISO media brands are not all recognized by net/http (notably M4A and
		// QuickTime). Require their container header, never arbitrary octet-stream.
		return len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp"))
	case ".wav":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
	case ".ogg":
		return len(data) >= 5 && bytes.Equal(data[:5], []byte("OggS\x00"))
	default:
		return http.DetectContentType(data) == studioReferenceTypes[ext].mime
	}
}
