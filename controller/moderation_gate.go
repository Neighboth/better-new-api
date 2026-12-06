package controller

import (
	"context"
	"sync"

	"github.com/gin-gonic/gin"
)

// moderationGate lets upstream inference and moderation run concurrently, but
// never commits response bytes or headers before the classifier allows them.
type moderationGate struct {
	gin.ResponseWriter
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	verdict moderationVerdict
	mu      sync.Mutex
	status  int
}

func newModerationGate(writer gin.ResponseWriter, ctx context.Context, cancel context.CancelFunc) *moderationGate {
	return &moderationGate{ResponseWriter: writer, ctx: ctx, cancel: cancel, done: make(chan struct{}), status: writer.Status()}
}

func (w *moderationGate) resolve(verdict moderationVerdict) {
	w.verdict = verdict
	close(w.done)
	if verdict.Flagged {
		w.cancel()
	}
}

func (w *moderationGate) blocked() bool {
	select {
	case <-w.done:
		return w.verdict.Flagged
	default:
		return false
	}
}

func (w *moderationGate) wait() error {
	select {
	case <-w.done:
		if w.verdict.Flagged {
			return context.Canceled
		}
		return nil
	case <-w.ctx.Done():
		return w.ctx.Err()
	}
}

func (w *moderationGate) WriteHeader(status int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.status = status
}

func (w *moderationGate) Status() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

func (w *moderationGate) WriteHeaderNow() {
	if w.wait() != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ResponseWriter.WriteHeader(w.status)
	w.ResponseWriter.WriteHeaderNow()
}

func (w *moderationGate) Write(data []byte) (int, error) {
	if err := w.wait(); err != nil {
		return 0, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ResponseWriter.WriteHeader(w.status)
	return w.ResponseWriter.Write(data)
}

func (w *moderationGate) WriteString(data string) (int, error) {
	return w.Write([]byte(data))
}

func (w *moderationGate) Flush() {
	if w.wait() != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ResponseWriter.WriteHeader(w.status)
	w.ResponseWriter.Flush()
}
