package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogPayloadRemoteSnapshotUsesPinnedPublicFetchWithoutCredentials(t *testing.T) {
	setupPayloadCaptureTest(t)
	configureSSRFTestFetchSetting(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 32)...)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		assert.Equal(t, "payload-snapshot.example", r.Host)
		assert.Empty(t, r.Header.Get("Authorization"))
		assert.Empty(t, r.Header.Get("Cookie"))
		assert.Empty(t, r.Header.Get("Proxy-Authorization"))
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(wav)
	}))
	t.Cleanup(server.Close)
	previous := studioReferenceHTTPClient
	client := newStudioReferenceHTTPClient()
	studioReferenceHTTPClient = client
	t.Cleanup(func() { studioReferenceHTTPClient = previous; client.CloseIdleConnections() })
	transport := client.Transport.(*http.Transport)
	assert.Nil(t, transport.Proxy)
	assert.Nil(t, transport.TLSClientConfig)
	dialer := protectedFetchDialer{
		resolver:      staticSSRFResolver{"payload-snapshot.example": {{IP: net.ParseIP("8.8.8.8")}}},
		getProtection: webpageRenderProtection,
		dialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			assert.Equal(t, "8.8.8.8:80", address)
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
	transport.DialContext = dialer.DialContext
	capture := CaptureRelayLogRequest("remote-snapshot", 42, "application/json", strings.NewReader(`{"audio_url":"http://payload-snapshot.example/input.wav","Authorization":"Bearer private-provider-token","cookie":"private-session"}`))
	SaveCapturedRelayLogPayload("remote-snapshot", "fixture", capture, nil, "", false, 200)
	payload, err := LoadRelayLogPayload("remote-snapshot")
	require.NoError(t, err)
	require.Len(t, payload.Media, 1)
	file, err := OpenLogPayloadMedia("remote-snapshot", payload.Media[0])
	require.NoError(t, err)
	data, err := io.ReadAll(file)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	assert.Equal(t, wav, data)
	assert.Equal(t, 1, calls)
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "private-")
	assert.NotContains(t, string(encoded), "http://payload-snapshot")
}

func TestLogPayloadMalformedAudioChunkNeverPublishesPartialPlayableMedia(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := []byte("RIFF\x24\x00\x00\x00WAVEfmt ")
	for _, protocol := range []string{"chat", "responses"} {
		t.Run(protocol, func(t *testing.T) {
			var response strings.Builder
			for _, chunk := range []string{base64.StdEncoding.EncodeToString(wav), "!!!invalid!!!"} {
				if protocol == "chat" {
					response.WriteString(`data: {"choices":[{"index":0,"delta":{"audio":{"data":"` + chunk + `"}}}]}` + "\n\n")
				} else {
					response.WriteString(`data: {"type":"response.output_audio.delta","output_index":0,"content_index":0,"delta":"` + chunk + `"}` + "\n\n")
				}
			}
			capture := CaptureRelayLogRequest(protocol, 42, "application/json", strings.NewReader(`{"prompt":"speech"}`))
			SaveCapturedRelayLogPayload(protocol, "fixture", capture, []byte(response.String()), "text/event-stream", false, 200)
			payload, err := LoadRelayLogPayload(protocol)
			require.NoError(t, err)
			assert.Empty(t, payload.Media)
			assert.Contains(t, payload.Notices, "response_capture_failed")
		})
	}
}

func TestLogPayloadMediaCountAndByteLimitsLeaveNoPartialAssets(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 32)...)
	capture := &RelayLogPayloadCapture{requestID: "count-limit", userID: 42}
	for i := 0; i < 9; i++ {
		capture.addMedia(bytes.NewReader(wav), "audio/wav", "input", "request", -1)
	}
	assert.Len(t, capture.Media, 8)
	assert.Contains(t, capture.Notices, "media_count_limit")
	oversized := &RelayLogPayloadCapture{requestID: "asset-limit", userID: 42}
	oversized.addMedia(bytes.NewReader(append(wav, make([]byte, LogPayloadAssetMaxBytes+1-len(wav))...)), "audio/wav", "input", "request", -1)
	require.Len(t, oversized.Media, 1)
	assert.Equal(t, "unavailable", oversized.Media[0].Status)
	assert.Contains(t, oversized.Notices, "media_size_limit")
	_, err := OpenLogPayloadMedia("asset-limit", oversized.Media[0])
	assert.Error(t, err)
	aggregate := &RelayLogPayloadCapture{requestID: "aggregate-limit", userID: 42}
	full := append(bytes.Clone(wav), make([]byte, LogPayloadAssetMaxBytes-len(wav))...)
	for i := 0; i < 2; i++ {
		aggregate.addMedia(bytes.NewReader(full), "audio/wav", "input", "request", -1)
	}
	aggregate.addMedia(bytes.NewReader(wav), "audio/wav", "input", "request", -1)
	require.Len(t, aggregate.Media, 3)
	assert.Equal(t, "retained", aggregate.Media[1].Status)
	assert.Equal(t, "unavailable", aggregate.Media[2].Status)
	assert.Contains(t, aggregate.Notices, "media_size_limit")
}

func TestLogPayloadRootRejectsSymlinkEscapeForReadAndCapture(t *testing.T) {
	setupPayloadCaptureTest(t)
	outside := t.TempDir()
	require.NoError(t, os.MkdirAll("uploads", 0o700))
	if err := os.Symlink(outside, logPayloadDir); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	asset := LogPayloadMedia{ID: strings.Repeat("a", 32), Size: 4, Status: "retained"}
	path := filepath.Join(outside, logPayloadMediaPath("symlink", asset.ID))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("safe"), 0o600))
	_, err := OpenLogPayloadMedia("symlink", asset)
	assert.Error(t, err)
	assert.Error(t, writeLogPayloadMedia("symlink", strings.Repeat("b", 32), []byte("leak")))
	files, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, files, 1, "capture must not write through the symlinked payload root")
}

func TestLogPayloadIncompleteStreamNeverPublishesPartialAudio(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 32)...)
	chunk := base64.StdEncoding.EncodeToString(wav)
	for _, tc := range []struct{ name, response string }{
		{"chat_disconnected", `data: {"choices":[{"index":0,"delta":{"audio":{"data":"` + chunk + `"}}}]}` + "\n\n"},
		{"responses_disconnected", `data: {"type":"response.output_audio.delta","output_index":0,"content_index":0,"delta":"` + chunk + `"}` + "\n\n"},
		{"malformed_event", `data: {"choices":[{"index":0,"delta":{"audio":{"data":"` + chunk + `"}}}]}` + "\n\ndata: {broken\n\ndata: [DONE]\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := CaptureRelayLogRequest(tc.name, 42, "application/json", strings.NewReader(`{"prompt":"speech"}`))
			SaveCapturedRelayLogPayload(tc.name, "fixture", capture, []byte(tc.response), "text/event-stream", false, 200)
			payload, err := LoadRelayLogPayload(tc.name)
			require.NoError(t, err)
			assert.Empty(t, payload.Media)
			assert.Contains(t, payload.Notices, "response_capture_failed")
		})
	}
}

func TestLogPayloadResponsesAudioDoneRetainsOnlySuppliedBytes(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 32)...)
	response := ""
	for _, chunk := range [][]byte{wav[:20], wav[20:]} {
		response += `data: {"type":"response.output_audio.delta","output_index":0,"content_index":0,"delta":"` + base64.StdEncoding.EncodeToString(chunk) + `"}` + "\n\n"
	}
	response += "data: {\"type\":\"response.output_audio.done\",\"output_index\":0,\"content_index\":0}\n\n"
	capture := CaptureRelayLogRequest("responses-done", 42, "application/json", strings.NewReader(`{"audio":{"format":"wav"}}`))
	SaveCapturedRelayLogPayload("responses-done", "fixture", capture, []byte(response), "text/event-stream", false, 200)
	payload, err := LoadRelayLogPayload("responses-done")
	require.NoError(t, err)
	require.Len(t, payload.Media, 1)
	file, err := OpenLogPayloadMedia("responses-done", payload.Media[0])
	require.NoError(t, err)
	defer file.Close()
	data, err := io.ReadAll(file)
	require.NoError(t, err)
	assert.Equal(t, wav, data)
}

func TestLogPayloadMediaSniffRejectsActiveContentDespiteDeclaredPlayableType(t *testing.T) {
	setupPayloadCaptureTest(t)
	for _, declared := range []string{"image/png", "video/mp4", "audio/wav", "application/pdf"} {
		t.Run(declared, func(t *testing.T) {
			capture := &RelayLogPayloadCapture{requestID: "mime-spoof", userID: 42}
			capture.addMedia(strings.NewReader(`<html><script>alert(1)</script></html>`), declared, "spoof", "request", -1)
			assert.Contains(t, capture.Notices, "media_type_not_supported")
			for _, asset := range capture.Media {
				assert.Equal(t, "unavailable", asset.Status)
			}
		})
	}
}
