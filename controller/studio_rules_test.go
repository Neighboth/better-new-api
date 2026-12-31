package controller

import (
	"bytes"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioVideoRouteRejectsInvalidCountersAndWeightedOrConditionalExcessBeforeRelay(t *testing.T) {
	setting := operation_setting.GetPlaygroundSetting()
	original := setting.VideoModels
	t.Cleanup(func() { setting.VideoModels = original })
	setting.VideoModels = []operation_setting.MediaModel{{
		Model: "reference-budget", ReferenceImage: true, MaxReferenceImages: 5,
		AudioReference: true, MaxAudioReferences: 3, VideoReference: true, MaxVideoReferences: 10,
		ReferenceVideoWeight: 3, MaxTotalReferences: 5,
		Constraints: []operation_setting.MediaModelConstraint{{MinAudioReferences: 1, MaxVideoReferences: 1}},
	}}
	for _, test := range []struct{ name, metadata, message string }{
		{"weighted excess", `{"reference_images":["i","v1","v2"],"reference_image_count":1,"reference_audio_count":0,"reference_video_count":2}`, "shared reference budget"},
		{"audio condition", `{"reference_images":["a","v1","v2"],"reference_image_count":0,"reference_audio_count":1,"reference_video_count":2}`, "at most 1 video"},
		{"fractional counter", `{"reference_images":["v"],"reference_image_count":0.5,"reference_video_count":1}`, "counts do not match"},
		{"negative counter", `{"reference_images":[],"reference_image_count":-1}`, "counts do not match"},
		{"huge counter", `{"reference_images":[],"reference_image_count":1e100}`, "counts do not match"},
		{"string counter", `{"reference_images":[],"reference_image_count":"0"}`, "counts do not match"},
		{"missing image counter", `{"reference_images":["v"],"reference_video_count":1}`, "counts do not match"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "audio condition" {
				setting.VideoModels[0].MaxTotalReferences = 15
			} else {
				setting.VideoModels[0].MaxTotalReferences = 5
			}
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", bytes.NewBufferString(`{"model":"reference-budget","prompt":"ok","metadata":`+test.metadata+`}`))
			setStudioSessionFixture(c, 42)
			PlaygroundVideo(c)
			assert.Contains(t, response.Body.String(), test.message)
		})
	}
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	assert.True(t, enforceStudioVideoRules(c, &relaycommon.TaskSubmitReq{Model: "reference-budget", Prompt: "ok", Metadata: map[string]interface{}{
		"reference_images": []string{"i", "a", "v"}, "reference_image_count": 1, "reference_audio_count": 1, "reference_video_count": 1,
	}}))
}

func TestStudioReferenceCounterRejectsNonFiniteValues(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		count, explicit := metadataCount(map[string]interface{}{"reference_image_count": value}, "reference_image_count")
		assert.True(t, explicit)
		assert.Negative(t, count)
	}
}

func TestStudioPromptLengthMatchesBrowserCharacterLimit(t *testing.T) {
	assert.Equal(t, 4, studioPromptLength("A😀B"))
	assert.Equal(t, "A😀", truncateStudioPrompt("A😀B", 3))
	assert.Equal(t, "A", truncateStudioPrompt("A😀B", 2))
}

func TestStudioConfiguredModelEnforcesPromptAndSharedReferenceLimits(t *testing.T) {
	setting := operation_setting.GetPlaygroundSetting()
	originalImages, originalVideos := setting.ImageModels, setting.VideoModels
	t.Cleanup(func() {
		setting.ImageModels, setting.VideoModels = originalImages, originalVideos
	})
	configured := operation_setting.MediaModel{
		Model: "quota-model", ReferenceImage: true, MaxReferenceImages: 5,
		AudioReference: true, MaxAudioReferences: 3,
		VideoReference: true, MaxVideoReferences: 10,
		MaxTotalReferences: 3, MaxPromptLength: 4,
		Constraints: []operation_setting.MediaModelConstraint{{
			Qualities: []string{"high"}, MaxPromptLength: 3,
		}},
	}
	setting.ImageModels = []operation_setting.MediaModel{configured}
	setting.VideoModels = []operation_setting.MediaModel{configured}
	for _, test := range []struct {
		name    string
		kind    string
		prompt  string
		quality string
		media   map[string]interface{}
		allowed bool
		message string
	}{
		{name: "image Unicode boundary", kind: "image", prompt: "A😀B", allowed: true},
		{name: "video Unicode boundary", kind: "video", prompt: "A😀B", allowed: true},
		{name: "image over prompt limit", kind: "image", prompt: "A😀BC", message: "Prompt exceeds"},
		{name: "video conditional prompt limit", kind: "video", prompt: "A😀B", quality: "high", message: "Prompt exceeds"},
		{name: "image conditional prompt limit", kind: "image", prompt: "A😀B", quality: "high", message: "Prompt exceeds"},
		{name: "image shared reference limit", kind: "image", prompt: "ok", media: map[string]interface{}{
			"reference_images": []string{"image-a", "image-b", "image-c", "image-d"},
		}, message: "reference file(s) combined"},
		{name: "video independent caps within shared boundary", kind: "video", prompt: "ok", media: map[string]interface{}{
			"reference_images":      []string{"image-a", "audio-a", "video-a"},
			"reference_image_count": 1, "reference_audio_count": 1, "reference_video_count": 1,
		}, allowed: true},
		{name: "video shared quota with individually valid caps", kind: "video", prompt: "ok", media: map[string]interface{}{
			"reference_images":      []string{"image-a", "audio-a", "video-a", "video-b"},
			"reference_image_count": 1, "reference_audio_count": 1, "reference_video_count": 2,
		}, message: "reference file(s) combined"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(response)
			var allowed bool
			if test.kind == "image" {
				allowed = enforceStudioImageRules(context, configured.Model, "", test.quality, "", test.prompt, test.media)
			} else {
				allowed = enforceStudioVideoRules(context, &relaycommon.TaskSubmitReq{
					Model: configured.Model, Prompt: test.prompt, Quality: test.quality, Metadata: test.media,
				})
			}
			require.Equal(t, test.allowed, allowed)
			if test.allowed {
				assert.Empty(t, response.Body.String())
				return
			}
			var body struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			assert.False(t, body.Success)
			assert.Contains(t, body.Message, test.message)
		})
	}
}

func TestStudioCombinedReferenceQuotaRejectsExcessAndIncorrectCounts(t *testing.T) {
	gin.SetMode(gin.TestMode)

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	assert.False(t, studioReferencesWithinCaps(context, "video-model", 5, 1, 10, 16, 15))

	response = httptest.NewRecorder()
	context, _ = gin.CreateTestContext(response)
	assert.False(t, studioReferencesWithinCaps(context, "video-model", 5, 1, 9, 16, 20))

	response = httptest.NewRecorder()
	context, _ = gin.CreateTestContext(response)
	assert.True(t, studioReferencesWithinCaps(context, "video-model", 5, 1, 10, 16, 16))
}
