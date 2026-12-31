package service

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogPayloadQueueRejectsOverBudgetAndDiscardsUnpersistedMedia(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	capture := CaptureRelayLogRequest("queue-drop", 42, "audio/wav", bytes.NewReader(wav))
	require.Len(t, capture.Media, 1)
	queue := &relayLogPayloadQueue{jobs: make(chan relayLogPayloadJob, 1), maxBytes: 4}
	assert.False(t, queue.enqueue(relayLogPayloadJob{requestID: "queue-drop", capture: capture, respBody: []byte("oversized")}))
	_, err := OpenLogPayloadMedia("queue-drop", capture.Media[0])
	assert.Error(t, err, "a rejected queue item must not orphan private media")
	assert.Zero(t, queue.bytes)
}

func TestLogPayloadFullQueueDiscardsOnlyRejectedAssets(t *testing.T) {
	setupPayloadCaptureTest(t)
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 32)...)
	queue := &relayLogPayloadQueue{jobs: make(chan relayLogPayloadJob, 1), maxBytes: 1024}
	first := CaptureRelayLogRequest("queued-first", 42, "audio/wav", bytes.NewReader(wav))
	second := CaptureRelayLogRequest("queued-second", 42, "audio/wav", bytes.NewReader(wav))
	require.True(t, queue.enqueue(relayLogPayloadJob{requestID: "queued-first", capture: first, statusCode: 200}))
	assert.False(t, queue.enqueue(relayLogPayloadJob{requestID: "queued-second", capture: second, statusCode: 200}))
	_, err := OpenLogPayloadMedia("queued-second", second.Media[0])
	assert.Error(t, err)
	queue.persist(<-queue.jobs)
	payload, err := LoadRelayLogPayload("queued-first")
	require.NoError(t, err)
	file, err := OpenLogPayloadMedia("queued-first", payload.Media[0])
	require.NoError(t, err)
	require.NoError(t, file.Close())
	assert.Zero(t, queue.bytes)
}

func TestLogPayloadQueueCopiesResponseAndReleasesBudgetAfterPersistence(t *testing.T) {
	setupPayloadCaptureTest(t)
	capture := CaptureRelayLogRequest("queue-copy", 42, "application/json", bytes.NewBufferString(`{"prompt":"retained prompt"}`))
	response := []byte(`{"output_text":"retained response"}`)
	queue := &relayLogPayloadQueue{jobs: make(chan relayLogPayloadJob, 1), maxBytes: 1024}
	require.True(t, queue.enqueue(relayLogPayloadJob{requestID: "queue-copy", capture: capture, respBody: response, statusCode: 200}))
	copy(response, bytes.Repeat([]byte{'x'}, len(response)))
	queue.persist(<-queue.jobs)
	payload, err := LoadRelayLogPayload("queue-copy")
	require.NoError(t, err)
	assert.Equal(t, "retained response", payload.Response)
	assert.Equal(t, "retained prompt", payload.Prompt)
	assert.Zero(t, queue.bytes)
}

func TestLogPayloadResponseWriterPreservesDeliveredBytesAndBoundsCapture(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	writer := NewLogPayloadResponseWriter(context.Writer)
	data := bytes.Repeat([]byte{'a'}, maxCapturedPayloadBytes+1)
	written, err := writer.Write(data)
	require.NoError(t, err)
	assert.Equal(t, len(data), written)
	assert.Equal(t, data, recorder.Body.Bytes())
	assert.Len(t, writer.CapturedBytes(), maxCapturedPayloadBytes)
	assert.True(t, writer.Truncated())
	// ResponseController must retain access to the underlying writer.
	assert.Same(t, context.Writer, writer.Unwrap())
}
