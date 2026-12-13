package service

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FetchRetryDeadline never shortens a provider's Retry-After to one day.
// An unrepresentable duration saturates instead of wrapping.
func FetchRetryDeadline(header string, now time.Time) time.Time {
	value := strings.TrimSpace(header)
	if value != "" && strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) == -1 {
		seconds, err := strconv.ParseUint(value, 10, 64)
		maximum := uint64((1<<63 - 1) / int64(time.Second))
		if err != nil || seconds > maximum {
			seconds = maximum
		}
		return now.Add(time.Duration(max(seconds, 1)) * time.Second)
	}
	if parsed, err := http.ParseTime(value); err == nil && parsed.After(now) {
		return parsed
	}
	return now.Add(retryAfterCooldown(value, now))
}

type WebRateLimitError struct{ Seconds int64 }

func (e *WebRateLimitError) Error() string {
	return fmt.Sprintf("upstream returned 429; retry after %d seconds", e.Seconds)
}

func webRateLimit(deadline, now time.Time) *WebRateLimitError {
	remaining := deadline.Sub(now)
	seconds := int64(remaining / time.Second)
	if remaining%time.Second != 0 {
		seconds++
	}
	return &WebRateLimitError{Seconds: max(1, seconds)}
}

type webHostState struct {
	active   int
	deadline time.Time
}

type webRequestLimits struct {
	sync.Mutex
	hosts map[string]*webHostState
}

var webpageLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
var ErrWebRequestCapacity = errors.New("web request capacity is busy")

type webLimitTransport struct {
	base     http.RoundTripper
	limits   *webRequestLimits
	provider string
}

// Reserve a record before dialing, including on redirects, so concurrent 429s
// cannot fill the table and cause an active cooldown to be discarded.
func (t webLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := strings.TrimSuffix(strings.ToLower(req.URL.Hostname()), ".")
	if t.provider != "" {
		host = t.provider
	}
	limits := t.limits
	limits.Lock()
	now := time.Now()
	state := limits.hosts[host]
	if state == nil {
		if len(limits.hosts) >= 1024 {
			for key, entry := range limits.hosts {
				if entry.active == 0 && !entry.deadline.After(now) {
					delete(limits.hosts, key)
				}
			}
		}
		if len(limits.hosts) >= 1024 {
			limits.Unlock()
			if req.Body != nil {
				_ = req.Body.Close()
			}
			return nil, ErrWebRequestCapacity
		}
		state = &webHostState{}
		limits.hosts[host] = state
	}
	if state.deadline.After(now) {
		err := webRateLimit(state.deadline, now)
		limits.Unlock()
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	state.active++
	limits.Unlock()

	res, err := t.base.RoundTrip(req)
	limited := err == nil && res.StatusCode == http.StatusTooManyRequests
	limits.Lock()
	now = time.Now()
	state.active--
	if limited {
		if deadline := FetchRetryDeadline(res.Header.Get("Retry-After"), now); deadline.After(state.deadline) {
			state.deadline = deadline
		}
		err = webRateLimit(state.deadline, now)
	}
	if state.active == 0 && !state.deadline.After(now) {
		delete(limits.hosts, host)
	}
	limits.Unlock()
	if limited {
		_ = res.Body.Close()
		return nil, err
	}
	return res, err
}

func (limits *webRequestLimits) get(client *http.Client, req *http.Request) (*http.Response, error) {
	if client == nil || client.Transport == nil || req.Method != http.MethodGet || req.Body != nil {
		return nil, errors.New("web GET transport unavailable")
	}
	guarded := *client
	guarded.Transport = webLimitTransport{base: client.Transport, limits: limits}
	res, err := guarded.Do(req)
	var limited *WebRateLimitError
	if errors.As(err, &limited) {
		return nil, limited
	}
	return res, err
}

func FetchWebpageText(req *http.Request) (*http.Response, error) {
	return webpageLimits.get(GetSSRFProtectedHTTPClient(), req)
}

// Share the cooldown across provider operations, independent of the selected
// account, key, model, proxy or route. Keep it separate from public web fetches.
var providerLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}

func DoProviderRequest(client *http.Client, req *http.Request) (*http.Response, error) {
	guarded := *client
	base := guarded.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	host := strings.TrimSuffix(strings.ToLower(req.URL.Hostname()), ".")
	if port := req.URL.Port(); port != "" && port != "443" && port != "80" {
		host += ":" + port
	}
	guarded.Transport = webLimitTransport{base: base, limits: providerLimits, provider: host}
	guarded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if guarded.Timeout == 0 || guarded.Timeout > 120*time.Second {
		guarded.Timeout = 120 * time.Second
	}
	res, err := guarded.Do(req)
	var limited *WebRateLimitError
	if errors.As(err, &limited) {
		return nil, limited
	}
	return res, err
}
