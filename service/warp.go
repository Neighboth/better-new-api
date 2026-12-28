package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/SlasshyOverhere/warp-sdk/warp"
)

// WarpRuntimeStatus is the live status of the managed Cloudflare WARP tunnel
// (userspace WireGuard + gVisor netstack, local loopback SOCKS5 proxy).
type WarpRuntimeStatus struct {
	Enabled   bool   `json:"enabled"`
	Status    string `json:"status"` // stopped | starting | connected | rotating | error
	ProxyURL  string `json:"proxy_url"`
	EgressIP  string `json:"egress_ip"`
	LastError string `json:"last_error"`
}

type warpTunnelInstance struct {
	channelID int
	client    *warp.Client
	cancel    context.CancelFunc
	proxyURL  string
	status    string
	egressIP  string
	lastError string
	startedAt time.Time
}

var (
	warpMu        sync.Mutex
	warpInstances = map[int]*warpTunnelInstance{}
	warpDirCache  sync.Map // map[int]string
)

const (
	warpStartupProbeTimeout = 30 * time.Second
	warpEgressProbeTimeout  = 8 * time.Second
	warpRotateTimeout       = 25 * time.Second
	warpTraceURL            = "https://www.cloudflare.com/cdn-cgi/trace"
)

// probeWarpEgressIP tries more than one egress oracle: ipify is sometimes
// blocked or slow from WARP exits even when the tunnel itself works, so a
// Cloudflare trace check acts as a fallback before reporting an error.
func probeWarpEgressIP(channelID int, proxyURL string) string {
	if ip := fetchPsiphonEgressIP(channelID, proxyURL, warpEgressProbeTimeout); ip != "" {
		return ip
	}
	ip, _ := fetchTunnelEgressProbe(channelID, proxyURL, warpEgressProbeTimeout, warpTraceURL)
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
	if _, exists := warpInstances[channelID]; exists {
		warpMu.Unlock()
		return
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
	// Try the public WARP ingress ports instead of one fixed endpoint. Some
	// networks block UDP 2408 (wireguard handshake timed out) while 500, 1701
	// or 4500 pass; the SDK walks the list until one establishes a tunnel.
	client, err := warp.NewClient(warp.Config{
		DataDir: dataDir,
		Endpoints: []string{
			"162.159.192.1:2408",
			"162.159.192.1:500",
			"162.159.192.1:1701",
			"162.159.192.1:4500",
			"162.159.193.1:2408",
			"engage.cloudflareclient.com:2408",
		},
	})
	if err != nil {
		setWarpState(inst, func(w *warpTunnelInstance) {
			w.status = "error"
			w.lastError = "WARP client could not start: " + err.Error()
		})
		return
	}
	proxyURL := "socks5://" + client.SOCKSAddr().String()
	warpMu.Lock()
	if warpInstances[inst.channelID] != inst {
		warpMu.Unlock()
		_ = client.Stop()
		return
	}
	inst.client = client
	inst.proxyURL = proxyURL
	warpMu.Unlock()

	startDone := make(chan error, 1)
	go func() { startDone <- client.Start(ctx) }()

	deadline := time.Now().Add(warpStartupProbeTimeout)
	egress := ""
	for time.Now().Before(deadline) {
		select {
		case startErr := <-startDone:
			if ctx.Err() == nil {
				setWarpState(inst, func(w *warpTunnelInstance) {
					w.status = "error"
					if startErr != nil {
						w.lastError = "WARP tunnel failed: " + startErr.Error()
					} else {
						w.lastError = "WARP tunnel stopped unexpectedly"
					}
				})
			}
			return
		case <-ctx.Done():
			return
		default:
		}
		if ip := probeWarpEgressIP(inst.channelID, proxyURL); ip != "" {
			egress = ip
			break
		}
		select {
		case <-time.After(750 * time.Millisecond):
		case <-ctx.Done():
			return
		}
	}
	if egress == "" {
		setWarpState(inst, func(w *warpTunnelInstance) {
			w.status = "error"
			w.lastError = "WARP tunnel did not pass the egress probe"
		})
		return
	}
	setWarpState(inst, func(w *warpTunnelInstance) {
		w.status = "connected"
		w.egressIP = egress
		w.lastError = ""
	})

	// Start blocks until the context ends or the tunnel dies. Keep the status
	// honest if it exits while the channel still expects WARP.
	startErr := <-startDone
	if ctx.Err() == nil {
		setWarpState(inst, func(w *warpTunnelInstance) {
			w.status = "error"
			if startErr != nil {
				w.lastError = "WARP tunnel failed: " + startErr.Error()
			} else {
				w.lastError = "WARP tunnel stopped unexpectedly"
			}
		})
	}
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
	if inst.client != nil {
		_ = inst.client.Stop()
	}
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
	egress := probeWarpEgressIP(channelID, proxyURL)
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
