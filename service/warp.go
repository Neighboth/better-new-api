package service

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/SlasshyOverhere/warp-sdk/warp"
)

// WarpRuntimeStatus is the live status of the official Cloudflare MASQUE
// proxy. The privileged client runs in a separate, proxy-only container.
type WarpRuntimeStatus struct {
	Enabled   bool   `json:"enabled"`
	Status    string `json:"status"` // stopped | starting | connected | rotating | error
	ProxyURL  string `json:"proxy_url"`
	EgressIP  string `json:"egress_ip"`
	LastError string `json:"last_error"`
}

type warpTunnelInstance struct {
	channelID  int
	client     warpRuntimeClient
	cancel     context.CancelFunc
	proxyURL   string
	status     string
	egressIP   string
	lastError  string
	startedAt  time.Time
	retryAfter time.Time
}

type warpRuntimeClient interface {
	Start(context.Context) error
	Stop() error
	SOCKSAddr() netip.AddrPort
	Rotate(context.Context) (netip.Addr, netip.Addr, error)
}

var newWarpRuntimeClient = func(config warp.Config) (warpRuntimeClient, error) {
	return newOfficialWarpClient(config.OnReady)
}

var (
	warpMu        sync.Mutex
	warpInstances = map[int]*warpTunnelInstance{}
	warpDirCache  sync.Map // map[int]string
)

const (
	warpStartupProbeTimeout = 30 * time.Second
	// The SDK may spend 30s registering and 8s on each of six endpoint
	// handshakes. Leave room for DNS without cutting off the later endpoints.
	warpReadyTimeout       = 2 * time.Minute
	warpRetryDelay         = 5 * time.Second
	warpRecoveryInterval   = 5 * time.Minute
	warpStartupAttempts    = 3
	warpEgressProbeTimeout = 10 * time.Second
	warpRotateTimeout      = 25 * time.Second
	warpTraceURL           = "https://www.cloudflare.com/cdn-cgi/trace"
)

var warpEndpoints = []string{
	"162.159.192.1:2408",
	"162.159.192.1:500",
	"162.159.192.1:1701",
	"162.159.192.1:4500",
	"162.159.193.1:2408",
	"engage.cloudflareclient.com:2408",
}

// warpEgressProbeTargets is a test seam for the WARP egress oracle list.
var warpEgressProbeTargets = tunnelEgressProbeTargets

// probeWarpEgressIP probes the WARP SOCKS endpoint with multiple egress
// oracles (ipify JSON, then Cloudflare trace) through the shared tunnel probe
// infrastructure. Probes bypass cross-request provider cooldown state and
// never create a proxy cooldown, so a previous 429 cannot permanently fail
// every later startup attempt.
func probeWarpEgressIP(ctx context.Context, channelID int, proxyURL string) string {
	ctx, cancel := context.WithTimeout(ctx, warpEgressProbeTimeout)
	defer cancel()
	ip, _, limited, err := probeTunnelEgressTargets(ctx, proxyURL, warpEgressProbeTargets)
	if limited != nil && !limited.observedDeadline.IsZero() {
		recordProxyDeadline(proxyURL, channelID, limited.observedDeadline)
	}
	if err != nil {
		return ""
	}
	return ip
}

// warpChannelDataDir keeps the device identity in a private per-channel
// directory (0700) with a writable temp fallback, matching the Psiphon runtime
// directory policy.
func warpChannelDataDir(channelID int) string {
	if cached, ok := warpDirCache.Load(channelID); ok {
		return cached.(string)
	}
	candidates := make([]string, 0, 2)
	if dir, err := filepath.Abs(filepath.Join("uploads", "warp", fmt.Sprintf("channel_%d", channelID))); err == nil {
		candidates = append(candidates, dir)
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "new-api-warp", fmt.Sprintf("channel_%d", channelID)))
	for _, dir := range candidates {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		probe := filepath.Join(dir, ".write-probe")
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			continue
		}
		_ = os.Remove(probe)
		warpDirCache.Store(channelID, dir)
		return dir
	}
	fallback := candidates[len(candidates)-1]
	warpDirCache.Store(channelID, fallback)
	return fallback
}

// warmWarpForChannel starts WARP in the background for an anonymous channel.
// Consumer WARP needs no Cloudflare account or team login: the SDK registers an
// ephemeral free device identity from code and runs entirely in userspace.
func warmWarpForChannel(channelID int) {
	if channelID <= 0 {
		return
	}
	warpMu.Lock()
	if current, exists := warpInstances[channelID]; exists {
		// A finished error instance may be retried; a live starting/connected
		// or rotating instance must not be duplicated.
		if current != nil && (current.status != "error" || time.Now().Before(current.retryAfter)) {
			warpMu.Unlock()
			return
		}
		delete(warpInstances, channelID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	inst := &warpTunnelInstance{
		channelID: channelID,
		cancel:    cancel,
		status:    "starting",
		startedAt: time.Now(),
	}
	warpInstances[channelID] = inst
	warpMu.Unlock()
	go runWarpInstance(ctx, inst)
}

func setWarpState(inst *warpTunnelInstance, fn func(*warpTunnelInstance)) bool {
	warpMu.Lock()
	defer warpMu.Unlock()
	if warpInstances[inst.channelID] != inst {
		return false
	}
	fn(inst)
	return true
}

func runWarpInstance(ctx context.Context, inst *warpTunnelInstance) {
	dataDir := warpChannelDataDir(inst.channelID)
	var lastErr error
	for attempt := 0; attempt < warpStartupAttempts; attempt++ {
		if ctx.Err() != nil {
			return
		}
		if attempt > 0 {
			setWarpState(inst, func(w *warpTunnelInstance) {
				w.status = "starting"
				w.client = nil
				w.proxyURL = ""
			})
			select {
			case <-time.After(warpRetryDelay):
			case <-ctx.Done():
				return
			}
		}
		lastErr = runWarpSession(ctx, inst, dataDir)
		if ctx.Err() != nil {
			return
		}
		if lastErr == nil {
			lastErr = errors.New("WARP tunnel stopped unexpectedly")
		}
		setWarpState(inst, func(w *warpTunnelInstance) {
			w.status = "starting"
			w.lastError = lastErr.Error()
			w.client = nil
			w.proxyURL = ""
		})
	}
	setWarpState(inst, func(w *warpTunnelInstance) {
		w.status = "error"
		w.retryAfter = time.Now().Add(warpRecoveryInterval)
	})
}

// runWarpSession brings up one WARP client, waits for the SDK OnReady signal
// before probing the fresh SOCKS endpoint, and then verifies egress. Waiting
// for OnReady removes the startup race where probes hit the SOCKS listener
// before the tunnel handshake completed and wasted the entire startup budget.
func runWarpSession(ctx context.Context, inst *warpTunnelInstance, dataDir string) error {
	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()
	readyCh := make(chan struct{})
	var readyOnce sync.Once
	signalReady := func() { readyOnce.Do(func() { close(readyCh) }) }
	client, err := newWarpRuntimeClient(warp.Config{
		DataDir:   dataDir,
		Endpoints: configuredWarpEndpoints(),
		OnReady:   signalReady,
	})
	if err != nil {
		return errors.New("WARP client could not start: " + err.Error())
	}
	proxyURL := "socks5://" + client.SOCKSAddr().String()
	warpMu.Lock()
	if warpInstances[inst.channelID] != inst {
		warpMu.Unlock()
		_ = client.Stop()
		return errors.New("WARP tunnel was stopped during bring-up")
	}
	inst.client = client
	inst.proxyURL = proxyURL
	warpMu.Unlock()
	startDone := make(chan struct{})
	var startErr error
	go func() {
		startErr = client.Start(sessionCtx)
		close(startDone)
	}()
	defer func() {
		// Stop alone does not cancel an SDK Start still inside bringUp. Cancel
		// and drain it before Stop's once-only cleanup or a replacement session.
		cancelSession()
		<-startDone
		_ = client.Stop()
		setWarpState(inst, func(w *warpTunnelInstance) {
			if w.client == client {
				w.client = nil
				w.proxyURL = ""
			}
		})
	}()

	readyTimer := time.NewTimer(warpReadyTimeout)
	defer readyTimer.Stop()
	select {
	case <-readyCh:
	case <-startDone:
		if startErr == nil {
			startErr = errors.New("WARP tunnel stopped unexpectedly")
		}
		return errors.New("WARP tunnel failed: " + startErr.Error())
	case <-readyTimer.C:
		return errors.New("WARP tunnel bring-up timed out")
	case <-ctx.Done():
		return ctx.Err()
	}

	deadline := time.Now().Add(warpStartupProbeTimeout)
	egress := ""
	for time.Now().Before(deadline) {
		select {
		case <-startDone:
			if startErr == nil {
				startErr = errors.New("WARP tunnel stopped unexpectedly")
			}
			return errors.New("WARP tunnel failed: " + startErr.Error())
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if ip := probeWarpEgressIP(sessionCtx, inst.channelID, proxyURL); ip != "" {
			egress = ip
			break
		}
		select {
		case <-time.After(750 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if egress == "" {
		return errors.New("WARP tunnel did not pass the egress probe")
	}
	lastErr := ""
	probeCtx, probeCancel := context.WithTimeout(ctx, 8*time.Second)
	if channelID, egressDeadline := probeUnifiedChannels429(probeCtx, proxyURL); channelID > 0 && !egressDeadline.IsZero() {
		recordProxyDeadline(proxyURL, channelID, egressDeadline)
		lastErr = "Anonymous channel #" + strconv.Itoa(channelID) + " probe returned HTTP 429"
	}
	probeCancel()
	setWarpState(inst, func(w *warpTunnelInstance) {
		w.status = "connected"
		w.egressIP = egress
		w.lastError = lastErr
	})

	// Start blocks until the context ends or the tunnel dies. Keep the status
	// honest if it exits while the channel still expects WARP.
	select {
	case <-startDone:
	case <-ctx.Done():
		return ctx.Err()
	}
	if ctx.Err() != nil {
		return nil
	}
	if startErr == nil {
		startErr = errors.New("WARP tunnel stopped unexpectedly")
	}
	return errors.New("WARP tunnel failed: " + startErr.Error())
}

// GetWarpStatus returns the live WARP status for one channel.
func GetWarpStatus(channelID int) WarpRuntimeStatus {
	warpMu.Lock()
	defer warpMu.Unlock()
	inst := warpInstances[channelID]
	if inst == nil {
		return WarpRuntimeStatus{Status: "stopped"}
	}
	status := WarpRuntimeStatus{
		Enabled:   true,
		Status:    inst.status,
		ProxyURL:  inst.proxyURL,
		EgressIP:  inst.egressIP,
		LastError: inst.lastError,
	}
	if status.Status != "connected" {
		status.EgressIP = ""
	}
	return status
}

// GetWarpProxyURL returns the loopback SOCKS5 URL when WARP is connected.
func GetWarpProxyURL(channelID int) (string, bool) {
	warpMu.Lock()
	defer warpMu.Unlock()
	inst := warpInstances[channelID]
	if inst == nil || inst.status != "connected" || inst.proxyURL == "" {
		return "", false
	}
	return inst.proxyURL, true
}

// StopWarpForChannel cancels and closes the channel's WARP tunnel.
func StopWarpForChannel(channelID int) {
	warpMu.Lock()
	inst := warpInstances[channelID]
	delete(warpInstances, channelID)
	warpMu.Unlock()
	if inst == nil {
		return
	}
	if inst.cancel != nil {
		inst.cancel()
	}
	// The session owner cancels, drains Start and closes the SDK client in
	// that order. Calling Stop here can race its in-progress bringUp.
}

// RotateWarpForChannel moves the WARP tunnel to a new handshake-verified
// ingress and observes the resulting egress IP. Returns false when WARP is not
// connected or no distinct exit could be observed.
func RotateWarpForChannel(channelID int) (string, error) {
	warpMu.Lock()
	inst := warpInstances[channelID]
	if inst == nil || inst.status != "connected" || inst.client == nil || inst.proxyURL == "" {
		warpMu.Unlock()
		return "", errors.New("WARP tunnel is not connected")
	}
	inst.status = "rotating"
	client, proxyURL := inst.client, inst.proxyURL
	warpMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), warpRotateTimeout)
	defer cancel()
	if _, _, err := client.Rotate(ctx); err != nil {
		setWarpState(inst, func(w *warpTunnelInstance) {
			w.status = "connected"
			w.lastError = "WARP rotation failed: " + err.Error()
		})
		return "", err
	}
	egress := probeWarpEgressIP(ctx, channelID, proxyURL)
	if egress == "" {
		setWarpState(inst, func(w *warpTunnelInstance) {
			w.status = "connected"
			w.lastError = "WARP rotated but the egress probe failed"
		})
		return "", errors.New("WARP rotated but the egress probe failed")
	}
	if !setWarpState(inst, func(w *warpTunnelInstance) {
		w.status = "connected"
		w.egressIP = egress
		w.lastError = ""
	}) {
		return "", errors.New("WARP tunnel was stopped during rotation")
	}
	common.SysLog("warp: rotated channel " + strconv.Itoa(channelID) + " egress to " + egress)
	return proxyURL, nil
}

// HandleUnifiedRateLimit rotates the managed tunnel that answered with a 429.
// It returns true when the same loopback proxy URL became usable again after an
// in-place WARP rotation, so the caller should not exclude it.
func HandleUnifiedRateLimit(channelID int, failedProxy string) bool {
	failedProxy = strings.TrimSpace(failedProxy)
	if failedProxy == "" {
		return false
	}
	warpMu.Lock()
	warpProxy := ""
	if inst := warpInstances[channelID]; inst != nil && inst.status == "connected" {
		warpProxy = inst.proxyURL
	}
	warpMu.Unlock()
	if warpProxy != "" && warpProxy == failedProxy {
		if _, err := RotateWarpForChannel(channelID); err == nil {
			return true
		}
		return false
	}
	if strings.HasPrefix(failedProxy, "vpngate://") {
		ReportVPNGateTunnelFailure(failedProxy, "upstream 429")
		return false
	}
	_, _ = RotatePsiphonForChannel(channelID, failedProxy)
	return false
}

// Operators may provide endpoints reachable from their network. An empty
// setting retains the built-in list. WARP still requires a verified handshake.
func configuredWarpEndpoints() []string {
	value := strings.TrimSpace(os.Getenv("WARP_ENDPOINTS"))
	if value == "" {
		return append([]string(nil), warpEndpoints...)
	}
	endpoints := []string{}
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		if entry != "" {
			endpoints = append(endpoints, entry)
		}
	}
	return endpoints
}
