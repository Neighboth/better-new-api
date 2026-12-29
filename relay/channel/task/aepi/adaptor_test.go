package aepi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	rootcommon "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAepiTaskPollRateLimitDoesNotBlockLaterPoll(t *testing.T) {
	service.InitHttpClient()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/jobs/job_fixture", r.URL.Path)
		assert.Equal(t, "Bearer fixture-key", r.Header.Get("Authorization"))
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "90001")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"id":"job_fixture","status":"done"}`))
	}))
	t.Cleanup(server.Close)
	adaptor := &TaskAdaptor{}
	_, err := adaptor.FetchTask(server.URL, "fixture-key", map[string]any{"task_id": "job_fixture"}, "")
	require.Error(t, err)
	assert.ErrorContains(t, err, "HTTP 429")
	response, err := adaptor.FetchTask(server.URL, "fixture-key", map[string]any{"task_id": "job_fixture"}, "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.EqualValues(t, 2, calls.Load())
}

func TestParseAspectAndResolution(t *testing.T) {
	tests := []struct {
		size           string
		wantAspect     string
		wantResolution string
	}{
		{"1920x1080", "16:9", "1080p"},
		{"1280x720", "16:9", "720p"},
		{"1080x1920", "9:16", "1080p"},
		{"720x1280", "9:16", "720p"},
		{"1024x1024", "1:1", "1080p"},
		{"720x720", "1:1", "720p"},
		{"2520x1080", "21:9", "1080p"},
		{"1680x720", "21:9", "720p"},
		{"16:9", "16:9", "720p"},
		{"9:16", "9:16", "720p"},
		{"1:1", "1:1", "720p"},
		{"720p", "16:9", "720p"},
		{"1080p", "16:9", "1080p"},
		{"4k", "16:9", "4k"},
	}

	for _, tt := range tests {
		t.Run(tt.size, func(t *testing.T) {
			aspect, res := parseAspectAndResolution(tt.size)
			assert.Equal(t, tt.wantAspect, aspect)
			assert.Equal(t, tt.wantResolution, res)
		})
	}
}

func TestConvertToAepiJobRequest_Video(t *testing.T) {
	adaptor := &TaskAdaptor{
		baseURL: "https://videoapi.aerobox.eu.cc",
		apiKey:  "sk_live_test",
	}

	req := &relaycommon.TaskSubmitReq{
		Prompt:   "A cinematic cyber city shot",
		Size:     "1920x1080",
		Duration: 6,
		Metadata: map[string]interface{}{
			"style": "cinematic",
		},
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "seedance-2.5",
		},
	}

	job, err := adaptor.convertToAepiJobRequest(nil, req, info)
	assert.NoError(t, err)
	assert.Equal(t, "create", job.Operation)
	assert.Equal(t, "seedance-2.5", job.Model)
	assert.Equal(t, "A cinematic cyber city shot", job.Prompt)
	assert.Equal(t, 6, job.Duration)
	assert.Equal(t, "16:9", job.Aspect)
	assert.Equal(t, "1080p", job.Resolution)
	assert.Equal(t, "cinematic", job.Style)
}

func TestVideoExplicitQualityAndRatioOverrideLegacyMetadata(t *testing.T) {
	req := &relaycommon.TaskSubmitReq{
		Prompt: "A short video", Quality: "720p", Ratio: "9:16", Duration: 5,
		Size:     "1920x1080",
		Metadata: map[string]interface{}{"resolution": "1080p", "aspect": "16:9"},
	}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "seedance-2.0-fast"}}
	job, err := (&TaskAdaptor{}).convertToAepiJobRequest(nil, req, info)
	assert.NoError(t, err)
	assert.Equal(t, "720p", job.Resolution)
	assert.Equal(t, "9:16", job.Aspect)
	assert.Equal(t, 5, job.Duration)
}

func TestConvertToAepiJobRequestKeepsTopLevelReferenceImages(t *testing.T) {
	var req relaycommon.TaskSubmitReq
	require.NoError(t, rootcommon.Unmarshal([]byte(`{"prompt":"A short video","reference_images":["upload_reference"]}`), &req))

	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "seedance-2.0-fast"},
	}
	job, err := (&TaskAdaptor{}).convertToAepiJobRequest(nil, &req, info)
	require.NoError(t, err)
	assert.Equal(t, []string{"upload_reference"}, job.ReferenceImages)
}

func TestConvertToAepiJobRequest_Music(t *testing.T) {
	adaptor := &TaskAdaptor{
		baseURL: "https://videoapi.aerobox.eu.cc",
		apiKey:  "sk_live_test",
	}

	req := &relaycommon.TaskSubmitReq{
		Prompt: "A warm ambient drone",
		Model:  "music",
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "music",
		},
	}

	job, err := adaptor.convertToAepiJobRequest(nil, req, info)
	assert.NoError(t, err)
	assert.Equal(t, "music", job.Operation)
	// Music must omit model!
	assert.Equal(t, "", job.Model)
	assert.Equal(t, "A warm ambient drone", job.Prompt)
}

func TestConvertToAepiJobRequest_Rescale(t *testing.T) {
	adaptor := &TaskAdaptor{
		baseURL: "https://videoapi.aerobox.eu.cc",
		apiKey:  "sk_live_test",
	}

	req := &relaycommon.TaskSubmitReq{
		Model: "rescale",
		Size:  "1:1",
		Metadata: map[string]interface{}{
			"source": "upload_abc123",
			"fit":    "cover",
		},
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "rescale",
		},
	}

	job, err := adaptor.convertToAepiJobRequest(nil, req, info)
	assert.NoError(t, err)
	assert.Equal(t, "rescale", job.Operation)
	assert.Equal(t, "", job.Model)
	assert.Equal(t, "upload_abc123", job.Source)
	assert.Equal(t, "cover", job.Fit)
	assert.Equal(t, "1:1", job.Aspect)
}

func TestParseTaskResultUsesChannelBaseURL(t *testing.T) {
	adaptor := &TaskAdaptor{baseURL: "https://aepi-mirror.example"}
	info, err := adaptor.ParseTaskResult([]byte(`{
		"id": "job_123",
		"status": "done",
		"progress": 100,
		"output": {"url": "/v1/files/out-123.mp4"}
	}`))
	assert.NoError(t, err)
	assert.Equal(t, model.TaskStatusSuccess, info.Status)
	assert.Equal(t, "https://aepi-mirror.example/v1/files/out-123.mp4", info.Url)
}

func TestConvertToAepiJobRequest_UpscaleForwardsFPS(t *testing.T) {
	adaptor := &TaskAdaptor{baseURL: "https://videoapi.aerobox.eu.cc"}
	req := &relaycommon.TaskSubmitReq{
		Model: "upscale",
		Metadata: map[string]interface{}{
			"source": "upload_abc123",
			"fps":    float64(60),
			"factor": float64(4),
		},
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "upscale"},
	}
	job, err := adaptor.convertToAepiJobRequest(nil, req, info)
	assert.NoError(t, err)
	assert.Equal(t, "video_upscale", job.Operation)
	assert.Equal(t, 60, job.FPS)
	assert.Equal(t, 4, job.Factor)
}

func TestConvertToAepiJobRequest_ImageEditUsesOfficialImageOperation(t *testing.T) {
	for _, requested := range []string{"edit", "image_edit"} {
		t.Run(requested, func(t *testing.T) {
			adaptor := &TaskAdaptor{baseURL: "https://videoapi.aerobox.eu.cc"}
			req := &relaycommon.TaskSubmitReq{
				Prompt:   "Make the sky teal",
				Model:    "nano-banana-2",
				Metadata: map[string]interface{}{"operation": requested, "source": "upload_image_1"},
			}
			info := &relaycommon.RelayInfo{
				ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "nano-banana-2"},
			}

			job, err := adaptor.convertToAepiJobRequest(nil, req, info)

			require.NoError(t, err)
			assert.Equal(t, "image", job.Operation)
			assert.Empty(t, job.Source, "image edits must not use the source field")
			assert.Equal(t, []string{"upload_image_1"}, job.ReferenceImages)
			assert.Equal(t, "nano-banana-2", job.Model)
		})
	}
}

func TestConvertToAepiJobRequest_VideoEditUsesReferenceVideosWhenSupported(t *testing.T) {
	adaptor := &TaskAdaptor{baseURL: "https://videoapi.aerobox.eu.cc"}
	req := &relaycommon.TaskSubmitReq{
		Prompt:   "Replace the background with a snowy mountain",
		Model:    "seedance-2.0",
		Metadata: map[string]interface{}{"operation": "edit", "source": "upload_video_1"},
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "seedance-2.0"},
	}

	job, err := adaptor.convertToAepiJobRequest(nil, req, info)

	require.NoError(t, err)
	assert.Equal(t, "create", job.Operation)
	assert.Empty(t, job.Source, "video edits must not send an unknown edit operation or source")
	assert.Equal(t, []string{"upload_video_1"}, job.VideoReferences)
	assert.Equal(t, "seedance-2.0", job.Model)
}

func TestConvertToAepiJobRequest_VideoEditWithoutReferenceVideoSupportUsesOfficialRetake(t *testing.T) {
	adaptor := &TaskAdaptor{baseURL: "https://videoapi.aerobox.eu.cc"}
	req := &relaycommon.TaskSubmitReq{
		Prompt:   "Make it rain",
		Model:    "veo-3.1",
		Duration: 8,
		Metadata: map[string]interface{}{"operation": "edit", "source": "upload_video_1"},
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "veo-3.1"},
	}

	job, err := adaptor.convertToAepiJobRequest(nil, req, info)

	require.NoError(t, err)
	assert.Equal(t, "video_retake", job.Operation)
	assert.Equal(t, "upload_video_1", job.Source)
	assert.Empty(t, job.VideoReferences)
	assert.Equal(t, 0, job.Start)
	assert.Equal(t, 8, job.Seconds)
	assert.Equal(t, "video", job.Mode)
	assert.Equal(t, "veo-3.1", job.Model)
}

func TestConvertToAepiJobRequest_VideoRetakeClampsDurationToToolRange(t *testing.T) {
	adaptor := &TaskAdaptor{baseURL: "https://videoapi.aerobox.eu.cc"}
	req := &relaycommon.TaskSubmitReq{
		Prompt:   "Change the sky",
		Model:    "kling-4.0",
		Duration: 30,
		Metadata: map[string]interface{}{"operation": "edit", "source": "upload_video_1"},
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "kling-4.0"},
	}

	job, err := adaptor.convertToAepiJobRequest(nil, req, info)

	require.NoError(t, err)
	assert.Equal(t, "video_retake", job.Operation)
	assert.Equal(t, 20, job.Seconds)
}

func TestValidateRequestAcceptsVideoEditOnAnyAepiVideoModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body := `{"model":"veo-3.1","prompt":"Make it rain","duration":6,"metadata":{"operation":"edit","source":"upload_video_1"}}`
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	info := &relaycommon.RelayInfo{
		ChannelMeta:   &relaycommon.ChannelMeta{UpstreamModelName: "veo-3.1"},
		TaskRelayInfo: &relaycommon.TaskRelayInfo{},
	}

	taskErr := (&TaskAdaptor{}).ValidateRequestAndSetAction(c, info)

	require.Nil(t, taskErr)
}

func TestConvertToOpenAIVideo(t *testing.T) {
	adaptor := &TaskAdaptor{}
	originTask := &model.Task{
		TaskID:     "task_999",
		Status:     model.TaskStatusSuccess,
		Progress:   "100%",
		SubmitTime: 1731180000,
		FinishTime: 1731180030,
		Data: []byte(`{
			"id": "job_123",
			"status": "done",
			"progress": 100,
			"duration": 5,
			"output": {
				"url": "/files/out-123.mp4",
				"name": "out-123.mp4"
			}
		}`),
	}

	bytes, err := adaptor.ConvertToOpenAIVideo(originTask)
	assert.NoError(t, err)

	var video dto.OpenAIVideo
	err = jsonUnmarshal(bytes, &video)
	assert.NoError(t, err)
	assert.Equal(t, "task_999", video.ID)
	assert.Equal(t, "completed", video.Status)
	assert.Equal(t, "https://videoapi.aerobox.eu.cc/files/out-123.mp4", video.Metadata["url"])
	assert.Equal(t, "5", video.Seconds)
	originTask.Status = model.TaskStatusFailure
	originTask.FailReason = "Video storage quota is full"
	failed, err := adaptor.ConvertToOpenAIVideo(originTask)
	require.NoError(t, err)
	assert.NotContains(t, string(failed), "out-123.mp4")
	assert.Contains(t, string(failed), originTask.FailReason)
}

func jsonUnmarshal(data []byte, v any) error {
	gin.SetMode(gin.TestMode)
	return json.Unmarshal(data, v)
}
