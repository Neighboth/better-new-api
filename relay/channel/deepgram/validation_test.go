package deepgram

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSpeechValidatesInputBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, input, query, format string
	}{
		{"empty", "", "", ""},
		{"blank", " \n\t", "", ""},
		{"over character limit", strings.Repeat("界", 2001), "", ""},
		{"callback", "hello", "?callback=https://example.com/result", ""},
		{"callback method", "hello", "?callback_method=POST", ""},
		{"conflicting codec", "hello", "?encoding=opus", "pcm"},
		{"invalid sample rate", "hello", "?sample_rate=0", "pcm"},
		{"invalid bitrate", "hello", "?bit_rate=1", "mp3"},
		{"duplicate format option", "hello", "?sample_rate=8000&sample_rate=48000", "pcm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/speech"+tc.query, nil)
			info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioSpeech, RequestURLPath: c.Request.URL.String()}
			a := &Adaptor{}
			_, err := a.ConvertAudioRequest(c, info, dto.AudioRequest{Input: tc.input, ResponseFormat: tc.format})
			require.Error(t, err)
		})
	}
	for _, speed := range []float64{0, -1, math.Inf(1), math.NaN()} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		_, err := (&Adaptor{}).ConvertAudioRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioSpeech}, dto.AudioRequest{Input: "hello", Speed: &speed})
		require.Error(t, err)
	}
}

func TestSpeechUsesResolvedRawAudioRateForUsage(t *testing.T) {
	for _, tc := range []struct {
		name, query, format, encoding string
		sampleRate, bytesPerSample    int
	}{
		{"pcm at 8khz", "?sample_rate=8000", "pcm", "linear16", 8000, 2},
		{"native alaw", "?encoding=alaw&container=none&sample_rate=16000", "", "alaw", 16000, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/speech"+tc.query, nil)
			info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioSpeech, RequestURLPath: c.Request.URL.String(), ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://api.deepgram.com/v1", UpstreamModelName: "aura-2-thalia-en"}}
			a := &Adaptor{}
			request := &dto.AudioRequest{Input: strings.Repeat("界", 2000), ResponseFormat: tc.format}
			info.Request = request
			_, err := a.ConvertAudioRequest(c, info, *request)
			require.NoError(t, err, "limit counts characters, not UTF-8 bytes")
			target, err := a.GetRequestURL(info)
			require.NoError(t, err)
			assert.Contains(t, target, "encoding="+tc.encoding)
			body := strings.Repeat("\x00", tc.sampleRate*tc.bytesPerSample*3)
			resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/l16"}}, Body: io.NopCloser(strings.NewReader(body))}
			value, apiErr := a.DoResponse(c, resp, info)
			require.Nil(t, apiErr)
			usage := value.(*dto.Usage)
			assert.Equal(t, 50, usage.CompletionTokenDetails.AudioTokens, "three seconds = 50 normalized audio tokens")
			assert.Equal(t, 3.0, info.BillingDurationSeconds, "duration billing must use generated audio, not HTTP elapsed time")
			assert.Equal(t, 2000, info.BillingCharacters)
			assert.Equal(t, body, w.Body.String())
		})
	}
}

type interruptedAudioBody struct{}

func (interruptedAudioBody) Read([]byte) (int, error) { return 0, errors.New("truncated audio") }
func (interruptedAudioBody) Close() error             { return nil }

func TestSpeechInvalidResponseDoesNotWriteOrReturnBillableUsage(t *testing.T) {
	for _, tc := range []struct {
		name, contentType string
		body              io.ReadCloser
	}{
		{"empty", "audio/pcm", io.NopCloser(strings.NewReader(""))},
		{"JSON instead of audio", "application/json", io.NopCloser(strings.NewReader(`{"error":"bad"}`))},
		{"read failure", "audio/pcm", interruptedAudioBody{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/speech", nil)
			info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioSpeech}
			a := &Adaptor{}
			_, err := a.ConvertAudioRequest(c, info, dto.AudioRequest{Input: "hello", ResponseFormat: "pcm"})
			require.NoError(t, err)
			value, apiErr := a.DoResponse(c, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {tc.contentType}}, Body: tc.body}, info)
			require.NotNil(t, apiErr)
			assert.Nil(t, value)
			assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
			assert.False(t, c.Writer.Written(), "an invalid response must remain eligible for fallback and refund")
			assert.Empty(t, w.Body.String())
		})
	}
}

func TestSpeechContainerResponsesAndTruncatedAudio(t *testing.T) {
	for _, format := range []string{"mp3", "aac", "flac", "opus", "wav"} {
		t.Run(format, func(t *testing.T) {
			data, err := os.ReadFile("testdata/silence." + format)
			require.NoError(t, err)
			for _, valid := range []bool{true, false} {
				body := data
				if !valid {
					body = data[:len(data)-4]
				}
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/speech", nil)
				request := &dto.AudioRequest{Input: "hello", ResponseFormat: format}
				info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioSpeech, Request: request}
				a := &Adaptor{}
				_, err := a.ConvertAudioRequest(c, info, *request)
				require.NoError(t, err)
				usage, apiErr := a.DoResponse(c, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/" + format}}, Body: io.NopCloser(bytes.NewReader(body))}, info)
				if !valid {
					require.NotNil(t, apiErr, "truncated %s must not be delivered or billed", format)
					assert.Nil(t, usage)
					assert.False(t, c.Writer.Written())
					continue
				}
				require.Nil(t, apiErr)
				assert.InDelta(t, 0.25, info.BillingDurationSeconds, 0.1)
				assert.Equal(t, 17, usage.(*dto.Usage).CompletionTokenDetails.AudioTokens)
				assert.Equal(t, data, w.Body.Bytes())
			}
		})
	}
}

func TestSpeechAcceptsStreamingWAVUnknownDataSize(t *testing.T) {
	data, err := os.ReadFile("testdata/silence.wav")
	require.NoError(t, err)
	dataOffset := bytes.Index(data, []byte("data"))
	require.Greater(t, dataOffset, 0)
	for _, size := range []uint32{0, ^uint32(0)} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			body := bytes.Clone(data)
			binary.LittleEndian.PutUint32(body[4:8], ^uint32(0))
			binary.LittleEndian.PutUint32(body[dataOffset+4:dataOffset+8], size)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/speech", nil)
			request := &dto.AudioRequest{Input: "hello", ResponseFormat: "wav"}
			info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioSpeech, Request: request}
			a := &Adaptor{}
			_, err := a.ConvertAudioRequest(c, info, *request)
			require.NoError(t, err)
			value, apiErr := a.DoResponse(c, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/wav"}}, Body: io.NopCloser(bytes.NewReader(body))}, info)
			require.Nil(t, apiErr)
			require.NotNil(t, value)
			assert.Equal(t, .25, info.BillingDurationSeconds)
			assert.Equal(t, body, w.Body.Bytes())
		})
	}
}

func TestTranscriptionRejectsEmptyFileAndAsyncFormOptions(t *testing.T) {
	for _, field := range []string{"", "callback", "callback_method"} {
		t.Run("field="+field, func(t *testing.T) {
			var body strings.Builder
			form := multipart.NewWriter(&body)
			file, err := form.CreateFormFile("file", "test.wav")
			require.NoError(t, err)
			if field != "" {
				_, err = io.WriteString(file, "audio")
				require.NoError(t, err)
				require.NoError(t, form.WriteField(field, "POST"))
			}
			require.NoError(t, form.Close())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", strings.NewReader(body.String()))
			c.Request.Header.Set("Content-Type", form.FormDataContentType())
			_, err = (&Adaptor{}).ConvertAudioRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioTranscription}, dto.AudioRequest{})
			require.Error(t, err)
		})
	}
}

func TestTranscriptionRejectsMalformedChannelWithoutWriting(t *testing.T) {
	for _, body := range []string{
		`{"metadata":{"duration":1},"results":{"channels":[{}]}}`,
		`{"metadata":{"duration":-1},"results":{"channels":[{"alternatives":[{"transcript":"hello"}]}]}}`,
		`{"request_id":"async"}`,
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		value, apiErr := (&Adaptor{}).DoResponse(c, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioTranscription})
		require.NotNil(t, apiErr, body)
		assert.Nil(t, value)
		assert.False(t, c.Writer.Written())
	}
}

func TestTranscriptionSubtitleAndEnrichmentContract(t *testing.T) {
	const body = `{"metadata":{"duration":3.2},"results":{"channels":[{"detected_language":"en","alternatives":[{"transcript":"Hello.","words":[{"word":"hello","start":0.125,"end":2.5,"speaker":1}]}]}],"utterances":[{"start":0.125,"end":2.5,"transcript":"Hello."}],"sentiments":{"average":{"sentiment":"positive"}}}}`
	for _, format := range []string{"srt", "vtt", "verbose_json"} {
		t.Run(format, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeAudioTranscription}
			a := &Adaptor{}
			a.ResponseFormat = format
			value, apiErr := a.DoResponse(c, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, info)
			require.Nil(t, apiErr)
			assert.Equal(t, 67, value.(*dto.Usage).PromptTokensDetails.AudioTokens)
			assert.Equal(t, 3.2, info.BillingDurationSeconds)
			switch format {
			case "srt":
				assert.Equal(t, "1\n00:00:00,125 --> 00:00:02,500\nHello.\n\n", w.Body.String())
				assert.Contains(t, w.Header().Get("Content-Type"), "application/x-subrip")
			case "vtt":
				assert.Equal(t, "WEBVTT\n\n1\n00:00:00.125 --> 00:00:02.500\nHello.\n\n", w.Body.String())
				assert.Contains(t, w.Header().Get("Content-Type"), "text/vtt")
			default:
				assert.Contains(t, w.Body.String(), `"sentiment":"positive"`)
				assert.Contains(t, w.Body.String(), `"speaker":1`)
			}
		})
	}
}
