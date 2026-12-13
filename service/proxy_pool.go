package service

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var proxy429Cooldown sync.Map // proxy URL -> time.Time

func recordProxyDeadline(raw string, channelID int, deadline time.Time) {
	if raw = strings.TrimSpace(raw); raw == "" {
		return
	}
	until := extendCooldown(&proxy429Cooldown, raw, deadline)
	message := "Proxy on 429 cooldown until " + until.UTC().Format(time.RFC3339)
	model.RecordProxyPoolEvent(channelID, -1, 0, "", "cooldown_429", message)
}

func RecordProxyResponseLimit(raw string, channelID int, resp *http.Response) {
	if resp != nil && resp.StatusCode == http.StatusTooManyRequests {
		recordProxyDeadline(raw, channelID, FetchRetryDeadline(resp.Header.Get("Retry-After"), time.Now()))
	}
}

func IsProxyRateLimited(raw string) bool { return ProxyCooldownSeconds(raw) > 0 }

func ProxyCooldownSeconds(raw string) int64 {
	key := strings.TrimSpace(raw)
	for {
		value, ok := proxy429Cooldown.Load(key)
		if !ok {
			return 0
		}
		now := time.Now()
		if until := value.(time.Time); until.After(now) {
			return webRateLimit(until, now).Seconds
		}
		if proxy429Cooldown.CompareAndDelete(key, value) {
			return 0
		}
	}
}

func ProxyCooldownSnapshot(urls []string) map[string]int64 {
	out := map[string]int64{}
	for _, raw := range urls {
		if seconds := ProxyCooldownSeconds(raw); seconds > 0 {
			out[raw] = seconds
		}
	}
	return out
}

func proxyPoolSettings() (bool, time.Duration, bool) {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	minutes, err := strconv.Atoi(common.OptionMap["ProxyAutoTestIntervalMinutes"])
	if err != nil || minutes < 1 || minutes > 1440 {
		minutes = 60
	}
	return common.OptionMap["ProxyPoolEnabled"] == "true", time.Duration(minutes) * time.Minute, common.OptionMap["ProxyAutoDisableUnhealthy"] == "true"
}

const maxProxyInflight = 4

var proxyUsage = struct {
	sync.Mutex
	active map[string]int
}{active: make(map[string]int)}

// A successful observation expires after two check periods. Never treat a
// configured address, an old result or a worker's HTML page as evidence.
func proxyHealthy(p model.ProxyPoolProxy, now time.Time, interval time.Duration) bool {
	age := now.Sub(time.Unix(p.LastTestedAt, 0))
	return p.Enabled && !p.AutoDisabled && strings.TrimSpace(p.URL) != "" && p.LastTestStatus == "ok" &&
		age >= 0 && age <= 2*interval && net.ParseIP(p.EgressIP) != nil && !IsProxyRateLimited(p.URL)
}

// Rank once at assignment, never on a failed request. Keep a stable snapshot
// during sorting, even when relay bodies are closed concurrently.
func ReadyProxyAssignments(proxies []model.ProxyPoolProxy) []model.ProxyPoolProxy {
	_, interval, _ := proxyPoolSettings()
	now := time.Now()
	ready := make([]model.ProxyPoolProxy, 0, len(proxies))
	load := make(map[string]int, len(proxies))
	for _, p := range proxies {
		if !proxyHealthy(p, now, interval) {
			continue
		}
		if _, seen := load[p.URL]; seen {
			continue
		}
		proxyUsage.Lock()
		active := proxyUsage.active[p.URL]
		proxyUsage.Unlock()
		if active >= maxProxyInflight {
			continue
		}
		load[p.URL] = active
		ready = append(ready, p)
	}
	sort.SliceStable(ready, func(i, j int) bool {
		a, b := ready[i], ready[j]
		if load[a.URL] != load[b.URL] {
			return load[a.URL] < load[b.URL]
		}
		if (a.LatencyMs > 0) != (b.LatencyMs > 0) {
			return a.LatencyMs > 0
		}
		return a.LatencyMs < b.LatencyMs
	})
	return ready
}

var ErrProxyUnavailable = errors.New("assigned proxy needs a successful health check")
var ErrProxyBusy = errors.New("proxy capacity is busy")

type RelayProxy struct {
	URL     string
	Worker  bool
	Release func()
}

func isWorker(raw, kind string) bool {
	if kind == "cloudflare_worker" {
		return true
	}
	u, err := url.Parse(raw)
	return err == nil && strings.HasSuffix(strings.ToLower(u.Hostname()), ".workers.dev")
}

// The database is authoritative on each dispatch. A missing row for a bound
// proxy, inventory errors, cooldown and saturation must not become direct egress.
func AcquireRelayProxy(channelID, keyIndex int, anonymous bool, configured string) (RelayProxy, error) {
	route := RelayProxy{URL: strings.TrimSpace(configured), Worker: isWorker(configured, "")}
	enabled, interval, _ := proxyPoolSettings()
	if enabled && channelID > 0 && (keyIndex >= 0 || anonymous) {
		if anonymous {
			keyIndex = -1
		}
		p, err := model.AssignedRelayProxy(channelID, keyIndex)
		if err != nil {
			return RelayProxy{}, ErrProxyUnavailable
		}
		if p.Id > 0 {
			if delay := ProxyCooldownSeconds(p.URL); delay > 0 {
				return RelayProxy{}, &WebRateLimitError{Seconds: delay}
			}
			if !proxyHealthy(p, time.Now(), interval) {
				return RelayProxy{}, ErrProxyUnavailable
			}
			route.URL, route.Worker = strings.TrimSpace(p.URL), isWorker(p.URL, p.ProxyType)
		}
	}
	if route.URL == "" {
		return route, nil
	}
	if delay := ProxyCooldownSeconds(route.URL); delay > 0 {
		return RelayProxy{}, &WebRateLimitError{Seconds: delay}
	}
	proxyUsage.Lock()
	defer proxyUsage.Unlock()
	if proxyUsage.active[route.URL] >= maxProxyInflight || len(proxyUsage.active) >= 4096 {
		return RelayProxy{}, ErrProxyBusy
	}
	proxyUsage.active[route.URL]++
	route.Release = sync.OnceFunc(func() {
		proxyUsage.Lock()
		defer proxyUsage.Unlock()
		proxyUsage.active[route.URL]--
		if proxyUsage.active[route.URL] == 0 {
			delete(proxyUsage.active, route.URL)
		}
	})
	return route, nil
}

type leasedProxyBody struct {
	io.ReadCloser
	release func()
}

func (b *leasedProxyBody) Close() error {
	defer b.release()
	return b.ReadCloser.Close()
}

func (b *leasedProxyBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.release()
	}
	return n, err
}

// Include streaming time, not just the wait for response headers.
func LeaseProxyBody(body io.ReadCloser, release func()) io.ReadCloser {
	return &leasedProxyBody{ReadCloser: body, release: sync.OnceFunc(release)}
}
