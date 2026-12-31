package controller

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelaySilentStreamFallsBackAfterHeartbeatWithoutClientCancellation(t *testing.T) {
	for _, headers := range []bool{false, true} {
		name := "before-headers"
		if headers {
			name = "after-headers"
		}
		t.Run(name, func(t *testing.T) {
			fallback := operation_setting.GetRelayFallbackSetting()
			oldFallback := *fallback
			*fallback = operation_setting.RelayFallbackSetting{EnableFallback: true, FallbackChatModels: "window-backup", FirstTokenTimeoutSeconds: 2}
			general := operation_setting.GetGeneralSetting()
			oldGeneral := *general
			general.PingIntervalEnabled, general.PingIntervalSeconds = true, 1
			oldStreaming := constant.StreamingTimeout
			constant.StreamingTimeout = 10
			t.Cleanup(func() { *fallback = oldFallback; *general = oldGeneral; constant.StreamingTimeout = oldStreaming })
			var backupCalls atomic.Int32
			r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
				body, _ := io.ReadAll(req.Body)
				if !strings.Contains(string(body), `"model":"window-backup"`) {
					if headers {
						w.Header().Set("Content-Type", "text/event-stream")
						w.(http.Flusher).Flush()
					}
					<-req.Context().Done()
					return
				}
				backupCalls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			})
			require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
			gateway := httptest.NewServer(r)
			defer gateway.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, gateway.URL+"/v1/chat/completions", strings.NewReader(`{"model":"window-chat","stream":true,"max_tokens":512,"tools":[{"type":"function","function":{"name":"fixture","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"1"}]}`))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			resp, err := gateway.Client().Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.Contains(t, string(body), ": PING")
			assert.Contains(t, string(body), "recovered")
			assert.NotContains(t, string(body), "client request canceled")
			assert.EqualValues(t, 1, backupCalls.Load())
		})
	}
}

func TestRelayPartialStreamNeverMergesFallbackOrSuccessTrailer(t *testing.T) {
	for _, delta := range []string{`{"content":"partial-answer"}`, `{"reasoning_content":"partial-reasoning"}`, `{"tool_calls":[{"index":0,"id":"partial-tool","type":"function","function":{"name":"fixture","arguments":""}}]}`} {
		t.Run(delta, func(t *testing.T) {
			fallback := operation_setting.GetRelayFallbackSetting()
			oldFallback, oldStreaming := *fallback, constant.StreamingTimeout
			*fallback = operation_setting.RelayFallbackSetting{EnableFallback: true, FallbackChatModels: "window-backup"}
			constant.StreamingTimeout = 10
			t.Cleanup(func() { *fallback = oldFallback; constant.StreamingTimeout = oldStreaming })
			var backupCalls atomic.Int32
			r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
				body, _ := io.ReadAll(req.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				if strings.Contains(string(body), `"model":"window-backup"`) {
					backupCalls.Add(1)
					_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered\"}}]}\n\ndata: [DONE]\n\n")
					return
				}
				_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":"+delta+"}]}\n\ndata: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\ndata: invalid-json\n\n")
			})
			require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
			w := postWindowChat(r, `,"stream":true`)
			assert.Contains(t, w.Body.String(), "partial-")
			assert.NotContains(t, w.Body.String(), "recovered")
			assert.NotContains(t, w.Body.String(), "[DONE]")
			assert.NotContains(t, w.Body.String(), `{"error":`)
			assert.Zero(t, backupCalls.Load())
		})
	}
}

func TestRelayClientDisconnectCancelsUpstreamWithoutRetry(t *testing.T) {
	fallback := operation_setting.GetRelayFallbackSetting()
	oldFallback := *fallback
	*fallback = operation_setting.RelayFallbackSetting{EnableFallback: true, FallbackChatModels: "window-backup", FirstTokenTimeoutSeconds: 10}
	t.Cleanup(func() { *fallback = oldFallback })
	started, stopped, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	r := modelWindowRouter(t, func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		if calls.Add(1) == 1 {
			close(started)
			<-req.Context().Done()
			close(stopped)
		}
	}, func(c *gin.Context) { c.Next(); close(finished) })
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "window-backup", ChannelId: 954, Enabled: true}).Error)
	gateway := httptest.NewServer(r)
	defer gateway.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gateway.URL+"/v1/chat/completions", strings.NewReader(`{"model":"window-chat","stream":true,"messages":[{"role":"user","content":"1"}]}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	clientDone := make(chan error, 1)
	go func() {
		resp, err := gateway.Client().Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		clientDone <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream did not start")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream was not canceled")
	}
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("relay did not stop")
	}
	assert.Error(t, <-clientDone)
	assert.EqualValues(t, 1, calls.Load())
}
