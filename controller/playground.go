package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/aepi"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

func Playground(c *gin.Context) {
	playgroundRelay(c, types.RelayFormatOpenAI)
}

// PlaygroundImages relays playground image generation requests.
func PlaygroundImages(c *gin.Context) {
	if c.GetBool("use_access_token") {
		playgroundRelay(c, types.RelayFormatOpenAIImage)
		return
	}

	// Parse the body once. Studio requests carry the studio_optimize flag -
	// the prompt optimization then runs entirely on the server; the browser
	// just waits for the image.
	bodyBytes, readErr := io.ReadAll(c.Request.Body)
	imageReq := map[string]interface{}{}
	studioOptimize := false
	if readErr == nil && len(bodyBytes) > 0 {
		_ = common.Unmarshal(bodyBytes, &imageReq)
		if md, ok := imageReq["metadata"].(map[string]interface{}); ok {
			studioOptimize = metadataStudioFlag(md, "studio_optimize")
		}
	}

	modelName, _ := imageReq["model"].(string)
	size, _ := imageReq["size"].(string)
	quality, _ := imageReq["quality"].(string)
	for _, key := range []string{"aspect_ratio", "ratio"} {
		if value, exists := imageReq[key]; exists {
			if _, valid := value.(string); !valid {
				denyStudioRequest(c, "Image aspect ratio must be a string.")
				return
			}
		}
	}
	ratio, _ := imageReq["aspect_ratio"].(string)
	legacyRatio, _ := imageReq["ratio"].(string)
	ratio, legacyRatio = strings.TrimSpace(ratio), strings.TrimSpace(legacyRatio)
	if ratio != "" && legacyRatio != "" && ratio != legacyRatio {
		denyStudioRequest(c, "Conflicting image aspect ratio fields.")
		return
	}
	if ratio == "" {
		ratio = legacyRatio
	}
	if configured := service.FindMediaModel("image", modelName); configured != nil && ratio == "" {
		ratio = configured.DefaultRatio
		if ratio == "" && len(configured.Ratios) > 0 {
			ratio = configured.Ratios[0]
		}
	}
	if ratio != "" {
		imageReq["aspect_ratio"] = ratio
		delete(imageReq, "ratio")
		bodyBytes, _ = common.Marshal(imageReq)
	}
	prompt, _ := imageReq["prompt"].(string)
	md, mdOk := imageReq["metadata"].(map[string]interface{})
	if !mdOk {
		md = nil
	}

	// Rule enforcement runs before anything else.
	if !enforceStudioDiscordGate(c, modelName) {
		return
	}
	if !enforceStudioImageRules(c, modelName, size, quality, ratio, prompt, md) {
		return
	}
	if acknowledgeStudioGeneration(c, bodyBytes, "image", PlaygroundImages) {
		return
	}
	mediaReq := &relaycommon.TaskSubmitReq{}
	if err := common.Unmarshal(bodyBytes, mediaReq); err != nil {
		denyStudioRequest(c, "Invalid image request.")
		return
	}
	if err := normalizeStudioRequestMedia(c, mediaReq, "image"); err != nil {
		denyStudioRequest(c, "%s", err.Error())
		return
	}
	md = mediaReq.Metadata
	if !enforceStudioImageRules(c, modelName, size, quality, ratio, prompt, md) {
		return
	}
	imageReq["metadata"] = md
	for key, value := range map[string]interface{}{"image": mediaReq.Image, "images": mediaReq.Images, "input_reference": mediaReq.InputReference, "image_url": mediaReq.InputReference} {
		if _, exists := imageReq[key]; exists {
			imageReq[key] = value
		}
	}
	for _, key := range []string{"reference_images", "start_frame", "end_frame"} {
		if _, exists := imageReq[key]; exists {
			imageReq[key] = md[key]
		}
	}
	bodyBytes, _ = common.Marshal(imageReq)

	userId := c.GetInt("id")
	optimized := (*StudioOptimizeResult)(nil)
	originalPrompt, _ := imageReq["prompt"].(string)
	if studioOptimize {
		group := c.GetString("group")
		if group == "" {
			if userCache, err := model.GetUserCache(userId); err == nil && userCache != nil {
				group = userCache.Group
			}
			if group == "" {
				group = "default"
			}
		}
		reqTr := &relaycommon.TaskSubmitReq{
			Prompt:   originalPrompt,
			Model:    modelName,
			Quality:  quality,
			Ratio:    ratio,
			Metadata: md,
		}
		var optimizeErr error
		optimized, optimizeErr = RunStudioOptimization(c, userId, group, reqTr, "image")
		if optimizeErr != nil {
			if optimizeErr.Error() == "prompt_optimizer_not_configured" {
				c.JSON(http.StatusBadRequest, gin.H{
					"error": gin.H{
						"message": "Prompt optimizer is not configured. Open System Settings → Playground & Studio → Studio Assistant Model and set a vision-capable model.",
						"type":    "invalid_request_error",
					},
				})
				return
			}
			optimized = &StudioOptimizeResult{Prompt: originalPrompt, Fallback: true}
		}
		if optimized != nil {
			imageReq["prompt"] = optimized.Prompt
			if md == nil {
				md = map[string]interface{}{}
			}
			if optimized.NegativePrompt != "" {
				md["negative_prompt"] = optimized.NegativePrompt
			}
			if optimized.References != nil {
				refs := make([]interface{}, 0, len(optimized.References))
				for _, ref := range optimized.References {
					refs = append(refs, ref)
				}
				md["reference_images"] = refs
				md["reference_image_count"] = optimized.ReferenceCounts.Images
				md["reference_audio_count"] = optimized.ReferenceCounts.Audio
				md["reference_video_count"] = optimized.ReferenceCounts.Video
			}
			imageReq["metadata"] = md
		}
		if !enforceStudioImageRules(c, modelName, size, quality, ratio, imageReq["prompt"].(string), md) {
			return
		}
		mediaReq.Metadata = md
		if err := prepareStudioMedia(c, mediaReq, "image", false); err != nil {
			denyStudioRequest(c, "%s", err.Error())
			return
		}
		if optimized != nil && optimized.References != nil {
			optimized.References = metadataReferenceImages(md)
		}
		bodyBytes, _ = common.Marshal(imageReq)
	}
	if len(bodyBytes) > 0 {
		common.CleanupBodyStorage(c)
		c.Set(common.KeyRequestBody, nil)
		c.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		c.Request.ContentLength = int64(len(bodyBytes))
	}

	if err := service.PrepareStudioControls(c, "image", modelName, md); err != nil {
		denyStudioRequest(c, "%s", err.Error())
		return
	}
	playgroundRelay(c, types.RelayFormatOpenAIImage)

	if studioOptimize && md != nil {
		if itemId := metadataStringValue(md, "studio_item_id"); itemId != "" {
			overlay := model.StudioItemOverlay{
				ExistingOnly: c.GetBool("studio_generation_worker"),
				Prompt:       originalPrompt,
				Settings:     map[string]string{"model": modelName},
			}
			if optimized != nil {
				overlay.OptimizedPrompt = optimized.Prompt
				overlay.NegativePrompt = optimized.NegativePrompt
				if !overlay.ExistingOnly {
					overlay.References = optimized.References
				}
			}
			if err := model.OverlayStudioItem(userId, itemId, overlay, time.Now().Unix()); err != nil {
				common.SysError(fmt.Sprintf("studio: overlay for image item %s failed: %s", itemId, err.Error()))
			}
		}
	}
}

// PlaygroundVideo submits an asynchronous video generation task with the
// session of the dashboard user. The task is polled afterwards through
// /api/task/self, which already belongs to the user.
func PlaygroundVideo(c *gin.Context) {
	identity, authenticated := middleware.GetAuthIdentity(c)
	// Dashboard middleware validates both live sessions and personal access tokens.
	if !authenticated {
		identity, authenticated = middleware.GetSessionAuthIdentity(c)
	}
	if !authenticated || identity.UserID <= 0 || identity.UserID != c.GetInt("id") {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required", "error_code": "unauthorized"})
		return
	}
	// The user may refresh or switch tabs while a provider accepts the job.
	// Finish the bounded submission and persist its public ID independently
	// of the HTTP connection so account-wide history can recover it.
	if !c.GetBool("studio_generation_worker") {
		requestCtx, cancelSubmission := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Minute)
		defer cancelSubmission()
		c.Request = c.Request.WithContext(requestCtx)
	}
	// Parse the body once. When the request carries the studio_optimize flag,
	// the prompt optimization and the web/image search run entirely on the
	// server - the browser only polls the task afterwards, so a refresh can
	// never kill an in-flight optimization or orphan the generation.
	bodyBytes, readErr := io.ReadAll(c.Request.Body)
	if readErr != nil {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{
			"error": gin.H{"message": readErr.Error(), "type": "invalid_request_error"},
		})
		return
	}
	req := &relaycommon.TaskSubmitReq{}
	studioOptimize := false
	optimized := (*StudioOptimizeResult)(nil)
	if len(bodyBytes) > 0 {
		if err := common.Unmarshal(bodyBytes, req); err == nil {
			studioOptimize = metadataStudioFlag(req.Metadata, "studio_optimize")
		} else {
			req = nil
		}
	}

	if req != nil {
		// Rule enforcement runs before anything else - an invalid combination
		// never reaches the relay or burns optimizer tokens.
		if !enforceStudioDiscordGate(c, req.Model) {
			return
		}
		if !enforceStudioVideoRules(c, req) {
			return
		}
	}
	if acknowledgeStudioGeneration(c, bodyBytes, "video", PlaygroundVideo) {
		return
	}
	if req == nil {
		denyStudioRequest(c, "Invalid video request.")
		return
	}
	// Check after the durable acknowledgement so duplicate submissions can
	// still recover an existing item, but before spending optimizer tokens.
	if aepi.IsVideoModel(req.Model) {
		if quotaErr := service.CheckVideoStorageQuota(c.GetInt("id")); quotaErr != nil {
			c.JSON(quotaErr.StatusCode, gin.H{"error": quotaErr.ToOpenAIError()})
			return
		}
	}
	if err := normalizeStudioRequestMedia(c, req, "video"); err != nil {
		denyStudioRequest(c, "%s", err.Error())
		return
	}
	bodyBytes, _ = common.Marshal(req)

	if studioOptimize && req != nil {
		userId := c.GetInt("id")
		group := c.GetString("group")
		if group == "" {
			if userCache, err := model.GetUserCache(userId); err == nil {
				group = userCache.Group
			}
			if group == "" {
				group = "default"
			}
		}
		var optimizeErr error
		optimized, optimizeErr = RunStudioOptimization(c, userId, group, req, "video")
		if optimizeErr != nil {
			switch optimizeErr.Error() {
			case "prompt_optimizer_not_configured":
				c.JSON(http.StatusBadRequest, gin.H{
					"error": gin.H{
						"message": "Prompt optimizer is not configured. Open System Settings → Playground & Studio → Studio Assistant Model and set a vision-capable model.",
						"type":    "invalid_request_error",
					},
				})
				return
			default:
				// Transient optimizer failures never block the generation:
				// fall back to the raw brief and let the relay run.
				optimized = &StudioOptimizeResult{Prompt: req.Prompt, Fallback: true}
			}
		}
		if optimized != nil {
			req.Prompt = optimized.Prompt
			if optimized.NegativePrompt != "" {
				if req.Metadata == nil {
					req.Metadata = map[string]interface{}{}
				}
				req.Metadata["negative_prompt"] = optimized.NegativePrompt
			}
			if optimized.References != nil {
				if req.Metadata == nil {
					req.Metadata = map[string]interface{}{}
				}
				refs := make([]interface{}, 0, len(optimized.References))
				for _, ref := range optimized.References {
					refs = append(refs, ref)
				}
				req.Metadata["reference_images"] = refs
				req.Metadata["reference_image_count"] = optimized.ReferenceCounts.Images
				req.Metadata["reference_audio_count"] = optimized.ReferenceCounts.Audio
				req.Metadata["reference_video_count"] = optimized.ReferenceCounts.Video
			}
		}
		if !enforceStudioVideoRules(c, req) {
			return
		}
		if err := prepareStudioMedia(c, req, "video", false); err != nil {
			denyStudioRequest(c, "%s", err.Error())
			return
		}
		if optimized != nil && optimized.References != nil {
			optimized.References = metadataReferenceImages(req.Metadata)
		}
		bodyBytes, _ = common.Marshal(req)
	}

	// Hand the (possibly rewritten) body to the relay.
	if err := service.PrepareStudioControls(c, "video", req.Model, req.Metadata); err != nil {
		denyStudioRequest(c, "%s", err.Error())
		return
	}
	common.CleanupBodyStorage(c)
	c.Set(common.KeyRequestBody, nil)
	c.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	c.Request.ContentLength = int64(len(bodyBytes))

	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"message": err.Error(), "type": "invalid_request_error"},
		})
		return
	}

	userId := c.GetInt("id")

	userCache, err := model.GetUserCache(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{"message": err.Error(), "type": "server_error"},
		})
		return
	}
	userCache.WriteContext(c)

	targetGroup := relayInfo.UsingGroup
	if targetGroup == "" {
		targetGroup = userCache.Group
	}
	if targetGroup == "" {
		targetGroup = "default"
	}

	tempToken := &model.Token{
		UserId:          userId,
		Name:            fmt.Sprintf("playground-%s", targetGroup),
		Group:           targetGroup,
		CrossGroupRetry: false,
	}
	if err := middleware.SetupContextForToken(c, tempToken); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": "could not prepare dashboard relay context", "type": "server_error"}})
		return
	}

	RelayTask(c)

	// Persist the server-side facts onto the studio_items row so the client
	// picks them up on the next sync (after a refresh, with no client code).
	if req != nil {
		itemId := metadataStringValue(req.Metadata, "studio_item_id")
		if itemId != "" {
			taskId := c.GetString("studio_public_task_id")
			settings := map[string]string{
				"model":   req.Model,
				"quality": req.Quality,
				"ratio":   req.Ratio,
			}
			if req.Duration > 0 {
				settings["duration"] = fmt.Sprintf("%d", req.Duration)
			}
			overlay := model.StudioItemOverlay{
				ExistingOnly:    c.GetBool("studio_generation_worker"),
				TaskID:          taskId,
				Prompt:          req.Prompt,
				OptimizedPrompt: "",
				Settings:        settings,
			}
			if optimized != nil {
				overlay.OptimizedPrompt = optimized.Prompt
				overlay.NegativePrompt = optimized.NegativePrompt
				if !overlay.ExistingOnly {
					overlay.References = optimized.References[:optimized.ReferenceCounts.Images]
				}
			}
			if err := model.OverlayStudioItem(userId, itemId, overlay, time.Now().Unix()); err != nil {
				common.SysError(fmt.Sprintf("studio: overlay for item %s failed: %s", itemId, err.Error()))
			}
		}
	}
}

func playgroundRelay(c *gin.Context, relayFormat types.RelayFormat) {
	var newAPIError *types.NewAPIError

	defer func() {
		if newAPIError != nil {
			c.JSON(newAPIError.StatusCode, gin.H{
				"error": newAPIError.ToOpenAIError(),
			})
		}
	}()

	useAccessToken := c.GetBool("use_access_token")
	if useAccessToken {
		newAPIError = types.NewError(errors.New("暂不支持使用 access token"), types.ErrorCodeAccessDenied, types.ErrOptionWithSkipRetry())
		return
	}

	relayInfo, err := relaycommon.GenRelayInfo(c, relayFormat, nil, nil)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		return
	}

	userId := c.GetInt("id")

	// Write user context to ensure acceptUnsetRatio is available
	userCache, err := model.GetUserCache(userId)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		return
	}
	userCache.WriteContext(c)

	targetGroup := relayInfo.UsingGroup
	if targetGroup == "" {
		targetGroup = userCache.Group
	}
	if targetGroup == "" {
		targetGroup = "default"
	}

	tempToken := &model.Token{
		UserId:          userId,
		Name:            fmt.Sprintf("playground-%s", targetGroup),
		Group:           targetGroup,
		CrossGroupRetry: false,
	}
	_ = middleware.SetupContextForToken(c, tempToken)

	Relay(c, relayFormat)
}
