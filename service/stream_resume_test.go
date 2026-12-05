package service

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gin-gonic/gin"
)

func TestParseStreamEventID(t *testing.T) {
	id, seq, ok := ParseStreamEventID("abc123:42")
	require.True(t, ok)
	assert.Equal(t, "abc123", id)
	assert.Equal(t, int64(42), seq)

	for _, invalid := range []string{"", "abc123", ":42", "abc123:", "abc123:-1", "abc123:not-a-number"} {
		_, _, ok := ParseStreamEventID(invalid)
		assert.False(t, ok, invalid)
	}
}

func TestStreamSessionReplaysOnlyMissedFrames(t *testing.T) {
	session := NewStreamSession(7)
	require.NotNil(t, session)
	t.Cleanup(session.MarkUnused)

	first := session.AppendFramePayload([]byte("data: one"))
	second := session.AppendFramePayload([]byte("data: two"))
	require.NotNil(t, first)
	require.NotNil(t, second)
	assert.Contains(t, string(first), "id: "+session.ID+":1\n")
	assert.Contains(t, string(second), "id: "+session.ID+":2\n")

	frames, done := session.FramesAfter(1)
	require.Len(t, frames, 1)
	assert.Equal(t, int64(2), frames[0].Seq)
	assert.False(t, done)

	session.Finish()
	frames, done = session.FramesAfter(1)
	require.Len(t, frames, 1)
	assert.True(t, done)

	assert.True(t, session.IsOwner(7))
	assert.False(t, session.IsOwner(8))
	assert.False(t, session.NeedsReset(1))
}

func TestStreamSessionRejectsCursorOlderThanRetainedWindow(t *testing.T) {
	session := NewStreamSession(7)
	require.NotNil(t, session)
	t.Cleanup(session.MarkUnused)

	for i := 0; i < 3; i++ {
		session.AppendFramePayload([]byte("data: frame"))
	}
	session.mu.Lock()
	session.earliest = 3
	session.mu.Unlock()

	assert.True(t, session.NeedsReset(1))
	assert.False(t, session.NeedsReset(2))
}

func TestNextSSEFrameAcceptsAllLineEndings(t *testing.T) {
	cases := map[string]struct {
		input string
		frame string
		rest  string
	}{
		"lf":   {input: "data: a\n\nremaining", frame: "data: a", rest: "remaining"},
		"crlf": {input: "data: a\r\n\r\nremaining", frame: "data: a", rest: "remaining"},
		"cr":   {input: "data: a\r\rremaining", frame: "data: a", rest: "remaining"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			buf := bytes.NewBufferString(tc.input)
			frame, ok := nextSSEFrame(buf)
			require.True(t, ok)
			assert.Equal(t, tc.frame, string(frame))
			assert.Equal(t, tc.rest, buf.String())
		})
	}

	buf := bytes.NewBufferString("data: partial")
	_, ok := nextSSEFrame(buf)
	assert.False(t, ok)
}

func TestResumableStreamWriterInjectsResumeIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Writer.Header().Set("Content-Type", "text/event-stream")

	session := NewStreamSession(7)
	require.NotNil(t, session)
	t.Cleanup(session.MarkUnused)

	writer := NewResumableStreamWriter(c.Writer, session, nil)
	_, err := writer.WriteString("data: hello\n\n")
	require.NoError(t, err)
	writer.Finish()

	body := recorder.Body.String()
	assert.Contains(t, body, "id: "+session.ID+":1\n")
	assert.Contains(t, body, "data: hello\n\n")

	frames, done := session.FramesAfter(0)
	require.Len(t, frames, 1)
	assert.True(t, done)
}

func TestResumableStreamWriterPassesNonSSEThrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Writer.Header().Set("Content-Type", "application/json")

	session := NewStreamSession(7)
	require.NotNil(t, session)

	writer := NewResumableStreamWriter(c.Writer, session, nil)
	_, err := writer.WriteString("{\"error\":\"bad\"}")
	require.NoError(t, err)
	writer.Finish()

	assert.Equal(t, "{\"error\":\"bad\"}", recorder.Body.String())
	assert.Nil(t, GetStreamSession(session.ID))
	assert.False(t, strings.Contains(recorder.Body.String(), "id: "))
}
