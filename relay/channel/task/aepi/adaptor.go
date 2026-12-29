package aepi

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	taskcommon "github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
)

// AepiJobRequest represents the payload for POST /v1/jobs
type AepiJobRequest struct {
	Operation       string   `json:"operation"`
	Model           string   `json:"model,omitempty"`
	Prompt          string   `json:"prompt"`
	Source          string   `json:"source,omitempty"`
	Duration        int      `json:"duration,omitempty"`
	Aspect          string   `json:"aspect,omitempty"`
	Resolution      string   `json:"resolution,omitempty"`
	FPS             int      `json:"fps,omitempty"`
	Factor          int      `json:"factor,omitempty"`
	Style           string   `json:"style,omitempty"`
	Fit             string   `json:"fit,omitempty"`
	Engine          string   `json:"engine,omitempty"`
	Audio           *bool    `json:"audio,omitempty"`
	StartFrame      string   `json:"startFrame,omitempty"`
	EndFrame        string   `json:"endFrame,omitempty"`
	ReferenceImages []string `json:"referenceImages,omitempty"`
	VideoReferences []string `json:"videoReferences,omitempty"`
	Start           int      `json:"start,omitempty"`
	Seconds         int      `json:"seconds,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	NegativePrompt  string   `json:"negative_prompt,omitempty"`
}

// AepiJobOutput represents output file info
type AepiJobOutput struct {
	Url  string `json:"url"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size,omitempty"`
	Kind string `json:"kind,omitempty"`
}

// AepiJobResponse represents the response from POST /v1/jobs and GET /v1/jobs/{id}
type AepiJobResponse struct {
	Id        string         `json:"id"`
	Operation string         `json:"operation,omitempty"`
	Model     string         `json:"model,omitempty"`
	Prompt    string         `json:"prompt,omitempty"`
	Status    string         `json:"status"` // "queued", "processing", "done", "error"
	Progress  int            `json:"progress"`
	Error     string         `json:"error,omitempty"`
	Output    *AepiJobOutput `json:"output,omitempty"`
	CreatedAt int64          `json:"created_at,omitempty"`
	UpdatedAt int64          `json:"updated_at,omitempty"`
	Duration  int            `json:"duration,omitempty"`
}

// AepiUploadResponse represents the upload endpoint response
type AepiUploadResponse struct {
	Id   string `json:"id"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size,omitempty"`
}

type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
	proxy       string
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.ChannelType = info.ChannelType
	a.baseURL = strings.TrimRight(info.ChannelBaseUrl, "/")
	if a.baseURL == "" {
		a.baseURL = "https://videoapi.aerobox.eu.cc"
	}
	a.apiKey = info.ApiKey
	a.proxy = info.ChannelSetting.Proxy
}

func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *taskdto.TaskError {
	contentType := c.GetHeader("Content-Type")
	var req relaycommon.TaskSubmitReq

	if strings.HasPrefix(contentType, "multipart/form-data") {
		if mf, mfErr := c.MultipartForm(); mfErr == nil && mf != nil {
			if prompts, ok := mf.Value["prompt"]; ok && len(prompts) > 0 {
				req.Prompt = prompts[0]
			}
			if models, ok := mf.Value["model"]; ok && len(models) > 0 {
				req.Model = models[0]
			}
			if durations, ok := mf.Value["duration"]; ok && len(durations) > 0 {
				if d, err := strconv.Atoi(durations[0]); err == nil {
					req.Duration = d
				}
			}
			if sizes, ok := mf.Value["size"]; ok && len(sizes) > 0 {
				req.Size = sizes[0]
			}
			if ratios, ok := mf.Value["ratio"]; ok && len(ratios) > 0 {
				req.Ratio = ratios[0]
			}
			if qualities, ok := mf.Value["quality"]; ok && len(qualities) > 0 {
				req.Quality = qualities[0]
			}
			if seconds, ok := mf.Value["seconds"]; ok && len(seconds) > 0 {
				req.Seconds = seconds[0]
			}
			if refs, ok := mf.Value["input_reference"]; ok && len(refs) > 0 {
				req.InputReference = refs[0]
			}
			if sources, ok := mf.Value["source"]; ok && len(sources) > 0 {
				req.InputReference = sources[0]
			}
		}
	} else {
		if err := common.UnmarshalBodyReusable(c, &req); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
	}

	modelName := strings.ToLower(strings.TrimSpace(info.UpstreamModelName))
	if modelName == "" {
		modelName = strings.ToLower(strings.TrimSpace(req.Model))
	}
	requestedOperation := ""
	if req.Metadata != nil {
		if op, ok := req.Metadata["operation"].(string); ok {
			requestedOperation = op
		}
	}
	// The operation is resolved before anything is billed: an unsupported
	// operation or a video edit on a model without reference-video support is
	// a clear 400 instead of an upstream "Unknown operation" error.
	operation, _, opErr := resolveAepiOperation(requestedOperation, modelName)
	if opErr != nil {
		return service.TaskErrorWrapperLocal(opErr, "invalid_request", http.StatusBadRequest)
	}

	// Tool operations such as rescale, upscale and lip sync need no prompt.
	if strings.TrimSpace(req.Prompt) == "" {
		if promptOptionalOperation(operation, modelName) {
			req.Prompt = "Process media"
		} else {
			return service.TaskErrorWrapperLocal(fmt.Errorf("prompt is required"), "invalid_request", http.StatusBadRequest)
		}
	}

	if req.Duration > 30 {
		req.Duration = 30
	}

	// Validate the aspect and the resolution against the catalog of the model
	// before anything is billed: a bad combination is a clear 400.
	if taskErr := normalizeAndValidateVideoRequest(&req, info.UpstreamModelName); taskErr != nil {
		return taskErr
	}

	c.Set("task_request", req)
	info.Action = constant.TaskActionGenerate
	return nil
}

func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	ratios := make(map[string]float64)
	v, exists := c.Get("task_request")
	if exists {
		if req, ok := v.(relaycommon.TaskSubmitReq); ok {
			seconds := req.Duration
			if seconds <= 0 && req.Seconds != "" {
				if s, err := strconv.Atoi(req.Seconds); err == nil {
					seconds = s
				}
			}
			if seconds <= 0 && req.Metadata != nil {
				if d, ok := req.Metadata["duration"].(float64); ok && d > 0 {
					seconds = int(d)
				} else if d, ok := req.Metadata["duration"].(int); ok && d > 0 {
					seconds = d
				}
			}
			if seconds > 0 {
				if seconds > relaycommon.MaxTaskDurationSeconds {
					seconds = relaycommon.MaxTaskDurationSeconds
				}
				ratios["seconds"] = float64(seconds)
			}
			if req.Size == "1920x1080" || req.Size == "1080x1920" || strings.Contains(req.Size, "1080p") {
				ratios["size"] = 1.5
			} else if strings.Contains(req.Size, "4k") {
				ratios["size"] = 2.0
			}
		}
	}
	if len(ratios) == 0 {
		return nil
	}
	return ratios
}

func (a *TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	return fmt.Sprintf("%s/v1/jobs", a.baseURL), nil
}

func (a *TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("X-API-Key", a.apiKey)
	req.Header.Set("User-Agent", "curl/8.4.0")
	req.Header.Set("User-Agent", "curl/8.4.0")
	return nil
}

func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	v, exists := c.Get("task_request")
	if !exists {
		return nil, fmt.Errorf("request not found in context")
	}
	req, ok := v.(relaycommon.TaskSubmitReq)
	if !ok {
		return nil, fmt.Errorf("invalid task request type")
	}

	jobReq, err := a.convertToAepiJobRequest(c, &req, info)
	if err != nil {
		return nil, err
	}

	data, err := common.Marshal(jobReq)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, requestBody)
}

func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, taskErr *taskdto.TaskError) {
	defer resp.Body.Close()
	responseBody, err := ReadMediaBody(resp.Body, 2<<20)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
		return
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusAccepted {
		taskErr = service.TaskErrorWrapperLocal(fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(responseBody)), "upstream_error", resp.StatusCode)
		return
	}

	var aepiResp AepiJobResponse
	if err := common.Unmarshal(responseBody, &aepiResp); err != nil {
		taskErr = service.TaskErrorWrapper(err, "unmarshal_response_failed", http.StatusInternalServerError)
		return
	}

	if strings.TrimSpace(aepiResp.Id) == "" {
		return "", nil, service.TaskErrorWrapperLocal(errors.New("provider returned no job id"), "invalid_response", http.StatusBadGateway)
	}
	ov := dto.NewOpenAIVideo()
	ov.ID = info.PublicTaskID
	ov.TaskID = info.PublicTaskID
	ov.CreatedAt = time.Now().Unix()
	ov.Model = info.OriginModelName
	c.JSON(http.StatusOK, ov)
	return aepiResp.Id, responseBody, nil
}

func (a *TaskAdaptor) FetchTask(baseUrl, key string, body map[string]any, proxy string) (*http.Response, error) {
	taskID, ok := body["task_id"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid task_id")
	}

	url := fmt.Sprintf("%s/v1/jobs/%s", strings.TrimRight(baseUrl, "/"), taskID)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("X-API-Key", key)
	req.Header.Set("User-Agent", "curl/8.4.0")

	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	resp, err := service.DoRelayRequest(client, req, req.URL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("provider status HTTP %d", resp.StatusCode)
	}
	data, err := ReadMediaBody(resp.Body, 2<<20)
	if err != nil {
		return nil, err
	}
	result := *resp
	result.Body = io.NopCloser(bytes.NewReader(data))
	return &result, nil
}

func (a *TaskAdaptor) absoluteOutputURL(u string) string {
	if !strings.HasPrefix(u, "/") {
		return u
	}
	base := strings.TrimRight(a.baseURL, "/")
	if base == "" {
		base = "https://videoapi.aerobox.eu.cc"
	}
	return base + u
}

func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	taskInfo := &relaycommon.TaskInfo{}
	var job AepiJobResponse
	if err := common.Unmarshal(respBody, &job); err != nil {
		return nil, errors.Wrap(err, "failed to unmarshal response body")
	}

	taskInfo.TaskID = job.Id
	taskInfo.Reason = job.Error

	switch strings.ToLower(job.Status) {
	case "queued":
		taskInfo.Status = model.TaskStatusSubmitted
		taskInfo.Progress = fmt.Sprintf("%d%%", job.Progress)
	case "processing":
		taskInfo.Status = model.TaskStatusInProgress
		taskInfo.Progress = fmt.Sprintf("%d%%", job.Progress)
	case "done":
		taskInfo.Status = model.TaskStatusSuccess
		taskInfo.Progress = "100%"
		if job.Output != nil && job.Output.Url != "" {
			taskInfo.Url = a.absoluteOutputURL(job.Output.Url)
		}
	case "error":
		taskInfo.Status = model.TaskStatusFailure
		taskInfo.Progress = "100%"
		if job.Error != "" {
			taskInfo.Reason = job.Error
		} else {
			taskInfo.Reason = "generation failed on aepi engine"
		}
	default:
		taskInfo.Status = model.TaskStatusInProgress
		taskInfo.Progress = fmt.Sprintf("%d%%", job.Progress)
	}

	return taskInfo, nil
}

func (a *TaskAdaptor) ConvertToOpenAIVideo(originTask *model.Task) ([]byte, error) {
	var job AepiJobResponse
	if len(originTask.Data) > 0 {
		_ = common.Unmarshal(originTask.Data, &job)
	}

	openAIVideo := dto.NewOpenAIVideo()
	openAIVideo.ID = originTask.TaskID
	openAIVideo.Status = originTask.Status.ToVideoStatus()
	openAIVideo.SetProgressStr(originTask.Progress)

	if job.CreatedAt > 0 {
		openAIVideo.CreatedAt = job.CreatedAt
	} else if originTask.SubmitTime > 0 {
		openAIVideo.CreatedAt = originTask.SubmitTime
	}
	if job.UpdatedAt > 0 {
		openAIVideo.CompletedAt = job.UpdatedAt
	} else if originTask.FinishTime > 0 {
		openAIVideo.CompletedAt = originTask.FinishTime
	}

	if originTask.Status == model.TaskStatusSuccess {
		resultURL := originTask.GetResultURL()
		if resultURL == "" && originTask.PrivateData.VideoStorage == nil && job.Output != nil {
			resultURL = a.absoluteOutputURL(job.Output.Url)
		}
		if resultURL != "" {
			openAIVideo.SetMetadata("url", resultURL)
		}
	}

	if job.Duration > 0 {
		openAIVideo.Seconds = fmt.Sprintf("%d", job.Duration)
	}

	if originTask.Status == model.TaskStatusFailure {
		failReason := originTask.FailReason
		if failReason == "" && job.Error != "" {
			failReason = job.Error
		}
		if failReason == "" {
			failReason = "Media generation failed"
		}
		openAIVideo.Error = &dto.OpenAIVideoError{
			Message: failReason,
			Code:    "task_failed",
		}
	}

	return common.Marshal(openAIVideo)
}

func (a *TaskAdaptor) GetModelList() []string {
	return AllModels
}

func (a *TaskAdaptor) GetChannelName() string {
	return "aepi"
}

// ============================================================================
// Helpers & Payload Converters
// ============================================================================

func (a *TaskAdaptor) convertToAepiJobRequest(c *gin.Context, req *relaycommon.TaskSubmitReq, info *relaycommon.RelayInfo) (*AepiJobRequest, error) {
	job := &AepiJobRequest{
		Prompt: req.Prompt,
	}

	// 1. Resolve source input if any (file upload, URL, base64)
	rawSource := req.InputReference
	if rawSource == "" && req.Image != "" {
		rawSource = req.Image
	}
	if rawSource == "" && len(req.Images) > 0 {
		rawSource = req.Images[0]
	}
	if req.Metadata != nil {
		if s, ok := req.Metadata["source"].(string); ok && s != "" {
			rawSource = s
		}
	}

	start, _ := req.Metadata["start_frame"].(string)
	if start == "" {
		start, _ = req.Metadata["startFrame"].(string)
	}
	end, _ := req.Metadata["end_frame"].(string)
	if end == "" {
		end, _ = req.Metadata["endFrame"].(string)
	}
	// image_url is a compatibility alias for the same start frame.
	if rawSource == start && req.InputReference == start && req.Metadata["source"] == nil {
		rawSource = ""
	}
	sourceID, err := a.resolveSource(c, rawSource)
	if err != nil {
		return nil, fmt.Errorf("failed to process reference source: %w", err)
	}

	// 2. Determine the official operation. The Aepi API has no generic "edit"
	// or "image_edit" operation: image editing is "image" with the photo in
	// referenceImages, video editing uses "create" with the clip in
	// videoReferences on models that accept reference videos.
	requestedOperation := ""
	if req.Metadata != nil {
		if op, ok := req.Metadata["operation"].(string); ok {
			requestedOperation = op
		}
	}
	modelName := strings.ToLower(strings.TrimSpace(info.UpstreamModelName))
	if modelName == "" {
		modelName = strings.ToLower(strings.TrimSpace(req.Model))
	}
	operation, editIntent, opErr := resolveAepiOperation(requestedOperation, modelName)
	if opErr != nil {
		return nil, opErr
	}
	job.Operation = operation

	// 3. Determine Model (engine tools carry no model)
	if aepiToolOperationWithoutModel(operation) {
		job.Model = ""
	} else if modelName != "" && !isUtilityModelName(modelName) {
		job.Model = modelName
	} else if strings.HasPrefix(operation, "image") {
		job.Model = "gpt-image-2.6-sunburst"
	} else {
		job.Model = "seedance-2.0-fast"
	}

	// 4. Duration
	duration := req.Duration
	if duration <= 0 && req.Seconds != "" {
		if s, err := strconv.Atoi(req.Seconds); err == nil {
			duration = s
		}
	}
	if req.Metadata != nil {
		if d, ok := req.Metadata["duration"].(float64); ok && d > 0 {
			duration = int(d)
		} else if d, ok := req.Metadata["duration"].(int); ok && d > 0 {
			duration = d
		}
	}
	if duration > 0 {
		minDur, maxDur := 2, 30
		if entry, known := videoModelConstraints[modelName]; known && entry.MinDur > 0 && entry.MaxDur > 0 {
			minDur, maxDur = entry.MinDur, entry.MaxDur
		}
		if duration < minDur {
			duration = minDur
		} else if duration > maxDur {
			duration = maxDur
		}
		job.Duration = duration
	}

	// 5. Aspect and Resolution
	// The studio sends its aspect (ratio) and quality explicitly; they win
	// over anything derivable from the size field, and they were already
	// checked against the catalog of the model in ValidateRequestAndSetAction.
	aspect, resolution := parseAspectAndResolution(req.Size)
	if req.Metadata != nil {
		if asp, ok := req.Metadata["aspect"].(string); ok && asp != "" {
			aspect = asp
		}
		if res, ok := req.Metadata["resolution"].(string); ok && res != "" {
			resolution = res
		}
		if style, ok := req.Metadata["style"].(string); ok && style != "" {
			job.Style = style
		}
		if fit, ok := req.Metadata["fit"].(string); ok && fit != "" {
			job.Fit = fit
		}
		if engine, ok := req.Metadata["engine"].(string); ok && engine != "" {
			job.Engine = engine
		}
		if audio, ok := req.Metadata["audio"].(bool); ok {
			job.Audio = &audio
		}
		if operation == "upscale" || operation == "video_upscale" {
			if fps, ok := req.Metadata["fps"].(float64); ok && fps > 0 {
				job.FPS = int(fps)
			} else if fps, ok := req.Metadata["fps"].(int); ok && fps > 0 {
				job.FPS = fps
			}
			if factor, ok := req.Metadata["factor"].(float64); ok && factor > 0 {
				job.Factor = int(factor)
			} else if factor, ok := req.Metadata["factor"].(int); ok && factor > 0 {
				job.Factor = factor
			}
		}
	}
	// Explicit user selections win over legacy metadata and derived size.
	if ratio := strings.TrimSpace(strings.ToLower(req.Ratio)); ratio != "" {
		aspect = ratio
	}
	if quality := strings.TrimSpace(strings.ToLower(req.Quality)); quality != "" {
		resolution = quality
	}
	if aspect != "" {
		job.Aspect = aspect
	}
	if resolution != "" {
		job.Resolution = resolution
	}

	if req.Metadata != nil {
		if start != "" {
			job.StartFrame, err = a.resolveSource(c, start)
			if err != nil {
				return nil, err
			}
		}
		if end != "" {
			job.EndFrame, err = a.resolveSource(c, end)
			if err != nil {
				return nil, err
			}
		}

		var refs []string
		switch value := req.Metadata["reference_images"].(type) {
		case []string:
			refs = value
		case []any:
			for _, ref := range value {
				if refString, ok := ref.(string); ok {
					refs = append(refs, refString)
				}
			}
		}
		job.ReferenceImages, err = a.ResolveReferences(c, refs)
		if err != nil {
			return nil, err
		}

		if neg, ok := req.Metadata["negative_prompt"].(string); ok && neg != "" {
			job.NegativePrompt = neg
		} else if neg, ok := req.Metadata["negativePrompt"].(string); ok && neg != "" {
			job.NegativePrompt = neg
		}
	}

	// 6. Place the resolved source in the field the official operation expects.
	if sourceID != "" {
		switch {
		case operation == "image":
			// Edit image: the photo goes in referenceImages, never as source.
			job.ReferenceImages = append([]string{sourceID}, job.ReferenceImages...)
		case editIntent:
			// Video edit through a model that accepts reference videos.
			job.VideoReferences = append([]string{sourceID}, job.VideoReferences...)
		default:
			job.Source = sourceID
		}
	}
	if operation == "video_retake" {
		seconds := req.Duration
		if seconds <= 0 {
			seconds = 5
		}
		if seconds < 2 {
			seconds = 2
		}
		if seconds > 20 {
			seconds = 20
		}
		job.Start = 0
		job.Seconds = seconds
		job.Mode = "video"
	}

	return job, nil
}

// VideoEditingUnsupportedMessage is the stored Studio error when a video
// edit targets a model that cannot accept reference videos. The console
// translates this exact string for the reader's language, so keep it stable.
const VideoEditingUnsupportedMessage = "The selected model does not support video editing. Choose a model that accepts reference videos or generate without a source video."

var errVideoEditingUnsupported = errors.New(VideoEditingUnsupportedMessage)

// aepiOfficialOperations is the operation set of GET /v1/models (2026-12-24).
// Any other operation (including the removed "edit", "image_edit" and "dub"
// aliases) is rejected or remapped before a job is created.
var aepiOfficialOperations = map[string]struct{}{
	"create": {}, "rescale": {}, "image": {}, "speech": {}, "sound": {}, "music": {},
	"relight": {}, "image_upscale": {}, "inpaint": {}, "stylize": {}, "storyboard": {},
	"reframe": {}, "lip_sync": {}, "remove_subtitles": {}, "video_upscale": {},
	"video_retake": {}, "video_extend": {}, "video_reframe": {}, "shot_edit": {},
	"resize": {}, "extract_frame": {}, "merge": {}, "breakdown": {}, "gif": {},
}

func normalizeAepiOperationAlias(operation string) string {
	switch strings.ToLower(strings.TrimSpace(operation)) {
	case "", "auto":
		return ""
	case "upscale":
		return "video_upscale"
	case "image-upscale":
		return "image_upscale"
	case "image_edit":
		return "image"
	case "dub":
		return "lip_sync"
	default:
		return strings.ToLower(strings.TrimSpace(operation))
	}
}

func isOfficialAepiOperation(operation string) bool {
	_, ok := aepiOfficialOperations[operation]
	return ok
}

// resolveAepiOperation maps a requested operation and model onto an official
// Aepi operation. Studio sends "edit" for a video edit; the provider has no
// generic edit operation, so image edits become "image" (photo in
// referenceImages) and video edits become "create" on models that accept
// reference videos. Anything else fails with a clear message instead of an
// upstream Unknown operation error.
func resolveAepiOperation(operation, modelName string) (resolved string, editIntent bool, err error) {
	op := normalizeAepiOperationAlias(operation)
	modelName = strings.ToLower(strings.TrimSpace(modelName))
	if op == "edit" {
		if IsImageModel(modelName) {
			return "image", false, nil
		}
		if SupportsVideoReferences(modelName) {
			return "create", true, nil
		}
		// The official Retake tool changes the requested part of an existing
		// video with a prompt (video_retake; 2-20 s, default whole short clip).
		// Studio sends "edit" for a model whose video editing setting is on;
		// using the official tool keeps that promise for video models whose
		// catalogue entry has no referenceVideos support, instead of rejecting
		// the edit locally or sending the removed "edit" operation upstream.
		return "video_retake", false, nil
	}
	if op == "" {
		switch modelName {
		case "music":
			return "music", false, nil
		case "rescale":
			return "rescale", false, nil
		case "upscale", "video_upscale":
			return "video_upscale", false, nil
		case "image_upscale", "image-upscale":
			return "image_upscale", false, nil
		case "dub", "lip_sync":
			return "lip_sync", false, nil
		}
		if IsImageModel(modelName) {
			return "image", false, nil
		}
		return "create", false, nil
	}
	if !isOfficialAepiOperation(op) {
		return "", false, fmt.Errorf("unsupported Aepi operation %q", op)
	}
	return op, false, nil
}

func aepiToolOperationWithoutModel(operation string) bool {
	switch operation {
	case "music", "rescale", "resize", "extract_frame", "merge", "breakdown",
		"video_upscale", "image_upscale", "lip_sync":
		return true
	}
	return false
}

func isUtilityModelName(modelName string) bool {
	switch strings.ToLower(strings.TrimSpace(modelName)) {
	case "music", "rescale", "upscale", "video_upscale", "image_upscale",
		"image-upscale", "dub", "lip_sync", "resize", "extract_frame", "merge", "breakdown":
		return true
	}
	return false
}

func promptOptionalOperation(operation, modelName string) bool {
	switch operation {
	case "rescale", "resize", "extract_frame", "merge", "breakdown", "lip_sync",
		"remove_subtitles", "video_upscale", "video_retake", "video_extend",
		"video_reframe", "image_upscale":
		return true
	}
	return isUtilityModelName(modelName)
}

func parseAspectAndResolution(size string) (aspect string, resolution string) {
	size = strings.TrimSpace(strings.ToLower(size))
	switch size {
	case "1920x1080":
		return "16:9", "1080p"
	case "1280x720":
		return "16:9", "720p"
	case "1080x1920":
		return "9:16", "1080p"
	case "720x1280":
		return "9:16", "720p"
	case "1024x1024":
		return "1:1", "1080p"
	case "720x720":
		return "1:1", "720p"
	case "2520x1080":
		return "21:9", "1080p"
	case "1680x720":
		return "21:9", "720p"
	case "1440x1080":
		return "4:3", "1080p"
	case "960x720":
		return "4:3", "720p"
	case "1080x1440":
		return "3:4", "1080p"
	case "720x960":
		return "3:4", "720p"
	case "1620x1080":
		return "3:2", "1080p"
	case "1080x720":
		return "3:2", "720p"
	case "1080x1620":
		return "2:3", "1080p"
	case "720x1080":
		return "2:3", "720p"
	case "1080x1350":
		return "4:5", "1080p"
	case "720x900":
		return "4:5", "720p"
	case "1350x1080":
		return "5:4", "1080p"
	case "900x720":
		return "5:4", "720p"
	case "16:9", "9:16", "1:1", "4:3", "3:4", "3:2", "2:3", "21:9", "4:5", "5:4", "auto":
		return size, "720p"
	case "720p", "1080p", "4k":
		return "16:9", size
	default:
		return "", ""
	}
}

func (a *TaskAdaptor) ResolveReferences(c *gin.Context, refs []string) ([]string, error) {
	if len(refs) > 50 {
		return nil, errors.New("too many media references")
	}
	var ids []string
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" {
			return nil, errors.New("empty media reference")
		}
		id, err := a.resolveSource(c, ref)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func ReadMediaBody(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, errors.New("invalid or oversized media body")
	}
	return data, nil
}

const maxSourceBytes = service.StudioReferenceMaxMiB << 20

func (a *TaskAdaptor) resolveSource(c *gin.Context, rawSource string) (string, error) {
	rawSource = strings.TrimSpace(rawSource)
	if strings.HasPrefix(rawSource, "upload_") {
		return rawSource, nil
	}

	// 1. Check if multipart form contains uploaded file
	if rawSource == "" && c != nil && c.Request != nil && strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
		if mf, err := c.MultipartForm(); err == nil && mf != nil {
			for _, key := range []string{"input_reference", "image", "source", "file"} {
				if files, ok := mf.File[key]; ok && len(files) > 0 {
					fh := files[0]
					f, err := fh.Open()
					if err != nil {
						return "", errors.New("media attachment unavailable")
					}
					defer f.Close()
					data, err := ReadMediaBody(f, maxSourceBytes)
					if err != nil {
						return "", err
					}
					return a.uploadBinary(c, fh.Filename, http.DetectContentType(data), data)
				}
			}
		}
	}

	if rawSource == "" {
		return "", nil
	}

	// 2. Base64 Data URI
	if strings.HasPrefix(rawSource, "data:") {
		idx := strings.Index(rawSource, ",")
		if idx == -1 {
			return "", errors.New("invalid data URI")
		}
		header := rawSource[:idx]
		payload := rawSource[idx+1:]
		mimeType := "image/png"
		ext := ".png"
		if strings.HasPrefix(header, "data:") && strings.Contains(header, ";") {
			mimeType = strings.TrimPrefix(strings.Split(header, ";")[0], "data:")
			if strings.Contains(mimeType, "jpeg") || strings.Contains(mimeType, "jpg") {
				ext = ".jpg"
			} else if strings.Contains(mimeType, "mp4") {
				ext = ".mp4"
			} else if strings.Contains(mimeType, "mp3") {
				ext = ".mp3"
			} else if strings.Contains(mimeType, "webp") {
				ext = ".webp"
			}
		}
		data, err := ReadMediaBody(base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload)), maxSourceBytes)
		if err != nil {
			return "", fmt.Errorf("failed to decode base64 source: %w", err)
		}
		return a.uploadBinary(c, "source"+ext, mimeType, data)
	}

	// 3. HTTP / HTTPS URL
	if strings.HasPrefix(rawSource, "http://") || strings.HasPrefix(rawSource, "https://") {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()
		resp, err := service.FetchStudioReference(ctx, rawSource)
		if err != nil {
			return "", errors.New("remote media unavailable")
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			c.Set(channel.ProviderRateLimited, true)
			c.Header("Retry-After", resp.Header.Get("Retry-After"))
		}
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("failed to download remote source URL, status: %d", resp.StatusCode)
		}
		data, err := ReadMediaBody(resp.Body, maxSourceBytes)
		if err != nil {
			return "", fmt.Errorf("failed to read remote source data: %w", err)
		}
		contentType := resp.Header.Get("Content-Type")
		if contentType == "" {
			contentType = http.DetectContentType(data)
		}
		u, _ := url.Parse(rawSource)
		return a.uploadBinary(c, path.Base(u.Path), contentType, data)
	}

	return rawSource, nil
}

func (a *TaskAdaptor) uploadBinary(c *gin.Context, filename, contentType string, data []byte) (string, error) {
	client, err := service.GetHttpClientWithProxy(a.proxy)
	if err != nil {
		return "", err
	}
	if filename == "" {
		filename = "source.png"
	}
	uploadURL := fmt.Sprintf("%s/v1/uploads?name=%s", a.baseURL, url.QueryEscape(filename))
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, uploadURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("X-API-Key", a.apiKey)
	req.Header.Set("User-Agent", "curl/8.4.0")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	} else {
		req.Header.Set("Content-Type", "application/octet-stream")
	}

	resp, err := channel.DoMediaRequest(c, client, req)
	if err != nil {
		return "", errors.New("provider upload unavailable")
	}
	defer resp.Body.Close()
	respBody, err := ReadMediaBody(resp.Body, 64<<10)
	if err != nil {
		return "", fmt.Errorf("failed to read upload response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("aepi upload returned %d", resp.StatusCode)
	}

	var upRes AepiUploadResponse
	if err := common.Unmarshal(respBody, &upRes); err != nil {
		return "", fmt.Errorf("failed to parse aepi upload response: %w", err)
	}
	if upRes.Id == "" {
		return "", errors.New("aepi upload returned empty id")
	}
	return upRes.Id, nil
}
