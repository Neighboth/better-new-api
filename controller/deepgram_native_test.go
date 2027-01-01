package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const nativeDeepgramTestFormat types.RelayFormat = "deepgram-native"

func nativeDeepgramRouter(t *testing.T, upstream http.HandlerFunc, before ...gin.HandlerFunc) *gin.Engine {
	t.Helper()
	require.NoError(t, i18n.Init())
	nativeBefore := append([]gin.HandlerFunc{func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyTokenId, 954)
		common.SetContextKey(c, constant.ContextKeyTokenKey, "native-deepgram-fixture-key")
	}}, before...)
	r := paidChannelPricingRouter(t, upstream, nativeBefore...)
	require.NoError(t, model.DB.Create(&model.Token{
		Id: 954, UserId: 954, Key: "native-deepgram-fixture-key",
		Status: common.TokenStatusEnabled, RemainQuota: 1_000_000,
	}).Error)
	require.NoError(t, model.DB.AutoMigrate(&model.DeepgramAsyncJob{}))
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Updates(map[string]any{
		"type":          constant.ChannelTypeDeepGram,
		"model_mapping": `{"window-chat":"nova-3"}`,
	}).Error)
	r.POST("/deepgram/v1/callbacks/:callback_token", DeepgramNativeCallback)
	r.GET("/deepgram/v1/jobs/:job_id", GetDeepgramAsyncJob)
	for _, path := range []string{"/deepgram/v1/read", "/deepgram/v1/listen", "/deepgram/v1/speak"} {
		r.POST(path, middleware.Distribute(), func(c *gin.Context) { Relay(c, nativeDeepgramTestFormat) })
	}
	for _, path := range []string{"/deepgram/v1/listen", "/deepgram/v2/listen", "/deepgram/v1/speak", "/deepgram/v2/speak", "/deepgram/v1/agent/converse"} {
		r.GET(path, middleware.Distribute(), func(c *gin.Context) { Relay(c, nativeDeepgramTestFormat) })
	}
	return r
}

func TestDeepgramNativeReadPreservesOptionsAndBillsFlatWithoutFakeTokens(t *testing.T) {
	var calls atomic.Int32
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/read", req.URL.Path)
		assert.Empty(t, req.URL.Query().Get("model"), "Read has no provider model parameter")
		assert.Equal(t, []string{"first", "second"}, req.URL.Query()["tag"])
		assert.Equal(t, "false", req.URL.Query().Get("sentiment"))
		assert.Equal(t, "Token fixture", req.Header.Get("Authorization"))
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"text":"A useful text."}`, string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"metadata":{"metadata":{"request_id":"read-fixture"}},"results":{"summary":{"text":"Useful."}}}`)
	})
	require.NoError(t, setNativeDeepgramTestPrice())
	req := httptest.NewRequest(http.MethodPost, "/deepgram/v1/read?model=window-chat&summarize=true&sentiment=false&tag=first&tag=second", strings.NewReader(`{"text":"A useful text."}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.EqualValues(t, 1, calls.Load())
	var user model.User
	require.NoError(t, model.DB.First(&user, 954).Error)
	assert.Equal(t, 999_900, user.Quota)
	var logs []model.Log
	require.NoError(t, model.LOG_DB.Where("type = ?", model.LogTypeConsume).Find(&logs).Error)
	require.Len(t, logs, 1)
	assert.Equal(t, "window-chat", logs[0].ModelName)
	assert.Equal(t, 100, logs[0].Quota)
	assert.Zero(t, logs[0].PromptTokens)
	assert.Zero(t, logs[0].CompletionTokens)
}

func TestDeepgramNativeBinaryListenUsesMappedModel(t *testing.T) {
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "/v1/listen", req.URL.Path)
		assert.Equal(t, "nova-3", req.URL.Query().Get("model"))
		assert.Equal(t, "audio/wav", req.Header.Get("Content-Type"))
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		assert.Equal(t, "bounded-audio", string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"metadata":{"request_id":"listen-fixture","duration":1},"results":{"channels":[]}}`)
	})
	require.NoError(t, setNativeDeepgramTestPrice())
	req := httptest.NewRequest(http.MethodPost, "/deepgram/v1/listen?model=window-chat&punctuate=false", strings.NewReader("bounded-audio"))
	req.Header.Set("Content-Type", "audio/wav")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestDeepgramNativeWebsocketForwardsFramesAndClosesUpstream(t *testing.T) {
	closed := make(chan struct{})
	var calls atomic.Int32
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v2/listen", req.URL.Path)
		assert.Equal(t, "flux-general-en", req.URL.Query().Get("model"))
		assert.Equal(t, "Token fixture", req.Header.Get("Authorization"))
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, req, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer close(closed)
		defer conn.Close()
		kind, body, err := conn.ReadMessage()
		if !assert.NoError(t, err) {
			return
		}
		assert.Equal(t, websocket.BinaryMessage, kind)
		assert.Equal(t, []byte{1, 2, 3}, body)
		assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"TurnInfo","transcript":"hello"}`)))
		_, _, _ = conn.ReadMessage()
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("model_mapping", `{"window-chat":"flux-general-en"}`).Error)
	require.NoError(t, setNativeDeepgramTestPrice())
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	conn, resp, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/deepgram/v2/listen?model=window-chat&encoding=linear16&sample_rate=16000", nil)
	if err != nil && resp != nil {
		body, _ := io.ReadAll(resp.Body)
		require.NoError(t, err, string(body))
	}
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3}))
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
	kind, body, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.TextMessage, kind)
	assert.JSONEq(t, `{"type":"TurnInfo","transcript":"hello"}`, string(body))
	require.NoError(t, conn.Close())
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream remained connected after the client disconnected")
	}
	assert.EqualValues(t, 1, calls.Load(), "an upgraded request must never be replayed")
}

func TestDeepgramNativeSpeakRESTForwardsExactTextAndAudio(t *testing.T) {
	var calls atomic.Int32
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/speak", req.URL.Path)
		assert.Equal(t, "aura-2-thalia-en", req.URL.Query().Get("model"))
		assert.Equal(t, "mp3", req.URL.Query().Get("encoding"))
		assert.Equal(t, "Token fixture", req.Header.Get("Authorization"))
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"text":"Hello"}`, string(body))
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = io.WriteString(w, "mp3-audio")
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("model_mapping", `{"window-chat":"aura-2-thalia-en"}`).Error)
	require.NoError(t, setNativeDeepgramTestPrice())

	req := httptest.NewRequest(http.MethodPost, "/deepgram/v1/speak?model=window-chat&encoding=mp3", strings.NewReader(`{"text":"Hello"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "audio/mpeg", w.Header().Get("Content-Type"))
	assert.Equal(t, "mp3-audio", w.Body.String())
	assert.EqualValues(t, 1, calls.Load())
}

func TestDeepgramNativeSpeakWebsocketForwardsTextAndAudioFrames(t *testing.T) {
	upstreamClosed := make(chan struct{})
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "/v1/speak", req.URL.Path)
		assert.Equal(t, "aura-2-thalia-en", req.URL.Query().Get("model"))
		conn, err := (&websocket.Upgrader{}).Upgrade(w, req, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer close(upstreamClosed)
		defer conn.Close()
		kind, body, err := conn.ReadMessage()
		if !assert.NoError(t, err) {
			return
		}
		assert.Equal(t, websocket.TextMessage, kind)
		assert.JSONEq(t, `{"type":"Speak","text":"Hello"}`, string(body))
		assert.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("audio-frame")))
		_, _, _ = conn.ReadMessage()
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 954).Update("model_mapping", `{"window-chat":"aura-2-thalia-en"}`).Error)
	require.NoError(t, setNativeDeepgramTestPrice())

	server := httptest.NewServer(r)
	defer server.Close()
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/deepgram/v1/speak?model=window-chat", nil)
	if err != nil && resp != nil {
		body, _ := io.ReadAll(resp.Body)
		require.NoError(t, err, string(body))
	}
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"Speak","text":"Hello"}`)))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	kind, body, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, kind)
	assert.Equal(t, []byte("audio-frame"), body)
	require.NoError(t, conn.Close())
	select {
	case <-upstreamClosed:
	case <-time.After(3 * time.Second):
		t.Fatal("speak upstream remained connected after client close")
	}
}

func TestDeepgramNativeRejectsCallbackWithoutUpstreamCall(t *testing.T) {
	var calls atomic.Int32
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
	})
	require.NoError(t, setNativeDeepgramTestPrice())
	req := httptest.NewRequest(http.MethodPost, "/deepgram/v1/read?model=window-chat&callback=https%3A%2F%2Fcallback.example%2Fhook", strings.NewReader(`{"text":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Zero(t, calls.Load())
}

func TestDeepgramNativeRejectsOversizedAudioWithoutUpstreamCall(t *testing.T) {
	var calls atomic.Int32
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
	})
	require.NoError(t, setNativeDeepgramTestPrice())
	body := strings.NewReader(strings.Repeat("a", 33<<20))
	req := httptest.NewRequest(http.MethodPost, "/deepgram/v1/listen?model=window-chat", body)
	req.Header.Set("Content-Type", "audio/wav")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Zero(t, calls.Load())
}

func TestDeepgramNativeRequiresExplicitFlatPrice(t *testing.T) {
	var calls atomic.Int32
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
	})
	req := httptest.NewRequest(http.MethodPost, "/deepgram/v1/read?model=window-chat", strings.NewReader(`{"text":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Zero(t, calls.Load())
}

func TestDeepgramNativeListenURLIsFetchedThroughBoundedSnapshot(t *testing.T) {
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "/audio", req.URL.Path)
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = io.WriteString(w, "snapshot-audio")
	}))
	defer media.Close()

	var calls atomic.Int32
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/listen", req.URL.Path)
		assert.Equal(t, "nova-3", req.URL.Query().Get("model"))
		body, err := io.ReadAll(req.Body)
		assert.NoError(t, err)
		assert.Equal(t, "snapshot-audio", string(body))
		assert.Equal(t, "audio/wav", req.Header.Get("Content-Type"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":{}}`)
	})
	require.NoError(t, setNativeDeepgramTestPrice())
	fetchSetting := system_setting.GetFetchSetting()
	oldProtection := fetchSetting.EnableSSRFProtection
	fetchSetting.EnableSSRFProtection = false
	t.Cleanup(func() { fetchSetting.EnableSSRFProtection = oldProtection })

	payload := `{"url":"` + media.URL + `/audio"}`
	req := httptest.NewRequest(http.MethodPost, "/deepgram/v1/listen?model=window-chat", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.EqualValues(t, 1, calls.Load())
}

func TestDeepgramNativeWebsocketPreHandshakeFailureRefunds(t *testing.T) {
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Query().Get("fail") == "1" {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":"upgrade failed"}`)
			return
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, req, nil)
		if err == nil {
			_ = conn.Close()
		}
	})
	require.NoError(t, setNativeDeepgramTestPrice())
	server := httptest.NewServer(r)
	defer server.Close()
	_, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/deepgram/v2/listen?model=window-chat&fail=1", nil)
	require.Error(t, err)
	if resp != nil {
		_ = resp.Body.Close()
	}
	var user model.User
	require.NoError(t, model.DB.First(&user, 954).Error)
	assert.Equal(t, 1_000_000, user.Quota, "a failed upstream handshake must refund the flat reservation")
}

func TestDeepgramNativeVoiceAgentForwardsSettingsAndConversation(t *testing.T) {
	upstreamMessages := make(chan string, 4)
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "/v1/agent/converse", req.URL.Path)
		assert.Empty(t, req.URL.RawQuery, "gateway routing query must not reach Voice Agent")
		assert.Equal(t, "Token fixture", req.Header.Get("Authorization"))
		conn, err := (&websocket.Upgrader{}).Upgrade(w, req, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer conn.Close()
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.TextMessage {
				upstreamMessages <- string(data)
				var msg struct {
					Type string `json:"type"`
				}
				if assert.NoError(t, common.Unmarshal(data, &msg)) && msg.Type == "Settings" {
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"SettingsApplied"}`)))
				}
			} else {
				upstreamMessages <- "binary:" + string(data)
				assert.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("agent-audio")))
			}
		}
	})
	require.NoError(t, setNativeDeepgramTestPrice())

	server := httptest.NewServer(r)
	defer server.Close()
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/deepgram/v1/agent/converse?model=window-chat", nil)
	if err != nil && resp != nil {
		body, _ := io.ReadAll(resp.Body)
		require.NoError(t, err, string(body))
	}
	require.NoError(t, err)
	defer conn.Close()

	settings := `{"type":"Settings","audio":{"input":{"encoding":"linear16","sample_rate":16000},"output":{"encoding":"mp3"}},"agent":{"listen":{"provider":{"type":"deepgram","model":"nova-3"}},"think":{"provider":{"type":"deepgram","model":"phonellm-mini-alpha-2-fp8"}},"speak":{"provider":{"type":"deepgram","model":"aura-2-thalia-en"}}}}`
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(settings)))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, body, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"SettingsApplied"}`, string(body))

	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"KeepAlive"}`)))
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("user-audio")))
	_, audio, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, []byte("agent-audio"), audio)

	select {
	case msg := <-upstreamMessages:
		assert.JSONEq(t, settings, msg)
	case <-time.After(3 * time.Second):
		t.Fatal("upstream did not receive Settings")
	}
	select {
	case msg := <-upstreamMessages:
		assert.JSONEq(t, `{"type":"KeepAlive"}`, msg)
	case <-time.After(3 * time.Second):
		t.Fatal("upstream did not receive KeepAlive")
	}
	select {
	case msg := <-upstreamMessages:
		assert.Equal(t, "binary:user-audio", msg)
	case <-time.After(3 * time.Second):
		t.Fatal("upstream did not receive audio")
	}
}

func TestDeepgramNativeVoiceAgentRejectsCustomEndpointAndRefunds(t *testing.T) {
	gotUpstreamSettings := make(chan string, 1)
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, req, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, data, readErr := conn.ReadMessage()
		if readErr == nil {
			gotUpstreamSettings <- string(data)
		}
	})
	require.NoError(t, setNativeDeepgramTestPrice())

	server := httptest.NewServer(r)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/deepgram/v1/agent/converse?model=window-chat", nil)
	require.NoError(t, err)
	defer conn.Close()

	settings := `{"type":"Settings","audio":{},"agent":{"think":{"provider":{"type":"open_ai","model":"gpt-4o"},"endpoint":{"url":"https://llm.example.invalid/v1","headers":{"X-Tenant-Key":"secret"}}}}}`
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(settings)))
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err = conn.ReadMessage()
	require.Error(t, err, "gateway must close the client after rejecting Settings")

	select {
	case msg := <-gotUpstreamSettings:
		t.Fatalf("rejected Settings was forwarded upstream: %s", msg)
	case <-time.After(500 * time.Millisecond):
	}

	var user model.User
	require.NoError(t, model.DB.First(&user, 954).Error)
	assert.Equal(t, 1_000_000, user.Quota, "invalid Voice Agent Settings must refund the flat reservation")
}

func TestDeepgramNativeVoiceAgentRejectsMidSessionCustomEndpoint(t *testing.T) {
	valid := []byte(`{"type":"Settings","audio":{},"agent":{}}`)
	assert.NoError(t, helper.ValidateDeepgramAgentClientMessage(valid, true))
	update := []byte(`{"type":"UpdateThink","think":{"provider":{"type":"open_ai","model":"gpt-4o"},"endpoint":{"url":"https://llm.example.invalid"}}}`)
	err := helper.ValidateDeepgramAgentClientMessage(update, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "endpoint")
}

func TestDeepgramNativeGatewayCallbackJobLifecycle(t *testing.T) {
	var callbackURL string
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "/v1/listen", req.URL.Path)
		callbackURL = req.URL.Query().Get("callback")
		assert.NotEmpty(t, callbackURL)
		assert.Equal(t, "POST", req.URL.Query().Get("callback_method"))
		assert.NotContains(t, req.URL.RawQuery, "async=")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"request_id":"async-request-1"}`)
	})
	require.NoError(t, setNativeDeepgramTestPrice())
	server := httptest.NewServer(r)
	defer server.Close()
	previousAddress := system_setting.ServerAddress
	system_setting.ServerAddress = server.URL
	t.Cleanup(func() { system_setting.ServerAddress = previousAddress })

	resp, err := http.Post(
		server.URL+"/deepgram/v1/listen?model=window-chat&async=true",
		"audio/wav",
		strings.NewReader("async-audio"),
	)
	require.NoError(t, err)
	defer resp.Body.Close()
	submitBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, resp.StatusCode, string(submitBody))
	var submitted struct {
		JobID     string `json:"job_id"`
		RequestID string `json:"request_id"`
	}
	require.NoError(t, common.Unmarshal(submitBody, &submitted))
	require.NotEmpty(t, submitted.JobID)
	assert.Equal(t, "async-request-1", submitted.RequestID)
	require.Contains(t, callbackURL, "/deepgram/v1/callbacks/")

	callbackResp, err := http.Post(callbackURL, "application/json", strings.NewReader(`{"metadata":{"request_id":"async-request-1"},"results":{"channels":[]}}`))
	require.NoError(t, err)
	defer callbackResp.Body.Close()
	callbackBody, _ := io.ReadAll(callbackResp.Body)
	require.Equal(t, http.StatusOK, callbackResp.StatusCode, string(callbackBody))

	jobResp, err := http.Get(server.URL + "/deepgram/v1/jobs/" + submitted.JobID)
	require.NoError(t, err)
	defer jobResp.Body.Close()
	jobBody, err := io.ReadAll(jobResp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, jobResp.StatusCode, string(jobBody))
	assert.Contains(t, string(jobBody), `"status":"success"`)
	assert.Contains(t, string(jobBody), "async-request-1")

	var user model.User
	require.NoError(t, model.DB.First(&user, 954).Error)
	assert.Equal(t, 999_900, user.Quota)
}

func TestDeepgramNativeCallbackRejectsWrongSecret(t *testing.T) {
	r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(r)
	defer server.Close()

	job := &model.DeepgramAsyncJob{
		JobID:              "dgjob-secret-test",
		UpstreamRequestID:  "async-request-2",
		UserId:             954,
		ChannelId:          954,
		ModelName:          "window-chat",
		CallbackTokenHash:  model.DeepgramCallbackDigest("capability-token"),
		CallbackSecretHash: model.DeepgramCallbackDigest("correct-secret"),
		Status:             model.DeepgramAsyncJobPending,
	}
	require.NoError(t, model.CreateDeepgramAsyncJob(job))

	req, err := http.NewRequest(http.MethodPost, server.URL+"/deepgram/v1/callbacks/capability-token", strings.NewReader(`{"results":{}}`))
	require.NoError(t, err)
	req.SetBasicAuth(job.JobID, "wrong-secret")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	req, err = http.NewRequest(http.MethodPost, server.URL+"/deepgram/v1/callbacks/capability-token", strings.NewReader(`{"metadata":{"request_id":"async-request-2"},"results":{}}`))
	require.NoError(t, err)
	req.SetBasicAuth(job.JobID, "correct-secret")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestDeepgramAsyncInvalidSubmissionDoesNotCharge(t *testing.T) {
	for _, tc := range []struct {
		name, base, reply string
		status, want      int
	}{
		{"insecure", "http://callback.invalid", "", 0, 501},
		{"userinfo", "https://a:b@callback.invalid", "", 0, 501},
		{"query", "https://callback.invalid/?q=y", "", 0, 501},
		{"malformed", "https://callback.invalid", `{`, 200, 502},
		{"wrong type", "https://callback.invalid", `{"request_id":42}`, 202, 502},
		{"redirect", "https://callback.invalid", ``, 307, 502},
		{"echo", "https://callback.invalid", ``, 400, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			r := nativeDeepgramRouter(t, func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				if tc.status == 0 || req.URL.Path != "/v1/listen" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Location", "/unexpected")
				w.WriteHeader(tc.status)
				if tc.reply != "" {
					_, _ = io.WriteString(w, tc.reply)
				} else {
					_, _ = io.WriteString(w, req.URL.Query().Get("callback"))
				}
			})
			require.NoError(t, setNativeDeepgramTestPrice())
			previousAddress := system_setting.ServerAddress
			system_setting.ServerAddress = tc.base
			t.Cleanup(func() { system_setting.ServerAddress = previousAddress })
			req := httptest.NewRequest("POST", "/deepgram/v1/listen?model=window-chat&async=true", strings.NewReader("audio"))
			req.Header.Set("Content-Type", "audio/wav")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			assert.Equal(t, tc.want, w.Code)
			assert.NotContains(t, w.Body.String(), "callback.invalid")
			var jobs []model.DeepgramAsyncJob
			require.NoError(t, model.DB.Find(&jobs).Error)
			if tc.status == 0 {
				assert.Empty(t, jobs)
				assert.Zero(t, calls.Load())
			} else {
				assert.EqualValues(t, 1, calls.Load())
				require.Len(t, jobs, 1)
				assert.Equal(t, model.DeepgramAsyncJobFailed, jobs[0].Status)
				assert.NotContains(t, jobs[0].ErrorMessage, "callback.invalid")
			}
			var user model.User
			require.NoError(t, model.DB.First(&user, 954).Error)
			assert.Equal(t, 1_000_000, user.Quota)
		})
	}
}

func setNativeDeepgramTestPrice() error {
	return ratio_setting.UpdateModelPriceByJSONString(`{"window-chat":0.0001}`)
}
