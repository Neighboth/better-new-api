package controller

import (
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

const streamResumeHeader = "X-Stream-Resume"

func wantsStreamResume(c *gin.Context) bool {
	value := strings.ToLower(strings.TrimSpace(c.GetHeader(streamResumeHeader)))
	return value == "1" || value == "true"
}

// resumableRelayFormat lists the SSE protocols whose frames can be replayed
// verbatim. Raw audio/image byte streams are deliberately excluded.
func resumableRelayFormat(format types.RelayFormat) bool {
	switch format {
	case types.RelayFormatOpenAI,
		types.RelayFormatClaude,
		types.RelayFormatGemini,
		types.RelayFormatOpenAIResponses,
		types.RelayFormatOpenAIAlphaSearch:
		return true
	default:
		return false
	}
}

// tryResumeStreamingRequest handles a client reconnect. sse.js re-sends the
// original POST with Last-Event-ID; instead of starting a second generation we
// attach to the buffered session and replay only the missed frames.
func tryResumeStreamingRequest(c *gin.Context) bool {
	lastEventID := strings.TrimSpace(c.GetHeader("Last-Event-ID"))
	if lastEventID == "" || !wantsStreamResume(c) {
		return false
	}
	id, after, ok := service.ParseStreamEventID(lastEventID)
	if !ok {
		return false
	}
	session := service.GetStreamSession(id)
	if session == nil {
		c.JSON(http.StatusGone, gin.H{
			"error": gin.H{
				"message": "stream resume session expired; retry the request",
				"type":    "invalid_request_error",
			},
		})
		return true
	}
	if !session.IsOwner(c.GetInt("id")) {
		c.JSON(http.StatusForbidden, gin.H{
			"error": gin.H{
				"message": "stream resume session belongs to another user",
				"type":    "invalid_request_error",
			},
		})
		return true
	}
	serveStreamResume(c, session, after)
	return true
}

func serveStreamResume(c *gin.Context, session *service.StreamSession, after int64) {
	if session.NeedsReset(after) {
		c.JSON(http.StatusGone, gin.H{
			"error": gin.H{
				"message": "stream resume window expired; retry the request",
				"type":    "invalid_request_error",
			},
		})
		return
	}
	session.OnClientAttached()
	defer session.OnClientDetached(session.IdleCancel())
	helper.SetEventStreamHeaders(c)
	c.Writer.WriteHeaderNow()

	last := after
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		wait := session.WaitCh()
		frames, done := session.FramesAfter(last)
		for _, frame := range frames {
			if frame.Seq <= last {
				continue
			}
			if _, err := c.Writer.Write(frame.Data); err != nil {
				return
			}
			last = frame.Seq
		}
		c.Writer.Flush()
		if done {
			// A client that reconnects after the last buffered frame (or a
			// stream that produced no frames at all) still needs a terminal
			// event, otherwise sse.js would keep retrying a finished stream.
			if last == after {
				_, _ = c.Writer.WriteString("data: [DONE]\n\n")
				c.Writer.Flush()
			}
			return
		}
		select {
		case <-wait:
		case <-heartbeat.C:
			if _, err := c.Writer.WriteString(": ping\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		case <-c.Request.Context().Done():
			return
		}
	}
}
