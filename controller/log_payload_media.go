package controller

import (
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const payloadVideoAssetID = "task-video"

// Link to the original task rather than copying a video into a second store
// with its own expiry. The caller has already passed the log's read policy.
func resolvePayloadVideo(entry *model.Log, payload *service.StoredLogPayload) (*model.Task, *service.LogPayloadMedia) {
	if entry.UserId <= 0 || payload.VideoTaskID == "" || payload.RequestID != entry.RequestId {
		return nil, nil
	}
	task, exists, err := model.GetByTaskId(entry.UserId, payload.VideoTaskID)
	if err != nil || !exists || task == nil || task.TaskID != payload.VideoTaskID || task.Status != model.TaskStatusSuccess || task.PrivateData.DiscordMediaID != "" {
		return nil, nil
	}
	asset := &service.LogPayloadMedia{ID: payloadVideoAssetID, Direction: "response", MessageIndex: -1, Kind: "video", Name: "result.mp4", MIME: "video/mp4", Status: "retained"}
	if strings.HasPrefix(task.PrivateData.ResultURL, "/uploads/videos/") {
		file, err := service.OpenTaskVideo(task)
		if err != nil {
			return nil, nil
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil || stat.Size() <= 0 {
			return nil, nil
		}
		asset.Size = stat.Size()
		switch strings.ToLower(filepath.Ext(file.Name())) {
		case ".webm":
			asset.Name, asset.MIME = "result.webm", "video/webm"
		case ".mov":
			asset.Name, asset.MIME = "result.mov", "video/quicktime"
		case ".mp4", ".m4v":
		default:
			return nil, nil
		}
	}
	return task, asset
}

// GetLogPayloadMedia serves only a retained asset from this authorized log's
// manifest. It never resolves a caller-supplied URL or filesystem path.
func GetLogPayloadMedia(c *gin.Context) {
	entry, ok := resolveAuthorizedLogForPayload(c)
	if !ok {
		return
	}
	payload, err := service.LoadRelayLogPayload(entry.RequestId)
	if err != nil || payload == nil {
		c.Status(http.StatusNotFound)
		return
	}
	if c.Param("asset_id") == payloadVideoAssetID {
		task, asset := resolvePayloadVideo(entry, payload)
		if asset == nil {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": asset.Name}))
		c.Header("Cross-Origin-Resource-Policy", "same-origin")
		c.Header("Referrer-Policy", "no-referrer")
		serveAuthorizedTaskVideo(c, task)
		return
	}
	for _, asset := range payload.Media {
		if asset.ID != c.Param("asset_id") {
			continue
		}
		file, err := service.OpenLogPayloadMedia(entry.RequestId, asset)
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		defer file.Close()
		disposition := "inline"
		if c.Query("download") == "1" || asset.Kind == "file" {
			disposition = "attachment"
		}
		c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": asset.Name}))
		c.Header("Content-Type", asset.MIME)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "private, no-store")
		c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
		c.Header("Cross-Origin-Resource-Policy", "same-origin")
		c.Header("Referrer-Policy", "no-referrer")
		http.ServeContent(c.Writer, c.Request, asset.Name, time.Time{}, file)
		return
	}
	c.Status(http.StatusNotFound)
}
