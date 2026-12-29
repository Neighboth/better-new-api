package discordbot

import (
	"bytes"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
)

// Keep the cooldown across gateway reconnects and local settings restarts.
// A global pause is conservative even for a Discord route-only limit.
var discordPause retryPause

type retryPause struct {
	mu    sync.Mutex
	until time.Time
}

func (p *retryPause) deadline() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.until
}

func (p *retryPause) record(header string, seconds float64) {
	now := time.Now()
	if extra, err := strconv.ParseFloat(header, 64); err == nil && extra > seconds {
		seconds = extra
	}
	until := service.FetchRetryDeadline(header, now)
	if seconds > 0 {
		rounded := strconv.FormatFloat(math.Ceil(seconds), 'f', 0, 64)
		if other := service.FetchRetryDeadline(rounded, now); other.After(until) {
			until = other
		}
	}
	// A malformed or hostile Retry-After must never freeze the bot for days.
	if maxUntil := now.Add(time.Hour); until.After(maxUntil) {
		until = maxUntil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if until.After(p.until) {
		p.until = until
	}
}

type discordREST struct {
	base  http.RoundTripper
	pause *retryPause
}

func (d discordREST) RoundTrip(req *http.Request) (*http.Response, error) {
	if d.pause.deadline().After(time.Now()) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("Discord REST cooldown active")
	}
	res, err := d.base.RoundTrip(req)
	if err != nil || res.StatusCode != http.StatusTooManyRequests {
		return res, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(res.Body, 8192))
	_ = res.Body.Close()
	var limit struct {
		RetryAfter float64 `json:"retry_after"`
	}
	_ = common.Unmarshal(raw, &limit)
	d.pause.record(res.Header.Get("Retry-After"), limit.RetryAfter)
	if readErr != nil {
		return nil, readErr
	}
	res.Body = io.NopCloser(bytes.NewReader(raw))
	return res, nil
}
