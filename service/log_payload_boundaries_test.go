package service

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogPayloadRetainsProtocolToolHistoryInOrder(t *testing.T) {
	setupPayloadCaptureTest(t)
	for _, tc := range []struct {
		name, body string
		turns      []string
	}{
		{"responses", `{"instructions":"system instruction","input":[{"role":"user","content":"question"},{"type":"function_call","name":"lookup","arguments":"{\"query\":\"a\"}"},{"type":"function_call_output","output":"lookup result"},{"role":"user","content":"followup"}]}`, []string{"question", "lookup", "lookup result", "followup"}},
		{"claude", `{"system":"system instruction","messages":[{"role":"user","content":"question"},{"role":"assistant","content":[{"type":"tool_use","name":"lookup","input":{"query":"a"}}]},{"role":"user","content":[{"type":"tool_result","content":"lookup result"}]},{"role":"user","content":"followup"}]}`, []string{"question", "lookup", "lookup result", "followup"}},
		{"gemini", `{"systemInstruction":{"parts":[{"text":"system instruction"}]},"contents":[{"role":"user","parts":[{"text":"question"}]},{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"query":"a"}}}]},{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"result":"lookup result"}}}]},{"role":"user","parts":[{"text":"followup"}]}]}`, []string{"question", "lookup", "lookup result", "followup"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SaveRelayLogPayload(tc.name, "fixture", []byte(tc.body), nil, 200)
			payload, err := LoadRelayLogPayload(tc.name)
			require.NoError(t, err)
			assert.Equal(t, "system instruction", payload.SystemPrompt)
			require.Len(t, payload.Messages, len(tc.turns))
			for i, text := range tc.turns {
				assert.Contains(t, payload.Messages[i].Content, text)
			}
		})
	}
}

func TestLogPayloadCaptureMediaAliasesDoNotLeaveInlineBinaryInJSON(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	b64 := base64.StdEncoding.EncodeToString(wav)
	for _, tc := range []struct{ name, body string }{
		{"openai_audio", `{"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"` + b64 + `","format":"wav"}}]}]}`},
		{"gemini_audio", `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"audio/wav","data":"` + b64 + `"}}]}]}`},
		{"claude_audio", `{"messages":[{"role":"user","content":[{"type":"audio","source":{"type":"base64","media_type":"audio/wav","data":"` + b64 + `"}}]}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SaveRelayLogPayload(tc.name, "fixture", []byte(tc.body), nil, 200)
			payload, err := LoadRelayLogPayload(tc.name)
			require.NoError(t, err)
			require.Len(t, payload.Media, 1)
			assert.Equal(t, "audio", payload.Media[0].Kind)
			file, err := OpenLogPayloadMedia(tc.name, payload.Media[0])
			require.NoError(t, err)
			data, err := io.ReadAll(file)
			require.NoError(t, err)
			require.NoError(t, file.Close())
			assert.Equal(t, wav, data)
			encoded, err := common.Marshal(payload)
			require.NoError(t, err)
			assert.NotContains(t, string(encoded), b64)
		})
	}
}

func TestLogPayloadMediaIsCountedAndRemovedByRetention(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	capture := CaptureRelayLogRequest("retained-audio", 42, "audio/wav", bytes.NewReader(wav))
	SaveCapturedRelayLogPayload("retained-audio", "fixture", capture, nil, "", false, 200)
	payload, err := LoadRelayLogPayload("retained-audio")
	require.NoError(t, err)
	require.Len(t, payload.Media, 1)
	stats, err := GetLogPayloadStorageStats()
	require.NoError(t, err)
	assert.EqualValues(t, 2, stats.FileCount, "the manifest and media both consume retained disk")
	for _, name := range []string{ResolveLogPayloadFilePath("retained-audio"), filepath.Join(logPayloadDir, logPayloadMediaPath("retained-audio", payload.Media[0].ID))} {
		old := time.Now().Add(-5 * 24 * time.Hour)
		require.NoError(t, os.Chtimes(name, old, old))
	}
	result, err := CleanupLogPayloads(3)
	require.NoError(t, err)
	assert.EqualValues(t, 2, result.DeletedFiles)
	_, err = OpenLogPayloadMedia("retained-audio", payload.Media[0])
	assert.Error(t, err)
}

func TestLogPayloadCaptureLimitsAreDisclosedAndUnsafeMediaIsNeverEmbedded(t *testing.T) {
	setupPayloadCaptureTest(t)
	body := `{"messages":[{"role":"user","content":"` + strings.Repeat("x", LogPayloadTextMaxBytes) + `"}]}`
	capture := CaptureRelayLogRequest("text-limit", 42, "application/json", strings.NewReader(body))
	assert.Empty(t, capture.Body)
	assert.Contains(t, capture.Notices, "request_text_limit")
	unsafe := CaptureRelayLogRequest("html-media", 42, "image/svg+xml", strings.NewReader(`<svg onload="alert(1)"/>`))
	assert.Contains(t, unsafe.Notices, "media_type_not_supported")
	require.Len(t, unsafe.Media, 1)
	assert.Equal(t, "unavailable", unsafe.Media[0].Status)
	_, err := OpenLogPayloadMedia("html-media", unsafe.Media[0])
	assert.Error(t, err)
}

func TestLogPayloadLoadRejectsDifferentRequestIdentity(t *testing.T) {
	setupPayloadCaptureTest(t)
	SaveRelayLogPayload("request-a", "fixture", []byte(`{"prompt":"private"}`), nil, 200)
	_, err := LoadRelayLogPayload("request/a")
	assert.Error(t, err, "sanitized filename aliases must not expose another request")
	path := ResolveLogPayloadFilePath("request-a")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	data = bytes.ReplaceAll(data, []byte(`"request-a"`), []byte(`"other-request"`))
	require.NoError(t, os.WriteFile(path, data, 0o600))
	_, err = LoadRelayLogPayload("request-a")
	assert.Error(t, err)
}

func TestLogPayloadCapturesStreamedOutputAudioWithoutPersistingBase64OrCredentials(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	encoded := base64.StdEncoding.EncodeToString(wav)
	response := []byte("data: " + `{"choices":[{"delta":{"audio":{"data":"` + encoded + `","format":"wav"},"content":"Bearer secret-stream-token"}}]}` + "\n\ndata: [DONE]\n\n")
	capture := CaptureRelayLogRequest("streamed-audio", 42, "application/json", strings.NewReader(`{"prompt":"speech"}`))
	SaveCapturedRelayLogPayload("streamed-audio", "fixture", capture, response, "text/event-stream", false, 200)
	payload, err := LoadRelayLogPayload("streamed-audio")
	require.NoError(t, err)
	require.Len(t, payload.Media, 1)
	assert.Equal(t, "audio", payload.Media[0].Kind)
	assert.Contains(t, payload.Notices, "content_redacted")
	data, err := common.Marshal(payload)
	require.NoError(t, err)
	assert.NotContains(t, string(data), encoded)
	assert.NotContains(t, string(data), "secret-")
}

func TestLogPayloadOwnedMediaNeverReadsAnotherUserAndMissingAssetsDegrade(t *testing.T) {
	setupPayloadCaptureTest(t)
	require.NoError(t, os.MkdirAll("uploads/videos/42", 0o700))
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	require.NoError(t, os.WriteFile("uploads/videos/42/input.wav", wav, 0o600))
	for _, tc := range []struct {
		name     string
		user     int
		retained bool
	}{{"owned", 42, true}, {"other", 43, false}} {
		t.Run(tc.name, func(t *testing.T) {
			capture := CaptureRelayLogRequest(tc.name, tc.user, "application/json", strings.NewReader(`{"audio_url":"/uploads/videos/42/input.wav"}`))
			SaveCapturedRelayLogPayload(tc.name, "fixture", capture, nil, "", false, 200)
			payload, err := LoadRelayLogPayload(tc.name)
			require.NoError(t, err)
			require.Len(t, payload.Media, 1)
			file, err := OpenLogPayloadMedia(tc.name, payload.Media[0])
			if !tc.retained {
				assert.Error(t, err)
				assert.Equal(t, "unavailable", payload.Media[0].Status)
				return
			}
			require.NoError(t, err)
			require.NoError(t, file.Close())
			require.NoError(t, os.Remove(filepath.Join(logPayloadDir, logPayloadMediaPath(tc.name, payload.Media[0].ID))))
			payload, err = LoadRelayLogPayload(tc.name)
			require.NoError(t, err)
			assert.Equal(t, "unavailable", payload.Media[0].Status, "the inspector must disclose local expiry instead of offering a broken retained preview")
			assert.Contains(t, payload.Notices, "media_unavailable")
		})
	}
}

func TestLogPayloadMediaRejectsUnsafeRemoteLocationsWithoutNetwork(t *testing.T) {
	setupPayloadCaptureTest(t)
	for _, location := range []string{"file:///etc/passwd", "javascript:alert(1)", "http://127.0.0.1/audio.wav", "http://169.254.169.254/latest/meta-data", "//example.com/video.mp4", "/uploads/videos/42/../43/audio.wav"} {
		t.Run(location, func(t *testing.T) {
			body, err := common.Marshal(map[string]string{"audio_url": location})
			require.NoError(t, err)
			capture := CaptureRelayLogRequest("unsafe-remote", 42, "application/json", bytes.NewReader(body))
			SaveCapturedRelayLogPayload("unsafe-remote", "fixture", capture, nil, "", false, 200)
			payload, err := LoadRelayLogPayload("unsafe-remote")
			require.NoError(t, err)
			require.Len(t, payload.Media, 1)
			assert.Equal(t, "unavailable", payload.Media[0].Status)
			assert.NotContains(t, string(payload.RawRequest), location)
		})
	}
}

func TestLogPayloadJoinsProvidedStreamAudioChunksIntoOnePlayableAsset(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	var response strings.Builder
	for _, chunk := range [][]byte{wav[:20], wav[20:]} {
		response.WriteString("data: {\"choices\":[{\"index\":0,\"delta\":{\"audio\":{\"data\":\"" + base64.StdEncoding.EncodeToString(chunk) + "\"}}}]}\n\n")
	}
	response.WriteString("data: [DONE]\n\n")
	capture := CaptureRelayLogRequest("audio-chunks", 42, "application/json", strings.NewReader(`{"audio":{"format":"wav"}}`))
	SaveCapturedRelayLogPayload("audio-chunks", "fixture", capture, []byte(response.String()), "text/event-stream", false, 200)
	payload, err := LoadRelayLogPayload("audio-chunks")
	require.NoError(t, err)
	require.Len(t, payload.Media, 1, "chunks of the same audio output must not become broken individual files")
	file, err := OpenLogPayloadMedia("audio-chunks", payload.Media[0])
	require.NoError(t, err)
	defer file.Close()
	data, err := io.ReadAll(file)
	require.NoError(t, err)
	assert.Equal(t, wav, data)
}

func TestLogPayloadMultipartRetainsSuppliedLongHistoryWithinTextBudget(t *testing.T) {
	setupPayloadCaptureTest(t)
	content := strings.Repeat("retained turn ", 6000)
	history, err := common.Marshal([]map[string]string{{"role": "user", "content": content}})
	require.NoError(t, err)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("messages", string(history)))
	require.NoError(t, form.WriteField("prompt", "Bearer private-multipart-token"))
	require.NoError(t, form.Close())
	capture := CaptureRelayLogRequest("multipart-history", 42, form.FormDataContentType(), &body)
	SaveCapturedRelayLogPayload("multipart-history", "fixture", capture, nil, "", false, 200)
	payload, err := LoadRelayLogPayload("multipart-history")
	require.NoError(t, err)
	require.Len(t, payload.Messages, 1)
	assert.Equal(t, content, payload.Messages[0].Content)
	assert.Contains(t, payload.Notices, "content_redacted")
	assert.NotContains(t, string(payload.RawRequest), "private-multipart-token")
}

func TestLogPayloadPersistenceFailureDiscardsUnreferencedPrivateAssets(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	capture := CaptureRelayLogRequest("failed-persist", 42, "audio/wav", bytes.NewReader(wav))
	require.Len(t, capture.Media, 1)
	// A directory at the manifest destination makes atomic publication fail.
	require.NoError(t, os.MkdirAll(shardedLogPayloadPath("failed-persist", time.Now().Unix()), 0o700))
	SaveCapturedRelayLogPayload("failed-persist", "fixture", capture, nil, "", false, 200)
	_, err := OpenLogPayloadMedia("failed-persist", capture.Media[0])
	assert.Error(t, err, "a failed manifest save must not leave an unreachable binary asset")
}

func TestPromptModelLogPayloadKeepsOnlyRedactedConfiguredPromptMarker(t *testing.T) {
	setupPayloadCaptureTest(t)
	capture := CaptureRelayLogRequest("prompt-model-hidden", 42, "application/json", strings.NewReader(`{"messages":[{"role":"system","content":"client system"},{"role":"user","content":"question"}]}`))
	capture.HiddenModelPrompt = true
	SaveCapturedRelayLogPayload("prompt-model-hidden", "prompt-model", capture, []byte(`{"choices":[{"message":{"role":"assistant","content":"answer"}}]}`), "application/json", false, 200)
	payload, err := LoadRelayLogPayload("prompt-model-hidden")
	require.NoError(t, err)
	assert.Equal(t, RedactedFallbackMarker+"\n\nclient system", payload.SystemPrompt)
	require.Len(t, payload.Messages, 2)
	assert.Equal(t, "question", payload.Messages[1].Content)
	persisted, err := os.ReadFile(ResolveLogPayloadFilePath("prompt-model-hidden"))
	require.NoError(t, err)
	assert.Contains(t, string(persisted), RedactedFallbackMarker)
}
