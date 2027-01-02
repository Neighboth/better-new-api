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

// proxyCooldownTable is retained only for source compatibility with callers
// that clean up legacy observation keys. HTTP 429 observations never block
// later requests: rotation is per-request, so ProxyCooldownSeconds and
// IsProxyRateLimited are always zero/false.
type proxyCooldownTable struct {
	sync.Mutex
	capacity int
	entries  map[string]time.Time
	overflow time.Time
}

var proxy429Cooldown = proxyCooldownTable{capacity: 4096}

func (c *proxyCooldownTable) Store(key string, until time.Time) time.Time {
	c.Lock()
	defer c.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]time.Time)
	}
	if previous, ok := c.entries[key]; ok {
		if previous.After(until) {
			return previous
		}
	} else if len(c.entries) >= c.capacity {
		now := time.Now()
		for raw, expiry := range c.entries {
			if !expiry.After(now) {
				delete(c.entries, raw)
			}
		}
		if len(c.entries) >= c.capacity {
			if until.After(c.overflow) {
				c.overflow = until
			}
			return c.overflow
		}
	}
	c.entries[key] = until
	return until
}

func (c *proxyCooldownTable) Delete(key string) {
	c.Lock()
	defer c.Unlock()
	delete(c.entries, key)
}

func (c *proxyCooldownTable) deadline(key string, now time.Time) time.Time {
	c.Lock()
	defer c.Unlock()
	until := c.entries[key]
	if !until.After(now) {
		delete(c.entries, key)
		until = time.Time{}
	}
	if c.overflow.After(now) && c.overflow.After(until) {
		return c.overflow
	}
	return until
}

func recordProxyDeadline(raw string, channelID int, deadline time.Time) {
	if raw = strings.TrimSpace(raw); raw == "" {
		return
	}
	// Record the observed 429 for the audit log only. It must never create
	// cross-request blocking state: the next request still reaches upstream or
	// rotates to another exit on its own.
	message := "Proxy returned HTTP 429; rotating per request without cooldown"
	safeURL := ""
	if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		safeURL = (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host}).String()
	}
	model.RecordProxyPoolEvent(channelID, -1, 0, safeURL, "switch_429", message)
}

func RecordProxyResponseLimit(raw string, channelID int, resp *http.Response) {
	if resp != nil && resp.StatusCode == http.StatusTooManyRequests {
		recordProxyDeadline(raw, channelID, FetchRetryDeadline(resp.Header.Get("Retry-After"), time.Now()))
	}
}

// RecordProxyRateLimitError logs an actually observed 429 without creating
// cross-request blocking state.
func RecordProxyRateLimitError(channelID int, raw string, limited *WebRateLimitError) {
	if limited == nil || limited.observedDeadline.IsZero() {
		return
	}
	recordProxyDeadline(raw, channelID, limited.observedDeadline)
}

// RecordProxyRotation writes one audit event when an anonymous request rotates
// away from a proxy or managed tunnel after a 429 or transport failure.
func RecordProxyRotation(channelID int, proxyURL, kind, message string) {
	safeURL := ""
	if parsed, err := url.Parse(proxyURL); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		safeURL = (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host}).String()
	}
	model.RecordProxyPoolEvent(channelID, -1, 0, safeURL, kind, message)
}

// IsProxyRateLimited is kept for callers that gate an in-flight retry loop.
// Observed proxy 429s never block a later request, so it is always false.
func IsProxyRateLimited(raw string) bool { return false }

// ProxyCooldownSeconds always returns 0: a proxy 429 only rotates the current
// request and never creates a cross-request cooldown.
func ProxyCooldownSeconds(raw string) int64 { return 0 }

func ProxyCooldownSnapshot(urls []string) map[string]int64 { return map[string]int64{} }

func proxyPoolSettings() (bool, time.Duration, bool) {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	minutes, err := strconv.Atoi(common.OptionMap["ProxyAutoTestIntervalMinutes"])
	if err != nil || minutes < 1 || minutes > 1440 {
		minutes = 60
	}
	// A saved 4-hour interval leaves public proxy evidence stale for most of
	// the day. Never schedule checks less often than hourly, even if the stored
	// option is higher.
	if minutes > 60 {
		minutes = 60
	}
	return common.OptionMap["ProxyPoolEnabled"] == "true", time.Duration(minutes) * time.Minute, common.OptionMap["ProxyAutoDisableUnhealthy"] == "true"
}

const maxProxyInflight = 4

type proxyTransfer struct {
	bytesPerSecond float64
	observed       time.Time
}

var proxyUsage = struct {
	sync.Mutex
	active    map[string]int
	transfers map[string]proxyTransfer
}{active: make(map[string]int), transfers: make(map[string]proxyTransfer)}

// proxyHealthyWithin reports whether a proxy's last successful observation is
// still fresh enough for the requested evidence window.
func proxyHealthyWithin(p model.ProxyPoolProxy, now time.Time, maxAge time.Duration) bool {
	age := now.Sub(time.Unix(p.LastTestedAt, 0))
	return p.Enabled && !p.AutoDisabled && strings.TrimSpace(p.URL) != "" && p.LastTestStatus == "ok" &&
		age >= 0 && age <= maxAge && net.ParseIP(p.EgressIP) != nil
}

// A successful observation expires after two assignment check periods so a
// single missed health pass does not drop a bound proxy. Public observation
// rows use the stricter single configured interval.
func proxyHealthy(p model.ProxyPoolProxy, now time.Time, interval time.Duration) bool {
	return proxyHealthyWithin(p, now, 2*interval)
}

// Rank once at assignment, never on a failed request. Keep a stable snapshot
// during sorting, even when relay bodies are closed concurrently.
func ReadyProxyAssignments(proxies []model.ProxyPoolProxy) []model.ProxyPoolProxy {
	_, interval, _ := proxyPoolSettings()
	now := time.Now()
	ready := make([]model.ProxyPoolProxy, 0, len(proxies))
	load := make(map[string]int, len(proxies))
	speed := make(map[string]float64, len(proxies))
	for _, p := range proxies {
		if !proxyHealthy(p, now, interval) {
			continue
		}
		if _, seen := load[p.URL]; seen {
			continue
		}
		proxyUsage.Lock()
		active := proxyUsage.active[p.URL]
		sample := proxyUsage.transfers[p.URL]
		proxyUsage.Unlock()
		if active >= maxProxyInflight {
			continue
		}
		load[p.URL] = active
		if age := now.Sub(sample.observed); age >= 0 && age <= interval {
			speed[p.URL] = sample.bytesPerSecond
		}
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
		if a.LatencyMs != b.LatencyMs {
			return a.LatencyMs < b.LatencyMs
		}
		return speed[a.URL] > speed[b.URL]
	})
	return ready
}

var ErrProxyUnavailable = errors.New("assigned proxy needs a successful health check")
var ErrProxyBusy = errors.New("proxy capacity is busy")
var ErrProxyAnonymousOnly = errors.New("Proxy pools are only available for anonymous channels")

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

// ProxyPoolEnabled reports whether the managed proxy pool is switched on.
func ProxyPoolEnabled() bool {
	enabled, _, _ := proxyPoolSettings()
	return enabled
}

// The database is authoritative on each dispatch. A missing row for a bound
// proxy, inventory errors, cooldown and saturation must not become direct egress.
func AcquireRelayProxy(channelID, keyIndex int, anonymous bool, configured string) (RelayProxy, error) {
	return AcquireRelayProxyExcluding(channelID, keyIndex, anonymous, configured, nil)
}

// AcquireRelayProxyExcluding is AcquireRelayProxy with a set of proxy URLs the
// current request already failed on (429 or transport error). Anonymous pool
// channels rotate to the next healthy, non-cooling proxy instead of repeating
// the first binding.
func AcquireRelayProxyExcluding(channelID, keyIndex int, anonymous bool, configured string, excluded map[string]bool) (RelayProxy, error) {
	route := RelayProxy{URL: strings.TrimSpace(configured), Worker: isWorker(configured, "")}
	enabled, interval, _ := proxyPoolSettings()
	if enabled && channelID > 0 && (keyIndex >= 0 || anonymous) {
		if anonymous {
			keyIndex = -1
			candidates, err := model.AssignedRelayProxies(channelID)
			if err != nil {
				return RelayProxy{}, ErrProxyUnavailable
			}
			if len(candidates) > 0 {
				ready := ReadyProxyAssignments(candidates)
				var (
					selected    model.ProxyPoolProxy
					hasSelected bool
				)
				for _, p := range ready {
					pURL := strings.TrimSpace(p.URL)
					if pURL == "" || (excluded != nil && excluded[pURL]) {
						continue
					}
					selected, hasSelected = p, true
					break
				}
				if !hasSelected {
					return RelayProxy{}, ErrProxyUnavailable
				}
				if !anonymous {
					return RelayProxy{}, ErrProxyAnonymousOnly
				}
				route.URL, route.Worker = strings.TrimSpace(selected.URL), isWorker(selected.URL, selected.ProxyType)
			}
		} else {
			p, err := model.AssignedRelayProxy(channelID, keyIndex)
			if err != nil {
				return RelayProxy{}, ErrProxyUnavailable
			}
			if p.Id > 0 {
				if p.SourceName != "" {
					return RelayProxy{}, ErrProxyAnonymousOnly
				}
				if !proxyHealthy(p, time.Now(), interval) {
					return RelayProxy{}, ErrProxyUnavailable
				}
				route.URL, route.Worker = strings.TrimSpace(p.URL), isWorker(p.URL, p.ProxyType)
			}
		}
	}
	if route.URL == "" {
		return route, nil
	}
	releaseRoute := sync.OnceFunc(func() {
		proxyUsage.Lock()
		defer proxyUsage.Unlock()
		proxyUsage.active[route.URL]--
		if proxyUsage.active[route.URL] == 0 {
			delete(proxyUsage.active, route.URL)
		}
	})
	// Short bursts should wait for an in-flight response to finish instead of
	// failing immediately with "proxy capacity is busy" (503).
	deadline := time.Now().Add(300 * time.Millisecond)
	for {
		proxyUsage.Lock()
		if proxyUsage.active[route.URL] < maxProxyInflight && len(proxyUsage.active) < 4096 {
			proxyUsage.active[route.URL]++
			proxyUsage.Unlock()
			route.Release = releaseRoute
			return route, nil
		}
		proxyUsage.Unlock()
		if !time.Now().Before(deadline) {
			return RelayProxy{}, ErrProxyBusy
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type leasedProxyBody struct {
	io.ReadCloser
	release  func()
	endpoint string
	start    time.Time
	bytes    int64
}

func (b *leasedProxyBody) Close() error {
	defer b.release()
	return b.ReadCloser.Close()
}

func (b *leasedProxyBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.bytes += int64(n)
	if err == io.EOF && b.endpoint != "" && b.bytes >= 64*1024 {
		b.recordTransfer(time.Now())
		b.endpoint = ""
	}
	if err != nil {
		b.release()
	}
	return n, err
}

// Completed application throughput includes consumer delays. Never generate
// synthetic download traffic or treat a small response as a speed test.
func (b *leasedProxyBody) recordTransfer(now time.Time) {
	elapsed := now.Sub(b.start)
	if elapsed < time.Millisecond {
		return
	}
	proxyUsage.Lock()
	defer proxyUsage.Unlock()
	if _, exists := proxyUsage.transfers[b.endpoint]; !exists && len(proxyUsage.transfers) >= 4096 {
		for key, sample := range proxyUsage.transfers {
			if now.Sub(sample.observed) > 24*time.Hour {
				delete(proxyUsage.transfers, key)
			}
		}
		if len(proxyUsage.transfers) >= 4096 {
			return
		}
	}
	proxyUsage.transfers[b.endpoint] = proxyTransfer{bytesPerSecond: float64(b.bytes) / elapsed.Seconds(), observed: now}
}

// Include streaming time, not just the wait for response headers.
func (route RelayProxy) LeaseBody(body io.ReadCloser, success bool, release func()) io.ReadCloser {
	b := &leasedProxyBody{ReadCloser: body, release: sync.OnceFunc(release)}
	if success {
		b.endpoint, b.start = route.URL, time.Now()
	}
	return b
}

// HealthyProxyPoolCandidates filters before loading the inventory into memory.
func HealthyProxyPoolCandidates() ([]model.ProxyPoolProxy, error) {
	_, interval, _ := proxyPoolSettings()
	return model.ListHealthyProxyPoolCandidates(time.Now().Add(-2 * interval).Unix())
}
