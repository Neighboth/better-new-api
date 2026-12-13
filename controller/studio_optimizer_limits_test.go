package controller

import (
	"net/http"
	"net/http/httptest"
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
	requests := make(chan string, 4)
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
		requests <- text
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"fixture","object":"chat.completion","model":"fixture-optimizer","choices":[{"index":0,"message":{"role":"assistant","content":"A😀BCDE"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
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
			case prompt := <-requests:
				assert.Equal(t, "A😀", prompt)
			default:
				t.Fatal("optimizer did not call the loopback provider")
			}
		})
	}
}
