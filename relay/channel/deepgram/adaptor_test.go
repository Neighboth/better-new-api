package deepgram

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTranscriptionSendsFileBytesAndConvertsTranscript(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service.InitHttpClient()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/listen", r.URL.Path)
		assert.Equal(t, "Token fixture", r.Header.Get("Authorization"))
		assert.Equal(t, "application/octet-stream", r.Header.Get("Content-Type"))
		assert.Equal(t, "nova-3", r.URL.Query().Get("model"), "query must not bypass the routed model")
		assert.Equal(t, "false", r.URL.Query().Get("punctuate"))
		assert.Equal(t, "tr", r.URL.Query().Get("language"))
		assert.Equal(t, []string{"first", "second"}, r.URL.Query()["keyterm"])
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, "fixture-audio", string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"metadata":{"duration":3.2},"results":{"channels":[{"detected_language":"tr","alternatives":[{"transcript":"Merhaba dünya"}]}],"summary":{"short":"A greeting"}}}`)
	}))
	defer provider.Close()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "voice.wav")
	require.NoError(t, err)
	_, err = io.WriteString(file, "fixture-audio")
	require.NoError(t, err)
	for name, value := range map[string]string{"model": "visible", "language": "tr", "punctuate": "false"} {
		require.NoError(t, form.WriteField(name, value))
	}
	require.NoError(t, form.Close())
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions?model=unauthorized&keyterm=first&keyterm=second", &body)
	c.Request.Header.Set("Content-Type", form.FormDataContentType())
	request := dto.AudioRequest{Model: "nova-3", ResponseFormat: "verbose_json"}
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioTranscription, RequestURLPath: c.Request.URL.String(), ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeDeepGram, ChannelBaseUrl: provider.URL + "/v1", ApiKey: "fixture", UpstreamModelName: "nova-3"}, Request: &request}
	a := &Adaptor{}
	a.Init(info)
	reader, err := a.ConvertAudioRequest(c, info, request)
	require.NoError(t, err)
	response, err := a.DoRequest(c, info, reader)
	require.NoError(t, err)
	usage, apiErr := a.DoResponse(c, response.(*http.Response), info)
	require.Nil(t, apiErr)
	var result map[string]any
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
	assert.Equal(t, "Merhaba dünya", result["text"])
	assert.Contains(t, result, "deepgram", "enrichment metadata must remain available")
	assert.Positive(t, usage.(*dto.Usage).PromptTokensDetails.AudioTokens)
}

func TestSpeechConvertsTextAndUsesRoutedVoiceAndFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service.InitHttpClient()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/speak", r.URL.Path)
		assert.Equal(t, "Token fixture", r.Header.Get("Authorization"))
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		assert.Equal(t, "aura-2-thalia-en", r.URL.Query().Get("model"))
		assert.Equal(t, "linear16", r.URL.Query().Get("encoding"))
		assert.Equal(t, "none", r.URL.Query().Get("container"))
		assert.Equal(t, "24000", r.URL.Query().Get("sample_rate"))
		assert.Equal(t, "1.2", r.URL.Query().Get("speed"))
		var body map[string]any
		assert.NoError(t, common.DecodeJson(r.Body, &body))
		assert.Equal(t, map[string]any{"text": "Hello"}, body)
		w.Header().Set("Content-Type", "audio/pcm")
		_, _ = w.Write([]byte{0, 0, 1, 0})
	}))
	defer provider.Close()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(`{}`))
	speed := 1.2
	request := dto.AudioRequest{Model: "aura-2-thalia-en", Input: "Hello", ResponseFormat: "pcm", Speed: &speed}
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioSpeech, RequestURLPath: c.Request.URL.String(), ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeDeepGram, ChannelBaseUrl: provider.URL, ApiKey: "fixture", UpstreamModelName: request.Model}, Request: &request}
	a := &Adaptor{}
	a.Init(info)
	reader, err := a.ConvertAudioRequest(c, info, request)
	require.NoError(t, err)
	response, err := a.DoRequest(c, info, reader)
	require.NoError(t, err)
	_, apiErr := a.DoResponse(c, response.(*http.Response), info)
	require.Nil(t, apiErr)
	assert.Equal(t, []byte{0, 0, 1, 0}, w.Body.Bytes())
	assert.Equal(t, "audio/pcm", w.Header().Get("Content-Type"))
}

func TestDeepgramRejectsUnsupportedModesBeforeSending(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/translations", nil)
	a := &Adaptor{}
	_, err := a.ConvertAudioRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioTranslation}, dto.AudioRequest{Model: "nova-3"})
	require.Error(t, err)
}
