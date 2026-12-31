package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func awaitRelayPayload(t *testing.T, id string) *service.StoredLogPayload {
	t.Helper()
	var stored service.StoredLogPayload
	require.Eventually(t, func() bool {
		data, found := model.GetLogPayloadRecord(id)
		return found && common.UnmarshalJsonStr(data, &stored) == nil
	}, 5*time.Second, 20*time.Millisecond, "durable payload for %s", id)
	return &stored
}

func TestRelayPayloadPreservesAgentHistoryBeyondLegacyPrefix(t *testing.T) {
	t.Chdir(t.TempDir())
	const requestID = "provided-agent-history"
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.True(t, strings.Contains(string(body), "last question"), "capture must not consume the relay body")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, channelPricingUsageResponse)
	}, func(c *gin.Context) {
		c.Set(common.RequestIdKey, requestID)
	})
	require.NoError(t, model.DB.AutoMigrate(&model.LogPayloadRecord{}))
	response := postTaskPricing(router, "/v1/chat/completions", `{"model":"window-chat","messages":[{"role":"system","content":"provided instruction"},{"role":"user","content":"`+strings.Repeat("turn ", 54000)+`"},{"role":"assistant","tool_calls":[{"id":"call-a","type":"function","function":{"name":"lookup","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call-a","content":"observed result"},{"role":"user","content":"last question"}]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	payload := awaitRelayPayload(t, requestID)
	require.Len(t, payload.Messages, 5)
	assert.Equal(t, "provided instruction", payload.Messages[0].Content)
	assert.Contains(t, payload.Messages[2].Content, "lookup")
	assert.Equal(t, "observed result", payload.Messages[3].Content)
	assert.Equal(t, "last question", payload.Messages[4].Content)
	assert.Equal(t, "ok", payload.Response)
}

func TestRelayTaskPayloadRecordsOnlyPublicSubmission(t *testing.T) {
	t.Chdir(t.TempDir())
	const requestID = "visible-video-submission"
	router := paidTaskPricingRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"upstream-private-id","status":"queued"}`)
	})
	require.NoError(t, model.DB.AutoMigrate(&model.LogPayloadRecord{}))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"window-chat":0.00002}`))
	router.POST("/pg/payload-video", func(c *gin.Context) {
		c.Set(common.RequestIdKey, requestID)
		c.Request.URL.Path = "/v1/videos"
	}, middleware.Distribute(), RelayTask)
	response := postTaskPricing(router, "/pg/payload-video", `{"model":"window-chat","prompt":"moving clouds","seconds":"4"}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	payload := awaitRelayPayload(t, requestID)
	assert.Equal(t, "moving clouds", payload.Prompt)
	assert.NotContains(t, payload.Response, "upstream-private-id")
	var task model.Task
	require.NoError(t, model.DB.First(&task).Error)
	require.Equal(t, "upstream-private-id", task.GetUpstreamTaskID())
	var entry model.Log
	require.NoError(t, model.LOG_DB.Where("request_id = ?", requestID).First(&entry).Error)
	get := func(user int, suffix string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("id", user)
		c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(entry.Id)}}
		c.Request = httptest.NewRequest("GET", "/", nil)
		if suffix == "" {
			GetLogPayload(c)
		} else {
			c.Params = append(c.Params, gin.Param{Key: "asset_id", Value: suffix})
			GetLogPayloadMedia(c)
		}
		c.Writer.WriteHeaderNow()
		return w
	}
	assert.NotContains(t, get(954, "").Body.String(), `"kind":"video"`, "pending job")
	require.NoError(t, model.DB.AutoMigrate(&model.VideoAsset{}))
	const content = "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"
	require.NoError(t, os.MkdirAll("uploads/videos/954", 0700))
	require.NoError(t, os.WriteFile("uploads/videos/954/out.mp4", []byte(content), 0600))
	asset := model.VideoAsset{UserId: 954, TaskId: task.TaskID, Kind: "video", Size: int64(len(content)), FileName: "out.mp4", ExpiresAt: time.Now().Unix() + 60}
	require.NoError(t, model.DB.Create(&asset).Error)
	task.PrivateData.ResultURL = "/uploads/videos/954/out.mp4"
	task.Status = model.TaskStatusSuccess
	require.NoError(t, task.Update())
	manifest := get(954, "").Body.String()
	require.Contains(t, manifest, `"kind":"video"`)
	assert.NotContains(t, manifest, "upstream-private-id")
	assert.NotContains(t, manifest, "/uploads/")
	assert.Equal(t, http.StatusForbidden, get(955, "task-video").Code)
	result := get(954, "task-video")
	require.Equal(t, http.StatusOK, result.Code)
	assert.Equal(t, "private, no-store", result.Header().Get("Cache-Control"))
	assert.Equal(t, content, result.Body.String())
	require.NoError(t, model.DB.Model(&asset).Update("expires_at", time.Now().Unix()-1).Error)
	assert.Equal(t, http.StatusNotFound, get(954, "task-video").Code)
	assert.NotContains(t, get(954, "").Body.String(), `"kind":"video"`)
}

func TestRelayPayloadWhisperImageAndStreamedAudio(t *testing.T) {
	t.Chdir(t.TempDir())
	before := constant.StreamingTimeout
	constant.StreamingTimeout = 10
	t.Cleanup(func() { constant.StreamingTimeout = before })
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 32)...)
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/i1EAAAAASUVORK5CYII="
	image, err := base64.StdEncoding.DecodeString(png)
	require.NoError(t, err)
	router := modelWindowRouter(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			_, _ = io.WriteString(w, `{"text":"example transcript"}`)
		case "/v1/images/generations":
			_, _ = io.WriteString(w, `{"data":[{"b64_json":"`+png+`"}]}`)
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			for _, chunk := range [][]byte{wav[:20], wav[20:]} {
				_, _ = io.WriteString(w, `data: {"id":"chat","model":"window-chat","choices":[{"index":0,"delta":{"audio":{"data":"`+base64.StdEncoding.EncodeToString(chunk)+`"}}}]}`+"\n\n")
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}, func(c *gin.Context) { c.Set(common.RequestIdKey, c.GetHeader("Fixture-Id")) })
	require.NoError(t, model.DB.AutoMigrate(&model.LogPayloadRecord{}))
	router.POST("/v1/audio/transcriptions", middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAIAudio) })
	router.POST("/v1/images/generations", middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAIImage) })
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("model", "window-chat"))
	part, err := form.CreateFormFile("file", "speech.wav")
	require.NoError(t, err)
	_, err = part.Write(wav)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	for _, tc := range []struct {
		id, path, mime, body, direction string
		data                            []byte
	}{
		{"transcription", "/v1/audio/transcriptions", form.FormDataContentType(), body.String(), "request", wav},
		{"image-output", "/v1/images/generations", "application/json", `{"model":"window-chat","prompt":"sky","n":1}`, "response", image},
		{"sse-audio", "/v1/chat/completions", "application/json", `{"model":"window-chat","messages":[{"role":"user","content":"speak"}],"stream":true,"audio":{"format":"wav","voice":"alloy"}}`, "response", wav},
	} {
		t.Run(tc.id, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.mime)
			req.Header.Set("Fixture-Id", tc.id)
			router.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			payload := awaitRelayPayload(t, tc.id)
			require.Len(t, payload.Media, 1, "notices=%v", payload.Notices)
			assert.Equal(t, tc.direction, payload.Media[0].Direction)
			file, err := service.OpenLogPayloadMedia(tc.id, payload.Media[0])
			require.NoError(t, err)
			defer file.Close()
			data, err := io.ReadAll(file)
			require.NoError(t, err)
			assert.Equal(t, tc.data, data)
		})
	}
}

func TestRelayPayloadCanceledBeforeResponseDiscardsInputAndExcludesDiscord(t *testing.T) {
	t.Chdir(t.TempDir())
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c.Request = httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader("RIFF\x24\x00\x00\x00WAVEfmt "+strings.Repeat("\x00", 32)))
	c.Request.Header.Set("Content-Type", "audio/wav")
	c.Set("id", 954)
	c.Set(common.RequestIdKey, "aborted")
	c.Set(discordMediaIDContextKey, "anonymous")
	require.Nil(t, beginRelayPayloadCapture(c, false))
	c.Set(discordMediaIDContextKey, "")
	capture := beginRelayPayloadCapture(c, false)
	require.NotNil(t, capture)
	require.Len(t, capture.request.Media, 1)
	asset := capture.request.Media[0]
	require.Equal(t, "retained", asset.Status)
	cancel()
	capture.finish("speech")
	_, err := service.OpenLogPayloadMedia("aborted", asset)
	require.Error(t, err)
}

func TestRelayPayloadRespectsUserOptOut(t *testing.T) {
	t.Chdir(t.TempDir())
	var wrapped bool
	router := modelWindowRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, channelPricingUsageResponse)
	}, func(c *gin.Context) {
		c.Set(common.RequestIdKey, "private-chat")
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{DisableRequestLogging: true})
		c.Next()
		_, wrapped = c.Writer.(*service.LogPayloadResponseWriter)
	})
	res := postWindowChat(router, "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.False(t, wrapped, "an opted-out response cannot be buffered for inspection")
	assert.Empty(t, service.ResolveLogPayloadFilePath("private-chat"))
}
