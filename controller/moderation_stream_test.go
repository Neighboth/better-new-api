package controller

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStreamingModerationRelayCancelsProviderAfterVisiblePrefix(t *testing.T) {
	previousDB := model.DB
	initModelListColumnNames(t)
	model.DB = previousDB
	setupStudioGenerationDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}, &model.UserIPActivity{}, &model.Log{}, &model.UserModelAlias{}, &model.ByogSetting{}, &model.NotebookDeployment{}))
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	oldLog, oldRedis, oldCache := model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled
	oldEnabled, oldModels := setting.ModerationEnabled, setting.ModerationModels
	model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled = model.DB, false, false
	setting.ModerationEnabled, setting.ModerationModels = true, []string{"fixture-classifier"}
	t.Cleanup(func() {
		model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled = oldLog, oldRedis, oldCache
		setting.ModerationEnabled, setting.ModerationModels = oldEnabled, oldModels
	})
	prices, err := common.Marshal(ratio_setting.GetModelPriceCopy())
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"fixture-stream":0,"fixture-classifier":0}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(prices))) })

	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	verdict, canceled := make(chan struct{}), make(chan struct{}, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		if !assert.NoError(t, common.DecodeJson(r.Body, &req)) {
			return
		}
		if req.Model == "fixture-classifier" {
			select {
			case <-ctx.Done():
				return
			case <-verdict:
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"judge","model":"fixture-classifier","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"{\"flagged\":true,\"reason\":\"fixture\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			return
		}
		assert.Equal(t, "fixture-stream", req.Model)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, part := range []string{"prefix", "next"} {
			_, _ = io.WriteString(w, `data: {"id":"chat","object":"chat.completion.chunk","model":"fixture-stream","choices":[{"index":0,"delta":{"content":"`+part+`"}}]}`+"\n\n")
		}
		w.(http.Flusher).Flush()
		select {
		case <-ctx.Done():
		case <-r.Context().Done():
			canceled <- struct{}{}
		}
	}))
	t.Cleanup(provider.Close)
	service.InitHttpClient()
	require.NoError(t, model.DB.Create(&model.User{Id: 953, Username: "stream-fixture", Group: "default", Status: common.UserStatusEnabled}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 953, Name: "fixture", Key: "fixture", BaseURL: &provider.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Models: "fixture-stream,fixture-classifier", Group: "default"}).Error)
	for _, name := range []string{"fixture-stream", "fixture-classifier"} {
		require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: 953, Enabled: true}).Error)
	}
	engine := gin.New()
	engine.POST("/pg/chat/completions", middleware.BodyStorageCleanup(), func(c *gin.Context) {
		c.Set("id", 953)
		c.Set("group", "default")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	}, middleware.Distribute(), Playground)
	gateway := httptest.NewServer(engine)
	t.Cleanup(gateway.Close)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gateway.URL+"/pg/chat/completions", strings.NewReader(`{"model":"fixture-stream","messages":[{"role":"user","content":"fixture"}],"stream":true}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := gateway.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	require.NoError(t, err, line)
	require.Contains(t, line, "prefix")
	close(verdict)
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("provider did not see moderation cancellation")
	}
	rest, err := io.ReadAll(reader)
	require.NoError(t, err)
	assert.NotContains(t, string(rest), "next")
	assert.NotContains(t, string(rest), "[DONE]")
	assert.NotContains(t, string(rest), `"error"`)
}
