package controller

import (
	"context"
	"sync"

	"github.com/gin-gonic/gin"
)

// moderationGate lets upstream inference and moderation run concurrently. For
// non-streaming requests it withholds output until the classifier allows it;
// streaming requests are cut off if a later verdict flags the prompt.
type moderationGate struct {
	gin.ResponseWriter
	ctx               context.Context
	cancel            context.CancelFunc
	done              chan struct{}
	verdict           moderationVerdict
	mu                sync.Mutex
	status            int
	streaming         bool
	responseCommitted bool
}

func newModerationGate(writer gin.ResponseWriter, ctx context.Context, cancel context.CancelFunc, streaming bool) *moderationGate {
	return &moderationGate{
		ResponseWriter: writer,
		ctx:            ctx,
		cancel:         cancel,
		done:           make(chan struct{}),
		status:         writer.Status(),
		streaming:      streaming,
	}
}

func (w *moderationGate) resolve(verdict moderationVerdict) {
	w.mu.Lock()
	w.verdict = verdict
	close(w.done)
	w.mu.Unlock()
	if verdict.Flagged || verdict.Unavailable {
		w.cancel()
	}
}

func (w *moderationGate) blocked() bool {
	select {
	case <-w.done:
		return w.verdict.Flagged || w.verdict.Unavailable
	default:
		return false
	}
}

func (w *moderationGate) unavailable() bool {
	select {
	case <-w.done:
		return w.verdict.Unavailable
	default:
		return false
	}
}

func (w *moderationGate) blockReason() string {
	select {
	case <-w.done:
		return w.verdict.Reason
	default:
		return ""
	}
}

func (w *moderationGate) wait() error {
	select {
	case <-w.done:
		if w.verdict.Flagged || w.verdict.Unavailable {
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

func (w *moderationGate) responseStarted() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.responseCommitted
}

func (w *moderationGate) WriteHeaderNow() {
	if !w.streaming && w.wait() != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.verdict.Flagged || w.verdict.Unavailable || w.ctx.Err() != nil {
		return
	}
	w.ResponseWriter.WriteHeader(w.status)
	w.ResponseWriter.WriteHeaderNow()
	w.responseCommitted = true
}

func (w *moderationGate) Write(data []byte) (int, error) {
	if !w.streaming {
		if err := w.wait(); err != nil {
			return 0, err
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.verdict.Flagged || w.verdict.Unavailable {
		return 0, context.Canceled
	}
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	w.ResponseWriter.WriteHeader(w.status)
	n, err := w.ResponseWriter.Write(data)
	if n > 0 || err == nil {
		w.responseCommitted = true
	}
	return n, err
}

func (w *moderationGate) WriteString(data string) (int, error) {
	return w.Write([]byte(data))
}

func (w *moderationGate) Flush() {
	if !w.streaming && w.wait() != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.verdict.Flagged || w.verdict.Unavailable || w.ctx.Err() != nil {
		return
	}
	w.ResponseWriter.WriteHeader(w.status)
	w.ResponseWriter.Flush()
	w.responseCommitted = true
}
