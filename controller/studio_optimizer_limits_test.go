package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioOptimizerAppliesSelectedModelPromptLimitOnRealRelayPath(t *testing.T) {
	previousDB := model.DB
	initModelListColumnNames(t)
	model.DB = previousDB
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}, &model.UserIPActivity{}))
	oldRedis, oldCache := common.RedisEnabled, common.MemoryCacheEnabled
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	t.Cleanup(func() { common.RedisEnabled, common.MemoryCacheEnabled = oldRedis, oldCache })
	setting := operation_setting.GetPlaygroundSetting()
	oldSetting := *setting
	t.Cleanup(func() { *setting = oldSetting })
	setting.PromptOptimizerModel = "fixture-optimizer"
	setting.StudioPromptSearchEnabled = false
	configured := operation_setting.MediaModel{Model: "fixture-media", MaxPromptLength: 6, DefaultRatio: "1:1", Ratios: []string{"1:1", "9:16"}, Constraints: []operation_setting.MediaModelConstraint{{Ratios: []string{"9:16"}, MaxPromptLength: 3}}}
	setting.ImageModels, setting.VideoModels = []operation_setting.MediaModel{configured}, []operation_setting.MediaModel{configured}
	type capturedRequest struct {
		prompt string
		images []string
	}
	requests := make(chan capturedRequest, 10)
	useSearchTools := false
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Content interface{} `json:"content"`
			} `json:"messages"`
		}
		if err := common.DecodeJson(r.Body, &request); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		parts, ok := request.Messages[1].Content.([]interface{})
		if !ok {
			t.Error("missing vision prompt")
			w.WriteHeader(400)
			return
		}
		part, ok := parts[0].(map[string]interface{})
		if !ok {
			t.Error("missing prompt text")
			w.WriteHeader(400)
			return
		}
		text, _ := part["text"].(string)
		capture := capturedRequest{prompt: text}
		for _, raw := range parts {
			entry, _ := raw.(map[string]interface{})
			if image, ok := entry["image_url"].(map[string]interface{}); ok {
				url, _ := image["url"].(string)
				capture.images = append(capture.images, url)
			}
		}
		requests <- capture
		answer := "A😀BCDE"
		if useSearchTools && len(request.Messages) == 2 {
			answer = `{"tool":"image_search","arguments":{"query":"fixture"}}`
		}
		body, err := common.Marshal(gin.H{"id": "fixture", "object": "chat.completion", "model": "fixture-optimizer", "choices": []gin.H{{"index": 0, "message": gin.H{"role": "assistant", "content": answer}, "finish_reason": "stop"}}, "usage": gin.H{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(provider.Close)
	service.InitHttpClient()
	require.NoError(t, model.DB.Create(&model.User{Id: 941, Username: "optimizer-fixture", Group: "default", Status: common.UserStatusEnabled}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 941, Name: "optimizer-fixture", Key: "fixture", BaseURL: &provider.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "fixture-optimizer", Group: "default"}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "fixture-optimizer", ChannelId: 941, Enabled: true}).Error)
	for _, kind := range []string{"image", "video"} {
		t.Run(kind, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", nil)
			result, err := RunStudioOptimization(c, 941, "default", &relaycommon.TaskSubmitReq{Model: "fixture-media", Prompt: "A😀B", Ratio: "9:16"}, kind)
			require.NoError(t, err)
			assert.True(t, result.Optimized)
			assert.Equal(t, "A😀", result.Prompt)
			select {
			case captured := <-requests:
				assert.Equal(t, "A😀", captured.prompt)
			default:
				t.Fatal("optimizer did not call the loopback provider")
			}
		})
	}
	t.Run("six configured image references reach real optimizer without the old five image truncation", func(t *testing.T) {
		setting.ImageModels = []operation_setting.MediaModel{{Model: "six-images", ReferenceImage: true, MaxReferenceImages: 6}}
		refs := []string{"/i1.png", "/i2.png", "/i3.png", "/i4.png", "/i5.png", "/i6.png"}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/pg/images/generations", nil)
		result, err := RunStudioOptimization(c, 941, "default", &relaycommon.TaskSubmitReq{Model: "six-images", Prompt: "fixture", Metadata: map[string]interface{}{"reference_images": refs}}, "image")
		require.NoError(t, err)
		assert.Equal(t, refs, result.References)
		assert.Equal(t, refs, (<-requests).images)
	})
	search := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"url":"/search1.png"},{"url":"/search2.png"}]}`))
	}))
	t.Cleanup(search.Close)
	online := operation_setting.GetOnlineSearchSetting()
	originalSearch := *online
	t.Cleanup(func() { *online = originalSearch })
	online.SearXNGURL = search.URL
	setting.StudioPromptSearchEnabled = true
	useSearchTools = true
	for _, test := range []struct {
		name        string
		constraints []operation_setting.MediaModelConstraint
		expected    []string
	}{
		{"weighted shared room", nil, []string{"/user.png", "/search1.png", "/user.wav", "/user.mp4"}},
		{"search image condition cannot disable an existing video", []operation_setting.MediaModelConstraint{{MinImageReferences: 2, MaxVideoReferences: -1}}, []string{"/user.png", "/user.wav", "/user.mp4"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			setting.VideoModels = []operation_setting.MediaModel{{Model: "mixed", ReferenceImage: true, MaxReferenceImages: 5, AudioReference: true, MaxAudioReferences: 3, VideoReference: true, MaxVideoReferences: 10, ReferenceVideoWeight: 3, MaxTotalReferences: 6, Constraints: test.constraints}}
			req := &relaycommon.TaskSubmitReq{Model: "mixed", Prompt: "fixture", Metadata: map[string]interface{}{"reference_images": []string{"/user.png", "/user.wav", "/user.mp4"}, "reference_image_count": 1, "reference_audio_count": 1, "reference_video_count": 1}}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/pg/videos/generations", nil)
			result, err := RunStudioOptimization(c, 941, "default", req, "video")
			require.NoError(t, err)
			assert.Equal(t, test.expected, result.References)
			for range 2 {
				assert.Equal(t, []string{"/user.png"}, (<-requests).images)
			}
			assert.Equal(t, 1, result.ReferenceCounts.Audio)
			assert.Equal(t, 1, result.ReferenceCounts.Video)
			assert.Equal(t, len(result.References)-2, result.ReferenceCounts.Images)
			assert.False(t, strings.Contains(result.Prompt, "image_search"))
		})
	}
}
