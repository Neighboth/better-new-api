package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	if parsed, err := http.ParseTime(value); err == nil {
		if parsed.After(now) {
			return parsed
		}
		return now.Add(time.Second)
	}
	return now.Add(time.Minute)
}

type WebRateLimitError struct {
	Seconds int64
	// Only set when this request actually received a 429. A local rejection
	// must not penalize a proxy that never handled the request.
	observedDeadline time.Time
}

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
	base         http.RoundTripper
	limits       *webRequestLimits
	provider     string
	keepResponse bool
	// anonymous lanes rotate exits on 429: a 429 on one exit must not create a
	// provider-wide cooldown that blocks the retry through the next exit. The
	// caller records the provider cooldown only if every exit failed.
	anonymous bool
}

// net/http otherwise discards the CONNECT status and headers, making a 429
// indistinguishable from a broken connection to a caller considering a retry.
type proxyConnectLimit struct{ retryAfter string }

func (e *proxyConnectLimit) Error() string { return "proxy CONNECT rate limited" }

func providerKey(target *url.URL) string {
	host := strings.TrimSuffix(strings.ToLower(target.Hostname()), ".")
	if port := target.Port(); port != "" && port != "443" && port != "80" {
		host += ":" + port
	}
	return host
}

// Check before route selection as well as at the actual transport boundary.
func ProviderCooldown(target *url.URL) *WebRateLimitError {
	providerLimits.Lock()
	defer providerLimits.Unlock()
	now := time.Now()
	if state := providerLimits.hosts[providerKey(target)]; state != nil && state.deadline.After(now) {
		return webRateLimit(state.deadline, now)
	}
	return nil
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
	if !t.anonymous && state.deadline.After(now) {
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
	limited := err == nil && res != nil && res.StatusCode == http.StatusTooManyRequests
	var connect *proxyConnectLimit
	connectLimited := errors.As(err, &connect)
	limits.Lock()
	now = time.Now()
	state.active--
	if limited || connectLimited {
		var retryAfter string
		var deadline time.Time
		if connectLimited {
			retryAfter = connect.retryAfter
		} else {
			retryAfter = res.Header.Get("Retry-After")
		}
		deadline = FetchRetryDeadline(retryAfter, now)
		if !t.anonymous && deadline.After(state.deadline) {
			state.deadline = deadline
		}
		if connectLimited || !t.keepResponse {
			limit := webRateLimit(deadline, now)
			limit.observedDeadline = deadline
			err = limit
		}
	}
	if state.active == 0 && !state.deadline.After(now) {
		delete(limits.hosts, host)
	}
	limits.Unlock()
	if limited && !t.keepResponse {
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

// DoRelayRequest keys the cooldown by the original destination, even when a
// worker handles transport. Preserve upstream bodies and streaming timeouts.
func DoRelayRequest(client *http.Client, req *http.Request, target *url.URL) (*http.Response, error) {
	return doProviderRequest(client, req, providerKey(target), true, false)
}

// DoRelayRequestAnonymous is DoRelayRequest for an anonymous channel that
// rotates exits on 429. It reports a 429 response (or a proxy CONNECT 429
// error) without writing a provider-wide cooldown; the caller records that
// cooldown only when no other exit could serve the request.
func DoRelayRequestAnonymous(client *http.Client, req *http.Request, target *url.URL) (*http.Response, error) {
	return doProviderRequest(client, req, providerKey(target), true, true)
}

// RecordProviderRateLimit writes the provider-wide cooldown after an anonymous
// request exhausted its exits or an ordinary request received a final 429.
func RecordProviderRateLimit(target *url.URL, retryAfter string) {
	if target == nil {
		return
	}
	host := providerKey(target)
	now := time.Now()
	providerLimits.Lock()
	defer providerLimits.Unlock()
	state := providerLimits.hosts[host]
	if state == nil {
		if len(providerLimits.hosts) >= 1024 {
			for key, entry := range providerLimits.hosts {
				if entry.active == 0 && !entry.deadline.After(now) {
					delete(providerLimits.hosts, key)
				}
			}
		}
		if len(providerLimits.hosts) >= 1024 {
			return
		}
		state = &webHostState{}
		providerLimits.hosts[host] = state
	}
	if deadline := FetchRetryDeadline(retryAfter, now); deadline.After(state.deadline) {
		state.deadline = deadline
	}
}

func DoProviderRequest(client *http.Client, req *http.Request) (*http.Response, error) {
	return doProviderRequest(client, req, providerKey(req.URL), false, false)
}

func doProviderRequest(client *http.Client, req *http.Request, host string, keepResponse bool, anonymous bool) (*http.Response, error) {
	guarded := *client
	base := guarded.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	guarded.Transport = webLimitTransport{base: base, limits: providerLimits, provider: host, keepResponse: keepResponse, anonymous: anonymous}
	guarded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if !keepResponse && (guarded.Timeout == 0 || guarded.Timeout > 120*time.Second) {
		guarded.Timeout = 120 * time.Second
	}
	res, err := guarded.Do(req)
	var limited *WebRateLimitError
	if errors.As(err, &limited) {
		return nil, limited
	}
	return res, err
}
