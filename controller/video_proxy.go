package controller

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
)

// videoProxyError returns a standardized OpenAI-style error response.
func videoProxyError(c *gin.Context, status int, errType, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"message": message,
			"type":    errType,
		},
	})
}

func VideoProxy(c *gin.Context) {
	taskID := c.Param("task_id")
	if taskID == "" {
		videoProxyError(c, http.StatusBadRequest, "invalid_request_error", "task_id is required")
		return
	}

	userID := c.GetInt("id")
	task, exists, err := model.GetByTaskId(userID, taskID)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to query task %s: %s", taskID, err.Error()))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to query task")
		return
	}
	if !exists || task == nil {
		videoProxyError(c, http.StatusNotFound, "invalid_request_error", "Task not found")
		return
	}
	serveAuthorizedTaskVideo(c, task)
}

// Caller must authorize the task through owner access or the matching payload
// manifest. Processing and watermark policies always use the original owner.
func serveAuthorizedTaskVideo(c *gin.Context, task *model.Task) {
	userID, taskID := task.UserId, task.TaskID
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	if task.Status != model.TaskStatusSuccess {
		videoProxyError(c, http.StatusBadRequest, "invalid_request_error",
			fmt.Sprintf("Task is not completed yet, current status: %s", task.Status))
		return
	}
	// The poller already stored (and processed) this task's video. Never send
	// a local upload path to a provider or trust the URL as a filesystem path.
	if strings.HasPrefix(task.PrivateData.ResultURL, "/uploads/videos/") {
		file, err := service.OpenTaskVideo(task)
		if err != nil {
			videoProxyError(c, http.StatusNotFound, "invalid_request_error", "Video is unavailable")
			return
		}
		defer file.Close()
		http.ServeContent(c.Writer, c.Request, filepath.Base(file.Name()), time.Time{}, file)
		return
	}

	channel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to get channel for task %s: %s", taskID, err.Error()))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to retrieve channel information")
		return
	}
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}

	var videoURL string
	proxy := channel.GetSetting().Proxy
	client := service.GetSSRFProtectedHTTPClient()
	if proxy != "" {
		// 渠道代理路径的连接由代理侧建立，无法做拨号时逐 IP 校验，
		// 因此后面对 videoURL 保留请求前的一次性 SSRF 校验。
		client, err = service.GetHttpClientWithProxy(proxy)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to create proxy client for task %s: %s", taskID, err.Error()))
			videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to create proxy client")
			return
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "", nil)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to create request: %s", err.Error()))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to create proxy request")
		return
	}
	// Forward the caller's Range request so the upstream can answer 206 and
	// the browser can seek instead of re-buffering the whole file.
	if clientRange := c.GetHeader("Range"); clientRange != "" {
		req.Header.Set("Range", clientRange)
	}

	switch channel.Type {
	case constant.ChannelTypeGemini:
		apiKey := task.PrivateData.Key
		if apiKey == "" {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Missing stored API key for Gemini task %s", taskID))
			videoProxyError(c, http.StatusInternalServerError, "server_error", "API key not stored for task")
			return
		}
		videoURL, err = getGeminiVideoURL(channel, task, apiKey)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to resolve Gemini video URL for task %s: %s", taskID, err.Error()))
			videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to resolve Gemini video URL")
			return
		}
		req.Header.Set("x-goog-api-key", apiKey)
	case constant.ChannelTypeVertexAi:
		videoURL, err = getVertexVideoURL(channel, task)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to resolve Vertex video URL for task %s: %s", taskID, err.Error()))
			videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to resolve Vertex video URL")
			return
		}
	case constant.ChannelTypeOpenAI, constant.ChannelTypeSora:
		videoURL = fmt.Sprintf("%s/v1/videos/%s/content", baseURL, task.GetUpstreamTaskID())
		req.Header.Set("Authorization", "Bearer "+channel.Key)
	default:
		// Video URL is stored in PrivateData.ResultURL (fallback to FailReason for old data)
		videoURL = task.GetResultURL()
	}

	videoURL = strings.TrimSpace(videoURL)
	if videoURL == "" {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Video URL is empty for task %s", taskID))
		videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to fetch video content")
		return
	}

	videoModelName := strings.TrimSpace(task.Properties.OriginModelName)
	if videoModelName == "" {
		videoModelName = strings.TrimSpace(task.Properties.UpstreamModelName)
	}
	needsWatermark := service.ShouldApplyVideoWatermark(userID, videoModelName)
	wmCachePath := ""
	if needsWatermark {
		wmCachePath = service.WatermarkedProxyCachePath(taskID)
		if journalErr := service.JournalDiscordTaskCache(task, wmCachePath); journalErr != nil {
			videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to prepare video cache")
			return
		}
		if fi, statErr := os.Stat(wmCachePath); statErr == nil && fi.Size() > 0 {
			http.ServeFile(c.Writer, c.Request, wmCachePath)
			return
		}
	}

	if strings.HasPrefix(videoURL, "data:") {
		if needsWatermark && wmCachePath != "" {
			if rawBytes, err := decodeVideoDataURLBytes(videoURL); err == nil && len(rawBytes) > 0 {
				if serveWatermarkedBytes(c, wmCachePath, rawBytes, userID, videoModelName, task.PrivateData.DiscordMediaID) {
					return
				}
			}
		}
		if err := writeVideoDataURL(c, videoURL); err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to decode video data URL for task %s: %s", taskID, err.Error()))
			videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to fetch video content")
		}
		return
	}

	var validateErr error
	if proxy == "" {
		validateErr = service.ValidateSSRFProtectedFetchURL(videoURL)
	} else {
		fetchSetting := system_setting.GetFetchSetting()
		validateErr = common.ValidateURLWithFetchSetting(videoURL, fetchSetting.EnableSSRFProtection, fetchSetting.AllowPrivateIp, fetchSetting.DomainFilterMode, fetchSetting.IpFilterMode, fetchSetting.DomainList, fetchSetting.IpList, fetchSetting.AllowedPorts, fetchSetting.ApplyIPFilterForDomain)
	}
	if validateErr != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Video URL blocked for task %s: %v", taskID, validateErr))
		videoProxyError(c, http.StatusForbidden, "server_error", "Video request blocked")
		return
	}

	req.URL, err = url.Parse(videoURL)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to parse video location for task %s", taskID))
		videoProxyError(c, http.StatusInternalServerError, "server_error", "Failed to create proxy request")
		return
	}

	if needsWatermark && wmCachePath != "" {
		// Fetch full body without Range so FFmpeg can watermark cleanly, cache it,
		// and let http.ServeFile satisfy Range requests smoothly.
		req.Header.Del("Range")
	}

	resp, err := client.Do(req)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to fetch video for task %s", taskID))
		videoProxyError(c, http.StatusBadGateway, "server_error", "Failed to fetch video content")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Upstream returned status %d for task %s", resp.StatusCode, taskID))
		videoProxyError(c, http.StatusBadGateway, "server_error",
			fmt.Sprintf("Upstream service returned status %d", resp.StatusCode))
		return
	}

	if needsWatermark && wmCachePath != "" {
		if err := os.MkdirAll(filepath.Dir(wmCachePath), 0o755); err == nil {
			tmpPath := wmCachePath + ".tmp"
			if f, createErr := os.Create(tmpPath); createErr == nil {
				written, copyErr := io.Copy(f, io.LimitReader(resp.Body, 512<<20))
				_ = f.Close()
				if copyErr == nil && written > 0 {
					_ = service.ApplyVideoWatermarkToFile(c.Request.Context(), tmpPath, userID, videoModelName)
					renameErr := model.FenceDiscordMediaFileWrite(task.PrivateData.DiscordMediaID, func() error {
						return os.Rename(tmpPath, wmCachePath)
					})
					if renameErr != nil {
						_ = os.Remove(tmpPath)
					}
					if fi, sErr := os.Stat(wmCachePath); sErr == nil && fi.Size() > 0 {
						http.ServeFile(c.Writer, c.Request, wmCachePath)
						return
					}
				}
				_ = os.Remove(tmpPath)
			}
		}
	}

	// Whitelist instead of copying everything upstream sends, so a gateway
	// that injects hop-by-hop or framing headers cannot corrupt the stream.
	for _, header := range []string{
		"Content-Type",
		"Content-Length",
		"Content-Range",
		"Accept-Ranges",
		"ETag",
		"Last-Modified",
	} {
		if value := resp.Header.Get(header); value != "" {
			c.Writer.Header().Set(header, value)
		}
	}

	c.Writer.WriteHeader(resp.StatusCode)
	if _, err = io.Copy(c.Writer, resp.Body); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to stream video content: %s", err.Error()))
	}
}

func writeVideoDataURL(c *gin.Context, dataURL string) error {
	parts := strings.SplitN(dataURL, ",", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid data url")
	}

	header := parts[0]
	payload := parts[1]
	if !strings.HasPrefix(header, "data:") || !strings.Contains(header, ";base64") {
		return fmt.Errorf("unsupported data url")
	}

	mimeType := strings.TrimPrefix(header, "data:")
	mimeType = strings.TrimSuffix(mimeType, ";base64")
	if mimeType == "" {
		mimeType = "video/mp4"
	}

	videoBytes, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		videoBytes, err = base64.RawStdEncoding.DecodeString(payload)
		if err != nil {
			return err
		}
	}

	c.Writer.Header().Set("Content-Type", mimeType)
	c.Writer.WriteHeader(http.StatusOK)
	_, err = c.Writer.Write(videoBytes)
	return err
}

func decodeVideoDataURLBytes(dataURL string) ([]byte, error) {
	parts := strings.SplitN(dataURL, ",", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid data url")
	}
	videoBytes, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		videoBytes, err = base64.RawStdEncoding.DecodeString(parts[1])
	}
	return videoBytes, err
}

func serveWatermarkedBytes(c *gin.Context, wmCachePath string, raw []byte, userID int, modelName, discordMediaID string) bool {
	if err := os.MkdirAll(filepath.Dir(wmCachePath), 0o755); err != nil {
		return false
	}
	tmpPath := wmCachePath + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o644); err != nil {
		return false
	}
	_ = service.ApplyVideoWatermarkToFile(c.Request.Context(), tmpPath, userID, modelName)
	if err := model.FenceDiscordMediaFileWrite(discordMediaID, func() error {
		return os.Rename(tmpPath, wmCachePath)
	}); err != nil {
		_ = os.Remove(tmpPath)
		return false
	}
	http.ServeFile(c.Writer, c.Request, wmCachePath)
	return true
}
