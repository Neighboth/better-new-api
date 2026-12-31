package service

import (
	"bytes"
	"encoding/base64"
	"mime/multipart"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupPayloadCaptureTest(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	before := model.DB
	model.DB = nil
	t.Cleanup(func() { model.DB = before })
}

func TestLogPayloadCapturesWhisperMultipartInputWithoutPersistingMultipartSecrets(t *testing.T) {
	setupPayloadCaptureTest(t)
	// A minimal WAV header is sufficient for MIME detection; no music fixture.
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("model", "whisper-1"))
	require.NoError(t, form.WriteField("prompt", "meeting"))
	require.NoError(t, form.WriteField("api_key", "secret-multipart-key"))
	file, err := form.CreateFormFile("file", "meeting.wav")
	require.NoError(t, err)
	_, err = file.Write(wav)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	capture := CaptureRelayLogRequest("whisper-input", 42, form.FormDataContentType(), &body)
	SaveCapturedRelayLogPayload("whisper-input", "whisper-1", capture, []byte(`{"text":"meeting transcript"}`), "application/json", false, 200)
	payload, err := LoadRelayLogPayload("whisper-input")
	require.NoError(t, err)
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	var result map[string]interface{}
	require.NoError(t, common.Unmarshal(encoded, &result))
	assets, ok := result["media"].([]interface{})
	require.True(t, ok, "Whisper input must expose an authorized audio asset")
	require.Len(t, assets, 1)
	asset := assets[0].(map[string]interface{})
	assert.Equal(t, "request", asset["direction"])
	assert.Equal(t, "audio", asset["kind"])
	assert.Equal(t, "retained", asset["status"])
	assert.Contains(t, payload.Prompt, "meeting")
	assert.NotContains(t, string(encoded), "secret-")
	assert.NotContains(t, string(encoded), "RIFF")
}

func TestLogPayloadImageResponseIsStoredOutsideJSONWithMediaManifest(t *testing.T) {
	setupPayloadCaptureTest(t)
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/i1EAAAAASUVORK5CYII=")
	require.NoError(t, err)
	response := []byte(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(png) + `"}]}`)
	SaveRelayLogPayload("image-output", "image-fixture", []byte(`{"prompt":"blue"}`), response, 200)
	payload, err := LoadRelayLogPayload("image-output")
	require.NoError(t, err)
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"kind":"image"`)
	assert.Contains(t, string(encoded), `"direction":"response"`)
	assert.NotContains(t, string(encoded), base64.StdEncoding.EncodeToString(png))
	assert.False(t, strings.Contains(payload.Response, "b64_json"), "binary JSON must not masquerade as assistant text")
}
