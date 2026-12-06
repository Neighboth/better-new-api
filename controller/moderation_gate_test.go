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
	gate := newModerationGate(c.Writer, ctx, cancel)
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
	gate := newModerationGate(c.Writer, ctx, cancel)
	gate.WriteHeader(http.StatusCreated)
	assert.False(t, gate.ResponseWriter.Written())
	gate.resolve(moderationVerdict{})
	n, err := gate.WriteString("safe answer")
	require.NoError(t, err)
	assert.Equal(t, 11, n)
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, "safe answer", w.Body.String())
}
