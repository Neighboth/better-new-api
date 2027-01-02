package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfiguredFallbackSurvivesSlowEarlierModelsAndResetsChannelKeys(t *testing.T) {
	c := newFallbackTestContext(context.Background())
	info := &relaycommon.RelayInfo{OriginModelName: "orig-model", RequestedModelName: "orig-model"}
	retry := &service.RetryParam{Ctx: c, Retry: common.GetPointer(10), IgnoredChannelIds: []int{182}, AttemptedKeys: map[int]int{182: 1}}
	fb := &fallbackState{
		models: []string{"nvidia-fallback"}, orig: "orig-model", on: true,
		configuredModels: map[string]bool{"nvidia-fallback": true}, startedAt: time.Now().Add(-2 * maxFallbackWallClock),
	}
	require.True(t, advanceFallbackModel(c, info, retry, fb, "earlier providers exhausted"))
	assert.Equal(t, "nvidia-fallback", retry.ModelName)
	assert.Empty(t, retry.AttemptedKeys)
	assert.Empty(t, retry.IgnoredChannelIds)
	assert.Zero(t, *retry.Retry)
}

func newFallbackTestContext(ctx context.Context) *gin.Context {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(ctx)
	c.Request = req
	storage, err := common.CreateBodyStorage([]byte(`{"model":"orig-model","messages":[{"role":"user","content":"hi"}]}`))
	if err == nil {
		c.Set(common.KeyBodyStorage, storage)
	}
	return c
}

func TestAdvanceFallbackModelStopsOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	c := newFallbackTestContext(ctx)
	info := &relaycommon.RelayInfo{OriginModelName: "orig-model", RequestedModelName: "orig-model"}
	retryParam := &service.RetryParam{Ctx: c, Retry: common.GetPointer(0)}
	fb := &fallbackState{
		models:           []string{"fallback-1", "fallback-2"},
		orig:             "orig-model",
		on:               true,
		configuredModels: map[string]bool{"fallback-1": true},
	}

	ok := advanceFallbackModel(c, info, retryParam, fb, "upstream error")
	assert.False(t, ok, "fallback must abort immediately when client context is canceled")
	assert.Equal(t, "orig-model", info.OriginModelName)
}

func TestAdvanceFallbackModelCapsUnconfiguredAlphabeticalAttempts(t *testing.T) {
	c := newFallbackTestContext(context.Background())
	info := &relaycommon.RelayInfo{OriginModelName: "orig-model", RequestedModelName: "orig-model"}
	retryParam := &service.RetryParam{Ctx: c, Retry: common.GetPointer(0)}

	models := []string{"cfg-1", "cfg-2"}
	for i := 0; i < 40; i++ {
		models = append(models, fmt.Sprintf("auto-model-%02d", i))
	}
	fb := &fallbackState{
		models:           models,
		orig:             "orig-model",
		on:               true,
		configuredModels: map[string]bool{"cfg-1": true, "cfg-2": true},
	}

	switched := 0
	for advanceFallbackModel(c, info, retryParam, fb, "upstream error") {
		switched++
		require.LessOrEqual(t, switched, 20, "fallback must not walk dozens of unconfigured models")
	}
	// 2 configured + at most 6 unconfigured alphabetical fallbacks = 8 total.
	assert.Equal(t, 8, switched)
}

func TestAdvanceFallbackModelExcludesSelectedChannelsOnlyDuringFallback(t *testing.T) {
	settings := operation_setting.GetRelayFallbackSetting()
	previous := settings.FallbackExcludedChannels
	settings.FallbackExcludedChannels = "42, 7, 42, invalid"
	t.Cleanup(func() { settings.FallbackExcludedChannels = previous })
	assert.Equal(t, []int{42, 7}, settings.FallbackExcludedChannelIDs())

	c := newFallbackTestContext(context.Background())
	info := &relaycommon.RelayInfo{OriginModelName: "orig-model", RequestedModelName: "orig-model"}
	retryParam := &service.RetryParam{
		Ctx: c, Retry: common.GetPointer(0), BlockedChannelIds: []int{11},
	}
	fb := &fallbackState{
		models: []string{"fallback-1"}, orig: "orig-model", on: true,
		configuredModels: map[string]bool{"fallback-1": true},
	}
	require.True(t, advanceFallbackModel(c, info, retryParam, fb, "upstream error"))
	assert.Equal(t, []int{11, 42, 7}, retryParam.BlockedChannelIds)
	assert.Equal(t, "fallback-1", info.OriginModelName)
	assert.Equal(t, "orig-model", info.RequestedModelName, "response still reports the requested model")
}
