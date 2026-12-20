package service

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// Serialize manual and scheduled inventory checks against their shared remote
// service. A 429 stops the sweep before any more endpoints are contacted.
var proxyHealthSlot = make(chan struct{}, 1)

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
	resp, err := doProviderRequest(&http.Client{Transport: transport}, req, providerKey(target), false)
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
		for i := range proxies {
			p := &proxies[i]
			afterTestedAt, afterID = p.LastTestedAt, p.Id
			if err := ctx.Err(); err != nil {
				return err
			}
			if IsProxyRateLimited(p.URL) {
				continue
			}
			if on, _, _ := proxyPoolSettings(); !on {
				return nil
			}
			if err := CheckProxyHealth(ctx, p, true); err != nil {
				return err
			}
		}
	}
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
