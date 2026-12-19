package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModerationGateStopsFlaggedOutputAndCancelsUpstream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	gate := newModerationGate(c.Writer, ctx, cancel, false)
	gate.resolve(moderationVerdict{Flagged: true, Reason: "blocked"})
	gate.WriteHeader(http.StatusOK)
	n, err := gate.Write([]byte("must not be delivered"))
	assert.Zero(t, n)
	require.ErrorIs(t, err, context.Canceled)
	assert.ErrorIs(t, ctx.Err(), context.Canceled)
	assert.Empty(t, w.Body.String())
	assert.False(t, gate.ResponseWriter.Written())
}

func TestModerationGateReleasesSafeOutputAfterVerdict(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	gate := newModerationGate(c.Writer, ctx, cancel, false)
	gate.WriteHeader(http.StatusCreated)
	assert.False(t, gate.ResponseWriter.Written())
	assert.False(t, gate.responseStarted())
	gate.resolve(moderationVerdict{})
	n, err := gate.WriteString("safe answer")
	require.NoError(t, err)
	assert.Equal(t, 11, n)
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, "safe answer", w.Body.String())
	assert.True(t, gate.responseStarted())
}

func TestStreamingModerationGateStreamsBeforeVerdictAndStopsAtFlag(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	gate := newModerationGate(c.Writer, ctx, cancel, true)

	written, err := gate.Write([]byte("visible prefix"))
	require.NoError(t, err)
	assert.Equal(t, len("visible prefix"), written)
	assert.Equal(t, "visible prefix", w.Body.String())

	gate.resolve(moderationVerdict{Flagged: true, Reason: "blocked"})
	written, err = gate.Write([]byte("must not be delivered"))
	assert.Zero(t, written)
	require.ErrorIs(t, err, context.Canceled)
	assert.ErrorIs(t, ctx.Err(), context.Canceled)
	assert.Equal(t, "visible prefix", w.Body.String())
	assert.True(t, gate.responseStarted())
}

func TestStreamingModerationGateContinuesAfterSafeVerdict(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	gate := newModerationGate(c.Writer, ctx, cancel, true)

	firstWritten, err := gate.Write([]byte("prefix"))
	require.NoError(t, err)
	assert.Equal(t, len("prefix"), firstWritten)
	gate.resolve(moderationVerdict{})

	lastWritten, err := gate.Write([]byte(" and suffix"))
	require.NoError(t, err)
	assert.Equal(t, len(" and suffix"), lastWritten)
	assert.Equal(t, "prefix and suffix", w.Body.String())
	assert.NoError(t, ctx.Err())
}

func TestModerationGateBlocksUnavailableOutputAndCancelsUpstream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	gate := newModerationGate(c.Writer, ctx, cancel, false)
	gate.resolve(moderationVerdict{Unavailable: true})

	gate.WriteHeader(http.StatusOK)
	n, err := gate.Write([]byte("must not be delivered"))
	assert.Zero(t, n)
	require.ErrorIs(t, err, context.Canceled)
	assert.ErrorIs(t, ctx.Err(), context.Canceled)
	assert.Empty(t, w.Body.String())
	assert.True(t, gate.blocked())
	assert.True(t, gate.unavailable())
}
