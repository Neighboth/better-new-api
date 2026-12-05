package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// Resumable streaming keeps the upstream generation alive while the client is
// disconnected and buffers the SSE frames it produced. A reconnecting client
// sends the last event id it parsed and receives only the frames it missed.
// This makes a dropped connection (mobile network switch, sleeping laptop,
// flaky tunnel) continue exactly where it stopped instead of restarting the
// generation or losing the answer.
const (
	StreamResumeMaxLifetime = 30 * time.Minute
	streamResumeMaxBytes    = 4 << 20
	streamResumeMaxFrames   = 20000
	streamResumeMaxSessions = 256
	streamResumeRetainDone  = 10 * time.Minute
	streamResumeIdleCancel  = 90 * time.Second
)

// StreamFrame is one buffered SSE event with the sequence number embedded in
// the `id:` field.
type StreamFrame struct {
	Seq  int64
	Data []byte
}

// StreamSession is the buffer of one resumable streaming response. It is safe
// for concurrent use by the generation writer and one or more reconnecting
// readers.
type StreamSession struct {
	ID     string
	UserID int

	mu         sync.Mutex
	frames     []StreamFrame
	bytes      int
	nextSeq    int64
	earliest   int64
	truncated  bool
	done       bool
	createdAt  time.Time
	finishedAt time.Time
	notify     chan struct{}
	idleTimer  *time.Timer
	cancel     context.CancelFunc
	removed    bool
}

var (
	streamSessionsMu sync.Mutex
	streamSessions   = map[string]*StreamSession{}
	streamJanitor    sync.Once
)

const streamSessionResumeNotice = "stream resume window expired; restart the request"

// NewStreamSession registers a resumable stream and returns it. It returns nil
// when the process already holds too many sessions; callers then fall back to
// the ordinary non-resumable stream.
func NewStreamSession(userID int) *StreamSession {
	id, err := randomStreamID()
	if err != nil {
		return nil
	}
	now := time.Now()
	session := &StreamSession{
		ID:        id,
		UserID:    userID,
		nextSeq:   1,
		earliest:  1,
		createdAt: now,
		notify:    make(chan struct{}),
	}

	streamSessionsMu.Lock()
	if len(streamSessions) >= streamResumeMaxSessions {
		evicted := false
		for key, candidate := range streamSessions {
			candidate.mu.Lock()
			finished := candidate.done && time.Since(candidate.finishedAt) > time.Minute
			candidate.mu.Unlock()
			if finished {
				delete(streamSessions, key)
				evicted = true
				break
			}
		}
		if !evicted {
			streamSessionsMu.Unlock()
			return nil
		}
	}
	streamSessions[id] = session
	streamSessionsMu.Unlock()

	streamJanitor.Do(func() { go runStreamSessionJanitor() })
	return session
}

func randomStreamID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// GetStreamSession resolves a stream id to its live buffer.
func GetStreamSession(id string) *StreamSession {
	streamSessionsMu.Lock()
	defer streamSessionsMu.Unlock()
	return streamSessions[id]
}

// ParseStreamEventID splits "<streamID>:<seq>" as emitted in SSE id fields.
func ParseStreamEventID(value string) (string, int64, bool) {
	value = strings.TrimSpace(value)
	idx := strings.LastIndexByte(value, ':')
	if idx <= 0 || idx == len(value)-1 {
		return "", 0, false
	}
	seq, err := strconv.ParseInt(value[idx+1:], 10, 64)
	if err != nil || seq < 0 {
		return "", 0, false
	}
	return value[:idx], seq, true
}

// CanResumeStream reports whether the request carries a resumable stream id
// that belongs to the user. Middleware uses it to skip channel distribution on
// reconnect, where no new upstream request is made.
func CanResumeStream(lastEventID string, userID int) bool {
	id, _, ok := ParseStreamEventID(lastEventID)
	if !ok {
		return false
	}
	session := GetStreamSession(id)
	if session == nil {
		return false
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.UserID == userID
}

func (s *StreamSession) IsOwner(userID int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.UserID == userID
}

// AppendFramePayload stores one raw SSE event and returns the payload to write
// to the currently attached client, with the resume id injected. It returns
// nil when the session is unusable.
func (s *StreamSession) AppendFramePayload(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.removed {
		return nil
	}
	seq := s.nextSeq
	s.nextSeq++
	idLine := "id: " + s.ID + ":" + strconv.FormatInt(seq, 10) + "\n"
	payload := make([]byte, 0, len(idLine)+len(raw)+2)
	payload = append(payload, idLine...)
	payload = append(payload, raw...)
	payload = append(payload, '\n', '\n')

	s.frames = append(s.frames, StreamFrame{Seq: seq, Data: payload})
	s.bytes += len(payload)
	for s.bytes > streamResumeMaxBytes || len(s.frames) > streamResumeMaxFrames {
		if len(s.frames) <= 1 {
			break
		}
		s.bytes -= len(s.frames[0].Data)
		s.frames = s.frames[1:]
		s.earliest = s.frames[0].Seq
		s.truncated = true
	}
	s.signalLocked()
	return payload
}

// FramesAfter returns buffered frames with seq > after and whether the stream
// has finished.
func (s *StreamSession) FramesAfter(after int64) ([]StreamFrame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := 0
	if after >= s.earliest {
		start = int(after - s.earliest + 1)
		if start > len(s.frames) {
			start = len(s.frames)
		}
	}
	out := make([]StreamFrame, len(s.frames)-start)
	copy(out, s.frames[start:])
	return out, s.done
}

// EarliestSeq is the first sequence number still buffered.
func (s *StreamSession) EarliestSeq() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.earliest
}

// NeedsReset reports that the client cursor is older than the retained window.
func (s *StreamSession) NeedsReset(after int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return after+1 < s.earliest
}

// WaitCh returns a channel that is closed when the next frame arrives or the
// stream finishes.
func (s *StreamSession) WaitCh() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notify
}

func (s *StreamSession) signalLocked() {
	close(s.notify)
	s.notify = make(chan struct{})
}

// Finish marks the stream as complete. Buffered frames stay readable for the
// retention window so a late reconnect can still replay the tail.
func (s *StreamSession) Finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	s.done = true
	s.finishedAt = time.Now()
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
	s.signalLocked()
}

// MarkUnused removes a session whose response turned out not to be SSE.
func (s *StreamSession) MarkUnused() {
	s.mu.Lock()
	s.removed = true
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
	s.signalLocked()
	s.mu.Unlock()
	streamSessionsMu.Lock()
	delete(streamSessions, s.ID)
	streamSessionsMu.Unlock()
}

// SetCancel registers the cancel func used to stop the detached generation
// when no client reconnects within the grace window.
func (s *StreamSession) SetCancel(cancel context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel = cancel
}

// IdleCancel returns the registered cancel func, if any.
func (s *StreamSession) IdleCancel() context.CancelFunc {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancel
}

// OnClientAttached cancels the idle shutdown started when the previous client
// disappeared.
func (s *StreamSession) OnClientAttached() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
}

// OnClientDetached schedules cancellation of the detached generation when no
// client reconnects within the grace window. This bounds the cost of a user
// closing the tab forever.
func (s *StreamSession) OnClientDetached(cancel context.CancelFunc) {
	if cancel == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done || s.idleTimer != nil {
		return
	}
	s.idleTimer = time.AfterFunc(streamResumeIdleCancel, cancel)
}

func runStreamSessionJanitor() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		var expired []*StreamSession
		streamSessionsMu.Lock()
		for id, session := range streamSessions {
			session.mu.Lock()
			shouldRemove := (session.done && now.Sub(session.finishedAt) > streamResumeRetainDone) ||
				(!session.done && now.Sub(session.createdAt) > StreamResumeMaxLifetime)
			session.mu.Unlock()
			if shouldRemove {
				delete(streamSessions, id)
				expired = append(expired, session)
			}
		}
		streamSessionsMu.Unlock()
		for _, session := range expired {
			session.mu.Lock()
			session.removed = true
			session.done = true
			if session.idleTimer != nil {
				session.idleTimer.Stop()
				session.idleTimer = nil
			}
			session.signalLocked()
			session.mu.Unlock()
		}
	}
}

// ResumableStreamWriter frames SSE writes, injects the resume id into every
// event, and keeps buffering after the client disconnects. Non-SSE responses
// pass through untouched and release their session.
type ResumableStreamWriter struct {
	gin.ResponseWriter
	session *StreamSession
	cancel  context.CancelFunc

	pending  bytes.Buffer
	checked  bool
	sse      bool
	detached bool
	unused   bool
	writeMu  sync.Mutex
}

func NewResumableStreamWriter(w gin.ResponseWriter, session *StreamSession, cancel context.CancelFunc) *ResumableStreamWriter {
	if session != nil && cancel != nil {
		session.SetCancel(cancel)
	}
	return &ResumableStreamWriter{ResponseWriter: w, session: session, cancel: cancel}
}

func (w *ResumableStreamWriter) Write(p []byte) (int, error) {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	if !w.checked {
		w.checked = true
		w.sse = strings.HasPrefix(strings.ToLower(w.Header().Get("Content-Type")), "text/event-stream")
		if !w.sse {
			w.unused = true
			w.session.MarkUnused()
		}
	}
	if !w.sse {
		return w.ResponseWriter.Write(p)
	}
	_, _ = w.pending.Write(p)
	w.flushFramesLocked()
	return len(p), nil
}

func (w *ResumableStreamWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *ResumableStreamWriter) flushFramesLocked() {
	for {
		frame, ok := nextSSEFrame(&w.pending)
		if !ok {
			break
		}
		payload := w.session.AppendFramePayload(frame)
		if payload == nil {
			continue
		}
		if w.detached {
			continue
		}
		_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := w.ResponseWriter.Write(payload); err != nil {
			w.detachLocked()
		}
	}
}

func (w *ResumableStreamWriter) Flush() {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	if w.sse {
		w.flushFramesLocked()
	}
	if !w.detached {
		w.ResponseWriter.Flush()
	}
}

// Finish flushes any trailing partial frame and marks the session complete.
func (w *ResumableStreamWriter) Finish() {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	if !w.sse {
		// The response never turned into an SSE stream (validation error,
		// non-stream JSON body, ...). Release the session so the buffer does
		// not linger until the janitor runs.
		if !w.unused {
			w.unused = true
			w.session.MarkUnused()
		}
		return
	}
	if w.unused {
		return
	}
	if w.pending.Len() > 0 {
		frame := append([]byte(nil), w.pending.Bytes()...)
		w.pending.Reset()
		if payload := w.session.AppendFramePayload(frame); payload != nil && !w.detached {
			_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(30 * time.Second))
			if _, err := w.ResponseWriter.Write(payload); err != nil {
				w.detachLocked()
			}
		}
	}
	w.session.Finish()
}

func (w *ResumableStreamWriter) detachLocked() {
	if w.detached {
		return
	}
	w.detached = true
	w.session.OnClientDetached(w.cancel)
}

// Unwrap lets http.NewResponseController reach the real writer.
func (w *ResumableStreamWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// nextSSEFrame extracts one complete event, keeping the trailing partial event
// in the buffer. It accepts LF, CRLF, and CR line endings.
func nextSSEFrame(buf *bytes.Buffer) ([]byte, bool) {
	data := buf.Bytes()
	best := -1
	sepLen := 0
	for i := 0; i < len(data); i++ {
		switch {
		case data[i] == '\n' && i+1 < len(data) && data[i+1] == '\n':
			best, sepLen = i, 2
		case data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' &&
			i+3 < len(data) && data[i+2] == '\r' && data[i+3] == '\n':
			best, sepLen = i, 4
		case data[i] == '\r' && i+1 < len(data) && data[i+1] == '\r':
			best, sepLen = i, 2
		}
		if best >= 0 {
			break
		}
	}
	if best < 0 {
		return nil, false
	}
	frame := append([]byte(nil), data[:best]...)
	remaining := append([]byte(nil), data[best+sepLen:]...)
	buf.Reset()
	_, _ = buf.Write(remaining)
	return frame, true
}
