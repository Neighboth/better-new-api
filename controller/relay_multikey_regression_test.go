package controller

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayMultiKeyExhaustsEligibleKeysOnceWithZeroGlobalRetries(t *testing.T) {
	for _, mode := range []constant.MultiKeyMode{constant.MultiKeyModeRandom, constant.MultiKeyModePolling} {
		for _, pinned := range []bool{false, true} {
			name := string(mode)
			if pinned {
				name += "-pinned"
			}
			t.Run(name, func(t *testing.T) {
				old := common.RetryTimes
				common.RetryTimes = 0
				t.Cleanup(func() { common.RetryTimes = old })
				var seen []string
				r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
					seen = append(seen, req.Header.Get("Authorization"))
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(502)
					_, _ = io.WriteString(w, `{"error":{"message":"provider failure"}}`)
				}, func(c *gin.Context) {
					if pinned {
						c.Set("specific_channel_id", "954")
					}
				})
				info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 6, MultiKeyMode: mode, MultiKeyStatusList: map[int]int{1: common.ChannelStatusManuallyDisabled, 4: common.ChannelStatusAutoDisabled}}
				require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"key": "key-a\nkey-disabled\nkey-b\nkey-c\nkey-auto-disabled\n ", "channel_info": info}).Error)
				w := postWindowChat(r, "")
				assert.Equal(t, 502, w.Code, w.Body.String())
				assert.ElementsMatch(t, []string{"Bearer key-a", "Bearer key-b", "Bearer key-c"}, seen)
			})
		}
	}
}

func TestRelayMultiKeyOnlyRepeatsRoundsWhenConfiguredPolicyAllows(t *testing.T) {
	for _, mode := range []constant.MultiKeyMode{constant.MultiKeyModeRandom, constant.MultiKeyModePolling} {
		for _, tc := range []struct {
			name           string
			status, rounds int
			affinity       bool
		}{{"retryable", 502, 2, false}, {"nonretryable", 408, 1, false}, {"affinity", 502, 1, true}} {
			t.Run(string(mode)+"-"+tc.name, func(t *testing.T) {
				old := common.RetryTimes
				common.RetryTimes = 1
				t.Cleanup(func() { common.RetryTimes = old })
				var seen []string
				r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
					seen = append(seen, req.Header.Get("Authorization"))
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, `{"error":{"message":"provider failure"}}`)
				}, func(c *gin.Context) { c.Set("channel_affinity_skip_retry_on_failure", tc.affinity) })
				info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyMode: mode}
				require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"key": "key-a\nkey-b", "channel_info": info}).Error)
				w := postWindowChat(r, "")
				assert.Equal(t, tc.status, w.Code, w.Body.String())
				require.Len(t, seen, 2*tc.rounds)
				for i := 0; i < tc.rounds; i++ {
					assert.ElementsMatch(t, []string{"Bearer key-a", "Bearer key-b"}, seen[i*2:(i+1)*2])
				}
			})
		}
	}
}

func TestRelayMultiKeyPollingAdvancesAcrossSuccessfulRequests(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(map[bool]string{false: "database", true: "cache"}[cached], func(t *testing.T) {
			var seen []string
			r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
				seen = append(seen, req.Header.Get("Authorization"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			})
			info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 4, MultiKeyMode: constant.MultiKeyModePolling, MultiKeyStatusList: map[int]int{1: common.ChannelStatusManuallyDisabled}}
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"key": "key-a\nkey-disabled\n \nkey-b", "channel_info": info}).Error)
			common.MemoryCacheEnabled = cached
			model.InitChannelCache()
			for i := 0; i < 3; i++ {
				w := postWindowChat(r, "")
				require.Equal(t, 200, w.Code, w.Body.String())
			}
			assert.Equal(t, []string{"Bearer key-a", "Bearer key-b", "Bearer key-a"}, seen)
		})
	}
}

func TestRelayMultiKeyRechecksEligibilityAfterProviderFailure(t *testing.T) {
	var seen []string
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		seen = append(seen, req.Header.Get("Authorization"))
		info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: constant.MultiKeyModePolling, MultiKeyStatusList: map[int]int{0: common.ChannelStatusAutoDisabled, 1: common.ChannelStatusManuallyDisabled}}
		assert.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("channel_info", info).Error)
		w.WriteHeader(502)
		_, _ = io.WriteString(w, `{"error":{"message":"provider failure"}}`)
	})
	old := common.RetryTimes
	common.RetryTimes = 0
	t.Cleanup(func() { common.RetryTimes = old })
	info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: constant.MultiKeyModePolling}
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"key": "key-a\nkey-now-disabled\nkey-c", "channel_info": info}).Error)
	w := postWindowChat(r, "")
	assert.Equal(t, 502, w.Code, w.Body.String())
	assert.Equal(t, []string{"Bearer key-a", "Bearer key-c"}, seen)
}

func TestRelayTaskMultiKeyLockedOriginStopsAfterEligibleRound(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen []string
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		seen = append(seen, req.Header.Get("Authorization"))
		if len(seen) > 2 {
			cancel() // Bound a regression that otherwise loops on the locked channel.
		}
		w.WriteHeader(502)
		_, _ = io.WriteString(w, `{"error":{"message":"provider failure"}}`)
	})
	r.POST("/v1/videos/:video_id/remix", middleware.Distribute(), RelayTask)
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}))
	require.NoError(t, model.DB.Create(&model.Task{TaskID: "origin", UserId: 954, ChannelId: 954, Properties: model.Properties{OriginModelName: "window-chat"}}).Error)
	old := common.RetryTimes
	common.RetryTimes = 0
	t.Cleanup(func() { common.RetryTimes = old })
	info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyMode: constant.MultiKeyModePolling}
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"key": "key-a\nkey-b", "channel_info": info}).Error)
	req := httptest.NewRequest(http.MethodPost, "/v1/videos/origin/remix", strings.NewReader(`{"model":"window-chat","prompt":"fixture"}`)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, 502, w.Code, w.Body.String())
	assert.Equal(t, []string{"Bearer key-a", "Bearer key-b"}, seen)
}

func TestRelayTaskMultiKeyClientCancellationDoesNotRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls++
		cancel()
		w.WriteHeader(502)
	})
	r.POST("/v1/videos", middleware.Distribute(), RelayTask)
	info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyMode: constant.MultiKeyModePolling}
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"key": "key-a\nkey-b", "channel_info": info}).Error)
	req := httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(`{"model":"window-chat","prompt":"fixture"}`)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, 499, w.Code, w.Body.String())
	assert.Equal(t, 1, calls)
}

func TestRelayTaskMultiKeyExhaustsEligibleKeysWithZeroGlobalRetries(t *testing.T) {
	old := common.RetryTimes
	common.RetryTimes = 0
	t.Cleanup(func() { common.RetryTimes = old })
	var seen []string
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		seen = append(seen, req.Header.Get("Authorization"))
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"message":"provider failure"}}`)
	})
	r.POST("/v1/videos", middleware.Distribute(), RelayTask)
	info := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: constant.MultiKeyModePolling, MultiKeyStatusList: map[int]int{1: common.ChannelStatusManuallyDisabled}}
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{"key": "key-a\nkey-disabled\nkey-b", "channel_info": info}).Error)
	req := httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(`{"model":"window-chat","prompt":"fixture"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, 502, w.Code, w.Body.String())
	assert.Equal(t, []string{"Bearer key-a", "Bearer key-b"}, seen)
}
