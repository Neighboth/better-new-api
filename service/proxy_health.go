package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
)

// Serialize manual and scheduled inventory checks against their shared remote
// service. Capacity is bounded but parallel: eight workers keep the due queue
// moving while staying polite. Manual checks wait briefly for a free slot so
// one manual test never fails merely because an automatic sweep is busy.
const proxyHealthConcurrency = 24

var proxyHealthSlot = make(chan struct{}, proxyHealthConcurrency)

const (
	egressCheckURL = "https://api.ipify.org?format=json"
	egressTraceURL = "https://www.cloudflare.com/cdn-cgi/trace"
)

// proxyProbeTargets tries the established egress oracle first and the
// Cloudflare trace as a fallback. A 429 on both is recorded as the proxy's
// rate-limited observation instead of silently turning into a generic failure.
var proxyProbeTargets = []string{egressCheckURL, egressTraceURL}

var proxyHealthLocks = struct {
	sync.Mutex
	entries map[int]*proxyHealthCheckLock
}{entries: make(map[int]*proxyHealthCheckLock)}

type proxyHealthCheckLock struct {
	mu   sync.Mutex
	refs int
}

// lockProxyHealthCheck prevents an automatic sweep and a manual Test click
// from racing on the same row and failing SaveProxyHealth's optimistic check.
func lockProxyHealthCheck(id int) func() {
	if id <= 0 {
		return func() {}
	}
	proxyHealthLocks.Lock()
	entry := proxyHealthLocks.entries[id]
	if entry == nil {
		entry = &proxyHealthCheckLock{}
		proxyHealthLocks.entries[id] = entry
	}
	entry.refs++
	proxyHealthLocks.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		proxyHealthLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(proxyHealthLocks.entries, id)
		}
		proxyHealthLocks.Unlock()
	}
}

func acquireProxyHealthSlot(ctx context.Context, automatic bool) error {
	if automatic {
		select {
		case proxyHealthSlot <- struct{}{}:
			return nil
		default:
			return ErrProxyBusy
		}
	}
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case proxyHealthSlot <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ErrProxyBusy
	}
}

func proxyProbeFailureMessage(err error) string {
	if err == nil || errors.Is(err, ErrProxyUnavailable) {
		return "Egress check failed"
	}
	detail := strings.TrimSpace(err.Error())
	if detail == "" {
		return "Egress check failed"
	}
	if len(detail) > 300 {
		detail = detail[:300]
	}
	return "Egress check failed: " + detail
}

func rateLimitStatusMessage(scope string, limited *WebRateLimitError) string {
	if limited == nil {
		return scope + " returned HTTP 429"
	}
	if limited.Seconds > 0 {
		return fmt.Sprintf("%s returned HTTP 429 (retry after %ds)", scope, limited.Seconds)
	}
	return scope + " returned HTTP 429"
}

func probeProxy(ctx context.Context, p model.ProxyPoolProxy) (string, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	transport := newRelayHTTPTransport()
	transport.Proxy = nil
	transport.TLSClientConfig = nil
	defer transport.CloseIdleConnections()
	worker := isWorker(p.URL, p.ProxyType)
	workerEndpoint := ""
	if worker {
		workerEndpoint = strings.TrimSpace(p.URL)
		if !strings.Contains(workerEndpoint, "://") {
			workerEndpoint = "https://" + workerEndpoint
		}
	} else {
		u, err := common.ParseProxyURLStrict(p.URL)
		if err != nil || u == nil || configureProxyTransport(transport, u) != nil {
			return "", 0, ErrProxyUnavailable
		}
	}
	client := &http.Client{Transport: transport}
	var (
		lastErr     error
		lastLimited *WebRateLimitError
		lastLatency int64
	)
	for i, targetURL := range proxyProbeTargets {
		target, _ := url.Parse(targetURL)
		if target == nil {
			continue
		}
		endpoint := targetURL
		if worker {
			endpoint = workerEndpoint
		}
		attemptCtx, attemptCancel := context.WithCancel(ctx)
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			remainingTargets := len(proxyProbeTargets) - i
			if remaining <= 0 {
				attemptCancel()
				break
			}
			budget := remaining / time.Duration(remainingTargets)
			if budget < time.Second {
				budget = min(remaining, time.Second)
			}
			attemptCtx, attemptCancel = context.WithTimeout(ctx, budget)
		}
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, endpoint, nil)
		if err != nil {
			attemptCancel()
			lastErr = err
			continue
		}
		if worker {
			req.Header.Set("X-Target-URL", targetURL)
		}
		start := time.Now()
		resp, err := doProviderRequest(client, req, providerKey(target), true, false)
		elapsed := max(1, time.Since(start).Milliseconds())
		if err != nil {
			attemptCancel()
			var limited *WebRateLimitError
			if errors.As(err, &limited) {
				if limited.observedDeadline.IsZero() {
					limited = &WebRateLimitError{Seconds: max(1, limited.Seconds)}
				}
				lastLimited = limited
				lastLatency = elapsed
				break
			}
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			deadline := FetchRetryDeadline(resp.Header.Get("Retry-After"), time.Now())
			lastLimited = &WebRateLimitError{Seconds: webRateLimit(deadline, time.Now()).Seconds, observedDeadline: deadline}
			lastLatency = elapsed
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
			_ = resp.Body.Close()
			attemptCancel()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("egress probe returned HTTP %d", resp.StatusCode)
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
			_ = resp.Body.Close()
			attemptCancel()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 4097))
		_ = resp.Body.Close()
		attemptCancel()
		if readErr != nil || len(data) > 4096 {
			lastErr = errors.New("egress probe response could not be read")
			continue
		}
		ip := parseEgressProbeBody(string(data))
		if ip == "" {
			lastErr = errors.New("egress probe returned an invalid address")
			continue
		}
		return ip, elapsed, nil
	}
	if lastLimited != nil {
		return "", lastLatency, lastLimited
	}
	if lastErr == nil {
		lastErr = ErrProxyUnavailable
	}
	return "", 0, lastErr
}

// A skipped check is not a failed observation. Never overwrite a previous
// measurement on local contention or cancellation. A real 429 is recorded as
// an explicit rate-limited state without creating any cross-request cooldown.
func CheckProxyHealth(ctx context.Context, p *model.ProxyPoolProxy, automatic bool) error {
	if p == nil {
		return ErrProxyUnavailable
	}
	unlockProxy := lockProxyHealthCheck(p.Id)
	defer unlockProxy()
	if p.Id > 0 {
		// Another check (or an operator edit) may have committed while we
		// waited for the per-proxy lock. Use the current row so SaveProxyHealth's
		// optimistic check validates against the endpoint we actually test.
		if current, err := model.GetProxyPoolProxy(p.Id); err == nil && current != nil {
			p.URL = current.URL
			p.ProxyType = current.ProxyType
			p.Enabled = current.Enabled
			p.AutoDisabled = current.AutoDisabled
			p.LastTestedAt = current.LastTestedAt
			p.LastTestStatus = current.LastTestStatus
			p.LastTestError = current.LastTestError
			p.LatencyMs = current.LatencyMs
			p.EgressIP = current.EgressIP
			p.CountryCode = current.CountryCode
			p.CountryName = current.CountryName
			p.City = current.City
			p.ISP = current.ISP
		}
	}
	if err := acquireProxyHealthSlot(ctx, automatic); err != nil {
		return err
	}
	defer func() { <-proxyHealthSlot }()

	ip, latency, err := probeProxy(ctx, *p)
	previous := p.LastTestStatus
	wasEnabled := p.Enabled
	var limited *WebRateLimitError
	if errors.As(err, &limited) {
		if ip != "" && ip != p.EgressIP {
			p.CountryCode, p.CountryName, p.City, p.ISP = "", "", "", ""
		}
		if latency > 0 {
			p.LatencyMs = latency
		}
		if ip != "" {
			p.EgressIP = ip
		}
		p.LastTestStatus, p.LastTestError = "rate_limited", rateLimitStatusMessage("Proxy", limited)
		if saveErr := model.SaveProxyHealth(p, false); saveErr != nil {
			return saveErr
		}
		if previous != p.LastTestStatus {
			model.RecordProxyPoolEvent(0, -1, p.Id, "", "test_rate_limited", "Egress check: HTTP 429 rate limited")
		}
		return limited
	}
	if errors.Is(err, ErrWebRequestCapacity) {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if ip != "" {
		if channelID, deadline, probeErr := probeAssignedAnonymousChannels(ctx, *p); probeErr == nil && !deadline.IsZero() {
			recordProxyDeadline(p.URL, channelID, deadline)
			lim := &WebRateLimitError{Seconds: webRateLimit(deadline, time.Now()).Seconds, observedDeadline: deadline}
			if ip != p.EgressIP {
				p.CountryCode, p.CountryName, p.City, p.ISP = "", "", "", ""
			}
			p.EgressIP, p.LatencyMs = ip, latency
			p.LastTestStatus = "rate_limited"
			p.LastTestError = fmt.Sprintf("Anonymous channel #%d probe returned HTTP 429 (retry after %ds)", channelID, lim.Seconds)
			if saveErr := model.SaveProxyHealth(p, false); saveErr != nil {
				return saveErr
			}
			if previous != p.LastTestStatus {
				model.RecordProxyPoolEvent(0, -1, p.Id, "", "test_rate_limited", fmt.Sprintf("Anonymous channel #%d probe returned HTTP 429", channelID))
			}
			return lim
		}
	}
	if ip != p.EgressIP {
		p.CountryCode, p.CountryName, p.City, p.ISP = "", "", "", ""
	}
	p.EgressIP, p.LatencyMs = ip, latency
	p.LastTestStatus, p.LastTestError = "ok", ""
	if err != nil {
		p.EgressIP, p.LatencyMs = "", 0
		p.LastTestStatus, p.LastTestError = "fail", proxyProbeFailureMessage(err)
	}
	_, _, disable := proxyPoolSettings()
	if err := model.SaveProxyHealth(p, automatic && disable); err != nil {
		return err
	}
	if previous != p.LastTestStatus {
		model.RecordProxyPoolEvent(0, -1, p.Id, "", "test_"+p.LastTestStatus, "Egress check: "+p.LastTestStatus)
	}
	if wasEnabled != p.Enabled {
		event := "auto_disabled"
		if p.Enabled {
			event = "auto_enabled"
		}
		model.RecordProxyPoolEvent(0, -1, p.Id, "", event, event)
	}
	return nil
}

// anonymousModelsProbeURL returns the lightweight models endpoint of an
// anonymous channel lane. A 429 there proves the exit's anonymous quota is
// exhausted for that lane without spending a chat completion.
func anonymousModelsProbeURL(ch model.Channel) string {
	switch ch.Type {
	case constant.ChannelTypeOpenCode:
		if base := strings.TrimRight(strings.TrimSpace(ch.GetBaseURL()), "/"); base != "" && !strings.Contains(base, "localhost") {
			return base + "/models"
		}
		return "https://opencode.ai/zen/v1/models"
	case constant.ChannelTypeKiloCodeAnon:
		return "https://ai-gateway.kilo.ai/api/v1/models"
	case constant.ChannelTypeOHVCloudAnon:
		base := strings.TrimRight(strings.TrimSpace(ch.GetBaseURL()), "/")
		for strings.HasSuffix(strings.ToLower(base), "/v1") {
			base = strings.TrimRight(base[:len(base)-3], "/")
		}
		if base == "" {
			return ""
		}
		return base + "/v1/models"
	}
	return ""
}

// probeChannelsFor429 sends a models request through the already configured
// client to every anonymous channel. It returns the channel id and cooldown
// deadline when the real target answers 429.
func probeChannelsFor429(ctx context.Context, client *http.Client, workerEndpoint string, worker bool, channels []model.Channel) (int, time.Time) {
	for _, ch := range channels {
		target := anonymousModelsProbeURL(ch)
		if target == "" {
			continue
		}
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		endpoint := target
		if worker {
			endpoint = workerEndpoint
		}
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
		if reqErr != nil {
			cancel()
			continue
		}
		req.Header.Set("Accept", "application/json")
		if worker {
			req.Header.Set("X-Target-URL", target)
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			cancel()
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			deadline := FetchRetryDeadline(resp.Header.Get("Retry-After"), time.Now())
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
			_ = resp.Body.Close()
			cancel()
			return ch.Id, deadline
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		_ = resp.Body.Close()
		cancel()
	}
	return 0, time.Time{}
}

// probeAssignedAnonymousChannels sends a models request through the proxy to
// every anonymous channel bound to it. It returns the channel id and cooldown
// deadline when the real target answers 429.
func probeAssignedAnonymousChannels(ctx context.Context, p model.ProxyPoolProxy) (int, time.Time, error) {
	channels, err := model.AnonymousChannelsForProxy(p.Id)
	if err != nil || len(channels) == 0 {
		return 0, time.Time{}, err
	}
	transport := newRelayHTTPTransport()
	transport.Proxy = nil
	transport.TLSClientConfig = nil
	defer transport.CloseIdleConnections()
	worker := isWorker(p.URL, p.ProxyType)
	workerEndpoint := ""
	if worker {
		workerEndpoint = strings.TrimSpace(p.URL)
		if !strings.Contains(workerEndpoint, "://") {
			workerEndpoint = "https://" + workerEndpoint
		}
	} else {
		u, parseErr := common.ParseProxyURLStrict(p.URL)
		if parseErr != nil || u == nil || configureProxyTransport(transport, u) != nil {
			return 0, time.Time{}, nil
		}
	}
	client := &http.Client{Transport: transport}
	channelID, deadline := probeChannelsFor429(ctx, client, workerEndpoint, worker, channels)
	return channelID, deadline, nil
}

func probeChannelsByIDs429(ctx context.Context, proxyURL string, ids []int) (int, time.Time) {
	if len(ids) == 0 || model.DB == nil {
		return 0, time.Time{}
	}
	channelPtrs, err := model.GetChannelsByIds(ids)
	if err != nil || len(channelPtrs) == 0 {
		return 0, time.Time{}
	}
	channels := make([]model.Channel, 0, len(channelPtrs))
	for _, ch := range channelPtrs {
		if ch == nil || ch.Status != common.ChannelStatusEnabled {
			continue
		}
		if ch.Type != constant.ChannelTypeOpenCode && ch.Type != constant.ChannelTypeKiloCodeAnon && ch.Type != constant.ChannelTypeOHVCloudAnon {
			continue
		}
		channels = append(channels, *ch)
	}
	if len(channels) == 0 {
		return 0, time.Time{}
	}
	client, err := newTunnelProbeClient(proxyURL)
	if err != nil {
		return 0, time.Time{}
	}
	defer client.CloseIdleConnections()
	return probeChannelsFor429(ctx, client, "", false, channels)
}

func unifiedChannelIDs() []int {
	ids := make([]int, 0)
	seen := map[int]bool{}
	add := func(id int) {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	psiphonMu.Lock()
	for id, inst := range psiphonInstances {
		if inst != nil && inst.status == "connected" {
			add(id)
		}
	}
	psiphonMu.Unlock()
	warpMu.Lock()
	for id, inst := range warpInstances {
		if inst != nil && inst.status == "connected" {
			add(id)
		}
	}
	warpMu.Unlock()
	defaultVPNGateManager.mu.Lock()
	for id := range defaultVPNGateManager.activeChannels {
		add(id)
	}
	defaultVPNGateManager.mu.Unlock()
	return ids
}

func probeUnifiedChannels429(ctx context.Context, proxyURL string) (int, time.Time) {
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return probeChannelsByIDs429(probeCtx, proxyURL, unifiedChannelIDs())
}

func checkDueProxies(ctx context.Context, now time.Time) error {
	enabled, interval, _ := proxyPoolSettings()
	if !enabled {
		return nil
	}
	var afterTestedAt int64
	afterID := 0
	for {
		proxies, err := model.ProxyAutoTestBatch(ctx, now.Add(-interval).Unix(), afterTestedAt, afterID)
		if err != nil || len(proxies) == 0 {
			return err
		}
		afterTestedAt, afterID = proxies[len(proxies)-1].LastTestedAt, proxies[len(proxies)-1].Id
		if err := runProxyHealthBatch(ctx, proxies); err != nil {
			return err
		}
	}
}

// runProxyHealthBatch checks one due page in parallel. Capacity/busy skips do
// not cancel other workers; a real observed 429 is recorded on that proxy and
// the sweep continues because there is no cross-request cooldown to enforce.
func runProxyHealthBatch(ctx context.Context, proxies []model.ProxyPoolProxy) error {
	batchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	workers := min(proxyHealthConcurrency, len(proxies))
	jobs := make(chan int)
	var (
		wg       sync.WaitGroup
		firstErr error
		errOnce  sync.Once
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if batchCtx.Err() != nil {
					return
				}
				p := &proxies[idx]
				if on, _, _ := proxyPoolSettings(); !on {
					return
				}
				if err := CheckProxyHealth(batchCtx, p, true); err != nil {
					if errors.Is(err, ErrProxyBusy) {
						continue
					}
					var limited *WebRateLimitError
					if errors.As(err, &limited) {
						continue
					}
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
			}
		}()
	}
feed:
	for idx := range proxies {
		select {
		case <-batchCtx.Done():
			break feed
		case jobs <- idx:
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return nil
}

func StartProxyPoolAutoTester() {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for now := range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
			err := checkDueProxies(ctx, now)
			cancel()
			var limited *WebRateLimitError
			if err != nil && !errors.As(err, &limited) && !errors.Is(err, ErrProxyBusy) && !errors.Is(err, context.DeadlineExceeded) {
				common.SysError("proxy health check interrupted")
			}
		}
	}()
}
