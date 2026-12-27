package service

import (
	"context"
	"errors"
	"io"
	"net"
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
// service. A 429 stops the sweep before any more endpoints are contacted.
// Capacity is bounded but parallel: a single serial slot checked roughly four
// proxies per minute, leaving most of the inventory staler than the hourly
// window. Eight workers keep the due queue moving while staying polite.
const proxyHealthConcurrency = 24

var proxyHealthSlot = make(chan struct{}, proxyHealthConcurrency)

const egressCheckURL = "https://api.ipify.org?format=json"

func probeProxy(ctx context.Context, p model.ProxyPoolProxy) (string, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	target, _ := url.Parse(egressCheckURL)
	endpoint := egressCheckURL
	transport := newRelayHTTPTransport()
	transport.Proxy = nil
	transport.TLSClientConfig = nil
	defer transport.CloseIdleConnections()
	worker := isWorker(p.URL, p.ProxyType)
	if worker {
		endpoint = strings.TrimSpace(p.URL)
		if !strings.Contains(endpoint, "://") {
			endpoint = "https://" + endpoint
		}
	} else {
		u, err := common.ParseProxyURLStrict(p.URL)
		if err != nil || u == nil || configureProxyTransport(transport, u) != nil {
			return "", 0, ErrProxyUnavailable
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", 0, ErrProxyUnavailable
	}
	if worker {
		req.Header.Set("X-Target-URL", egressCheckURL)
	}
	start := time.Now()
	resp, err := doProviderRequest(&http.Client{Transport: transport}, req, providerKey(target), false, false)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, ErrProxyUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	var result struct {
		IP string `json:"ip"`
	}
	if err != nil || len(data) > 4096 || common.Unmarshal(data, &result) != nil || net.ParseIP(result.IP) == nil {
		return "", 0, ErrProxyUnavailable
	}
	return result.IP, max(1, time.Since(start).Milliseconds()), nil
}

// A skipped check is not a failed observation. Never overwrite a previous
// measurement on local contention, cancellation or a provider cooldown.
func CheckProxyHealth(ctx context.Context, p *model.ProxyPoolProxy, automatic bool) error {
	select {
	case proxyHealthSlot <- struct{}{}:
		defer func() { <-proxyHealthSlot }()
	default:
		return ErrProxyBusy
	}
	if seconds := ProxyCooldownSeconds(p.URL); seconds > 0 {
		return &WebRateLimitError{Seconds: seconds}
	}
	ip, latency, err := probeProxy(ctx, *p)
	var limited *WebRateLimitError
	if errors.As(err, &limited) {
		if !limited.observedDeadline.IsZero() {
			recordProxyDeadline(p.URL, 0, limited.observedDeadline)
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
			return &WebRateLimitError{Seconds: webRateLimit(deadline, time.Now()).Seconds, observedDeadline: deadline}
		}
	}
	previous := p.LastTestStatus
	wasEnabled := p.Enabled
	if ip != p.EgressIP {
		p.CountryCode, p.CountryName, p.City, p.ISP = "", "", "", ""
	}
	p.EgressIP, p.LatencyMs = ip, latency
	p.LastTestStatus, p.LastTestError = "ok", ""
	if err != nil {
		p.LastTestStatus, p.LastTestError = "fail", "Egress check failed"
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
	if !worker {
		u, parseErr := common.ParseProxyURLStrict(p.URL)
		if parseErr != nil || u == nil || configureProxyTransport(transport, u) != nil {
			return 0, time.Time{}, nil
		}
	}
	client := &http.Client{Transport: transport}
	for _, ch := range channels {
		target := anonymousModelsProbeURL(ch)
		if target == "" {
			continue
		}
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		endpoint := target
		if worker {
			endpoint = strings.TrimSpace(p.URL)
			if !strings.Contains(endpoint, "://") {
				endpoint = "https://" + endpoint
			}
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
			return ch.Id, deadline, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		_ = resp.Body.Close()
		cancel()
	}
	return 0, time.Time{}, nil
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

// runProxyHealthBatch checks one due page in parallel. The first real error
// (for example a provider 429) cancels the other workers before they contact
// more endpoints, matching the serial sweep's stop-on-429 contract.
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
				if IsProxyRateLimited(p.URL) {
					continue
				}
				if on, _, _ := proxyPoolSettings(); !on {
					return
				}
				if err := CheckProxyHealth(batchCtx, p, true); err != nil {
					if errors.Is(err, ErrProxyBusy) {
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
