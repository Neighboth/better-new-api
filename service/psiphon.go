package service

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// PsiphonTunnelExit is one distinct egress IP observed by opening a fresh
// SOCKS connection through the local Psiphon proxy. The core balances new
// connections across its tunnel pool, so repeated probes reveal individual
// exits instead of repeating one pool-wide address.
type PsiphonTunnelExit struct {
	Index     int    `json:"index"`
	EgressIP  string `json:"egress_ip"`
	Region    string `json:"region,omitempty"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
}

// PsiphonRuntimeStatus captures the live tunnel status for an OpenCode channel.
type PsiphonRuntimeStatus struct {
	Enabled     bool                `json:"enabled"`
	Status      string              `json:"status"` // stopped | starting | connected | reconnecting | rotating | error | channel_disabled
	ProxyURL    string              `json:"proxy_url"`
	EgressIP    string              `json:"egress_ip"`
	Region      string              `json:"region"`
	LastError   string              `json:"last_error"`
	TunnelCount int                 `json:"tunnel_count"`
	Exits       []PsiphonTunnelExit `json:"exits,omitempty"`
	// TargetTunnels is the configured pool denominator shown next to the
	// observed TunnelCount (for example 24/24). It is never evidence that a
	// tunnel is connected; TunnelCount stays observed from core notices.
	TargetTunnels int `json:"target_tunnels,omitempty"`
}

var psiphonRotationRegions = []string{
	"", "US", "GB", "DE", "NL", "CA", "FR", "SG", "JP", "CH", "SE", "AT", "BE", "ES", "IT", "PL",
}

// psiphonTunnelPoolSize is a bounded core configuration value. The runtime
// status reports only the number observed from the core, never this cap.
const psiphonTunnelPoolSize = 24

type psiphonTunnelInstance struct {
	channelID        int
	cmd              *exec.Cmd
	cancel           context.CancelFunc
	socksPort        int
	regionIndex      int
	region           string
	status           string
	egressIP         string
	egressIPs        []string
	egressLatency    map[string]int64
	tunnelCount      int
	lastError        string
	rotatedAt        time.Time
	lastProbeAt      time.Time
	exitProbeRunning bool
	recoveryQueued   bool
	processExited    bool
	connectedCh      chan struct{}
	onceReady        sync.Once
}

var (
	psiphonMu        sync.Mutex
	psiphonInstances = map[int]*psiphonTunnelInstance{}
	psiphonRotateMu  sync.Map // map[int]*sync.Mutex
)

func lockPsiphonChannelRotate(channelID int) func() {
	val, _ := psiphonRotateMu.LoadOrStore(channelID, &sync.Mutex{})
	mu := val.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

var psiphonDirCache sync.Map // map[int]string

// psiphonChannelDataDir returns a directory the current process can actually
// write to. The image runs as UID 10001 while older deployments created
// /data/psiphon/channel_* as root with 0700, which produced
// "open /data/psiphon/channel_177/psiphon.config: permission denied".
// Runtime config is disposable, so fall back to a private temp directory when
// the persistent path is not writable instead of failing the tunnel.
func psiphonChannelDataDir(channelID int) string {
	if cached, ok := psiphonDirCache.Load(channelID); ok {
		return cached.(string)
	}
	candidates := make([]string, 0, 2)
	if dir, err := filepath.Abs(filepath.Join("psiphon", fmt.Sprintf("channel_%d", channelID))); err == nil {
		candidates = append(candidates, dir)
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "new-api-psiphon", fmt.Sprintf("channel_%d", channelID)))
	for _, dir := range candidates {
		if ensurePsiphonDirWritable(dir) {
			psiphonDirCache.Store(channelID, dir)
			return dir
		}
	}
	// Last resort: the caller will surface the write error, but return a path
	// rather than an empty string so the status stays actionable.
	fallback := candidates[len(candidates)-1]
	psiphonDirCache.Store(channelID, fallback)
	return fallback
}

func ensurePsiphonDirWritable(dir string) bool {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	probe := filepath.Join(dir, ".write-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return false
	}
	_ = os.Remove(probe)
	cfg := filepath.Join(dir, "psiphon.config")
	if _, err := os.Stat(cfg); err == nil {
		f, openErr := os.OpenFile(cfg, os.O_WRONLY|os.O_APPEND, 0o600)
		if openErr != nil {
			return false
		}
		_ = f.Close()
	}
	return true
}

func allocateLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	addr := ln.Addr().(*net.TCPAddr)
	port := addr.Port
	_ = ln.Close()
	return port, nil
}

// These identifiers come from the public Psiphon client configuration. The
// previous FFFFFFFF placeholders and the "test" network ID were rejected by
// the Psiphon network, so the tunnel never left the "starting" state.
const (
	defaultPsiphonPropagationChannelID   = "92AACC5BABE0944C"
	defaultPsiphonSponsorID              = "1BC527D3D09985CF"
	defaultPsiphonNetworkID              = "949F2E962ED7A9165B81E977A3B4758B"
	defaultPsiphonRemoteServerListPubKey = "MIICIDANBgkqhkiG9w0BAQEFAAOCAg0AMIICCAKCAgEAt7Ls+/39r+T6zNW7GiVpJfzq/xvL9SBH5rIFnk0RXYEYavax3WS6HOD35eTAqn8AniOwiH+DOkvgSKF2caqk/y1dfq47Pdymtwzp9ikpB1C5OfAysXzBiwVJlCdajBKvBZDerV1cMvRzCKvKwRmvDmHgphQQ7WfXIGbRbmmk6opMBh3roE42KcotLFtqp0RRwLtcBRNtCdsrVsjiI1Lqz/lH+T61sGjSjQ3CHMuZYSQJZo/KrvzgQXpkaCTdbObxHqb6/+i1qaVOfEsvjoiyzTxJADvSytVtcTjijhPEV6XskJVHE1Zgl+7rATr/pDQkw6DPCNBS1+Y6fy7GstZALQXwEDN/qhQI9kWkHijT8ns+i1vGg00Mk/6J75arLhqcodWsdeG/M/moWgqQAnlZAGVtJI1OgeF5fsPpXu4kctOfuZlGjVZXQNW34aOzm8r8S0eVZitPlbhcPiR4gT/aSMz/wd8lZlzZYsje/Jr8u/YtlwjjreZrGRmG8KMOzukV3lLmMppXFMvl4bxv6YFEmIuTsOhbLTwFgh7KYNjodLj/LsqRVfwz31PgWQFTEPICV7GCvgVlPRxnofqKSjgTWI4mxDhBpVcATvaoBl1L/6WLbFvBsoAUBItWwctO2xalKxF5szhGm8lccoc5MZr8kfE0uxMgsxz4er68iCID+rsCAQM="
	defaultPsiphonServerEntryPubKey      = "sHuUVTWaRyh5pZwy4UguSgkwmBe0EHtJJkoF5WrxmvA="
)

var defaultPsiphonServerListURLs = []string{
	"https://s3.amazonaws.com/psiphon/web/mjr4-p23r-puwl/server_list_compressed",
	"https://www.systemsafariuniversitydebt.com/web/mjr4-p23r-puwl/server_list_compressed",
	"https://www.xydiamonddbexperts.com/web/mjr4-p23r-puwl/server_list_compressed",
	"https://www.blogsfmcancercitizen.com/web/mjr4-p23r-puwl/server_list_compressed",
}

var defaultPsiphonObfuscatedListURLs = []string{
	"https://s3.amazonaws.com/psiphon/web/mjr4-p23r-puwl/osl",
	"https://www.systemsafariuniversitydebt.com/web/mjr4-p23r-puwl/osl",
	"https://www.xydiamonddbexperts.com/web/mjr4-p23r-puwl/osl",
	"https://www.blogsfmcancercitizen.com/web/mjr4-p23r-puwl/osl",
}

// psiphonURLEntries encodes URLs the way psiphon-tunnel-core expects: base64
// payloads with the primary attempted first and mirrors only after failures.
func psiphonURLEntries(urls []string) []map[string]any {
	entries := make([]map[string]any, 0, len(urls))
	for i, u := range urls {
		entry := map[string]any{
			"OnlyAfterAttempts": 0,
			"SkipVerify":        false,
			"URL":               base64.StdEncoding.EncodeToString([]byte(u)),
		}
		if i > 0 {
			entry["OnlyAfterAttempts"] = 2
		}
		entries = append(entries, entry)
	}
	return entries
}

func writePsiphonConfig(dir string, socksPort int, region string) (string, error) {
	absDir, err := filepath.Abs(dir)
	if err == nil {
		dir = absDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	cfgPath := filepath.Join(dir, "psiphon.config")

	// Allow operators to supply a custom psiphon.config template via env.
	cfgMap := map[string]any{}
	if customPath := strings.TrimSpace(os.Getenv("PSIPHON_CONFIG_PATH")); customPath != "" {
		if raw, err := os.ReadFile(customPath); err == nil {
			_ = common.Unmarshal(raw, &cfgMap)
		}
	}

	if _, ok := cfgMap["PropagationChannelId"]; !ok {
		propID := strings.TrimSpace(os.Getenv("PSIPHON_PROPAGATION_CHANNEL_ID"))
		if propID == "" {
			propID = defaultPsiphonPropagationChannelID
		}
		cfgMap["PropagationChannelId"] = propID
	}
	if _, ok := cfgMap["SponsorId"]; !ok {
		sponsorID := strings.TrimSpace(os.Getenv("PSIPHON_SPONSOR_ID"))
		if sponsorID == "" {
			sponsorID = defaultPsiphonSponsorID
		}
		cfgMap["SponsorId"] = sponsorID
	}
	if _, ok := cfgMap["RemoteServerListURLs"]; !ok {
		cfgMap["RemoteServerListURLs"] = psiphonURLEntries(defaultPsiphonServerListURLs)
	}
	if _, ok := cfgMap["ObfuscatedServerListRootURLs"]; !ok {
		cfgMap["ObfuscatedServerListRootURLs"] = psiphonURLEntries(defaultPsiphonObfuscatedListURLs)
	}
	// The singular legacy keys confuse newer cores when both forms exist.
	delete(cfgMap, "RemoteServerListUrl")
	delete(cfgMap, "RemoteServerListDownloadFilename")
	if _, ok := cfgMap["RemoteServerListSignaturePublicKey"]; !ok {
		cfgMap["RemoteServerListSignaturePublicKey"] = defaultPsiphonRemoteServerListPubKey
	}
	if _, ok := cfgMap["ServerEntrySignaturePublicKey"]; !ok {
		cfgMap["ServerEntrySignaturePublicKey"] = defaultPsiphonServerEntryPubKey
	}
	if _, ok := cfgMap["NetworkID"]; !ok {
		cfgMap["NetworkID"] = defaultPsiphonNetworkID
	}

	cfgMap["LocalSocksProxyPort"] = socksPort
	// ListenInterface in psiphon-tunnel-core expects an OS network interface name
	// (not an IP address); omitting it safely binds 127.0.0.1 loopback on all OSes.
	delete(cfgMap, "ListenInterface")
	cfgMap["DisableLocalHTTPProxy"] = true
	cfgMap["DataRootDirectory"] = dir
	// A single psiphon-tunnel-core process can hold several tunnels at once and
	// balance SOCKS connections across them, so concurrent requests leave from
	// different egress IPs. The pool is fixed at 24 exits.
	cfgMap["TunnelPoolSize"] = psiphonTunnelPoolSize
	cfgMap["EstablishTunnelTimeoutSeconds"] = 60
	cfgMap["UseIndistinguishableTLS"] = true
	if region != "" {
		cfgMap["EgressRegion"] = region
	} else {
		delete(cfgMap, "EgressRegion")
	}

	encoded, err := common.Marshal(cfgMap)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(cfgPath, encoded, 0o600); err != nil {
		return "", err
	}
	return cfgPath, nil
}

func startPsiphonInstanceLocked(channelID int, regionIdx int, binPath string) (*psiphonTunnelInstance, error) {
	port, err := allocateLocalPort()
	if err != nil {
		_ = model.SetChannelPsiphon(channelID, true, "", "error", "", err.Error())
		return nil, err
	}
	region := psiphonRotationRegions[regionIdx%len(psiphonRotationRegions)]
	dataDir := psiphonChannelDataDir(channelID)
	cfgPath, err := writePsiphonConfig(dataDir, port, region)
	if err != nil {
		_ = model.SetChannelPsiphon(channelID, true, region, "error", "", err.Error())
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binPath, "-config", cfgPath, "-dataRootDirectory", dataDir)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}

	inst := &psiphonTunnelInstance{
		channelID:   channelID,
		cmd:         cmd,
		cancel:      cancel,
		socksPort:   port,
		regionIndex: regionIdx,
		region:      region,
		status:      "starting",
		connectedCh: make(chan struct{}),
	}

	if err := cmd.Start(); err != nil {
		cancel()
		_ = model.SetChannelPsiphon(channelID, true, region, "error", "", err.Error())
		return nil, fmt.Errorf("failed to start psiphon-tunnel-core: %w", err)
	}

	_ = model.SetChannelPsiphon(channelID, true, region, "starting", "", "")
	psiphonInstances[channelID] = inst

	readNotices := func(r io.Reader) {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 16*1024), 512*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var notice struct {
				NoticeType string         `json:"noticeType"`
				Data       map[string]any `json:"data"`
			}
			if common.UnmarshalJsonStr(line, &notice) != nil {
				psiphonMu.Lock()
				if psiphonInstances[channelID] == inst && !inst.processExited && inst.status != "connected" && inst.lastError == "" {
					inst.lastError = truncatePsiphonErr(line)
				}
				psiphonMu.Unlock()
				continue
			}
			inst.handleNotice(notice.NoticeType, notice.Data)
		}
	}

	go readNotices(stderr)
	go readNotices(stdout)
	go func() {
		inst.handleProcessExit(ctx, cmd.Wait())
	}()

	return inst, nil
}

func (inst *psiphonTunnelInstance) handleProcessExit(ctx context.Context, waitErr error) {
	psiphonMu.Lock()
	inst.processExited = true
	shouldRecover := psiphonInstances[inst.channelID] == inst && ctx.Err() == nil
	if shouldRecover {
		inst.status = "error"
		inst.tunnelCount = 0
		inst.egressIP = ""
		inst.egressIPs = nil
		inst.egressLatency = nil
		if waitErr != nil && inst.lastError == "" {
			inst.lastError = truncatePsiphonErr(waitErr.Error())
		}
		_ = model.SetChannelPsiphon(inst.channelID, true, inst.region, inst.status, inst.egressIP, inst.lastError)
	}
	psiphonMu.Unlock()
	inst.onceReady.Do(func() { close(inst.connectedCh) })
	if shouldRecover {
		schedulePsiphonAutoRecovery(inst.channelID, inst)
	}
}

// handleNotice serializes core telemetry with stop and replacement. Notices
// drained from an old process must never recreate its deleted assignment or
// overwrite the status of the replacement process.
func (inst *psiphonTunnelInstance) handleNotice(noticeType string, data map[string]any) {
	psiphonMu.Lock()
	defer psiphonMu.Unlock()
	channelID := inst.channelID
	if psiphonInstances[channelID] != inst || inst.processExited {
		return
	}
	switch noticeType {
	case "ListeningSocksProxyPort":
		if port, ok := data["port"].(float64); ok && port > 0 && port <= 65535 && port == float64(int(port)) {
			inst.socksPort = int(port)
		}
	case "Tunnels":
		count, ok := data["count"].(float64)
		if !ok || count < 0 || count > psiphonTunnelPoolSize || count != float64(int(count)) {
			return
		}
		inst.tunnelCount = int(count)
		if inst.tunnelCount > 0 {
			if len(inst.egressIPs) > inst.tunnelCount {
				inst.egressIPs = inst.egressIPs[:inst.tunnelCount]
			}
			if len(inst.egressIPs) > 0 {
				inst.egressIP = inst.egressIPs[0]
			}
			inst.status = "connected"
			inst.lastError = ""
			inst.recoveryQueued = false
			delete(psiphonWarmRetryAfter, channelID)
			psiphonRecoveryMu.Lock()
			delete(psiphonRecoveryAttempts, channelID)
			psiphonRecoveryMu.Unlock()
			_ = model.SetChannelPsiphon(channelID, true, inst.region, inst.status, inst.egressIP, "")
			inst.onceReady.Do(func() { close(inst.connectedCh) })
			go probePsiphonEgressIP(channelID, inst, fmt.Sprintf("socks5://127.0.0.1:%d", inst.socksPort))
			return
		}
		// The core reconnects its own empty pool; preserve the running process.
		inst.status = "reconnecting"
		inst.egressIP = ""
		inst.egressIPs = nil
		inst.egressLatency = nil
		inst.lastError = "psiphon tunnel pool is empty; reconnecting"
		_ = model.SetChannelPsiphon(channelID, true, inst.region, inst.status, "", inst.lastError)
	case "ClientRegion":
		if region, ok := data["region"].(string); ok && region != "" && inst.region == "" {
			inst.region = region
		}
	case "EstablishTunnelTimeout":
		// A delayed timeout cannot invalidate tunnels established meanwhile.
		if inst.tunnelCount > 0 {
			return
		}
		inst.status = "error"
		inst.egressIP = ""
		inst.egressIPs = nil
		if inst.lastError == "" {
			inst.lastError = "psiphon tunnel timed out before connecting"
		}
		_ = model.SetChannelPsiphon(channelID, true, inst.region, inst.status, "", inst.lastError)
		inst.onceReady.Do(func() { close(inst.connectedCh) })
		go schedulePsiphonAutoRecovery(channelID, inst)
	case "Alert":
		if message, ok := data["message"].(string); ok && message != "" {
			inst.lastError = truncatePsiphonErr(message)
		}
	}
}

var (
	psiphonRecoveryMu       sync.Mutex
	psiphonRecoveryAttempts = map[int]int{}
)

// schedulePsiphonAutoRecovery leaves retries to the bounded background warmer.
// After three short retries, a longer interval starts another burst instead of
// permanently abandoning the persisted assignment. Repeated exit/timeout
// notices for the same instance cannot consume multiple retries.
func schedulePsiphonAutoRecovery(channelID int, failedInst *psiphonTunnelInstance) {
	psiphonMu.Lock()
	defer psiphonMu.Unlock()
	if psiphonInstances[channelID] != failedInst || failedInst == nil || failedInst.recoveryQueued || failedInst.tunnelCount > 0 || failedInst.status == "connected" {
		return
	}
	failedInst.recoveryQueued = true
	psiphonRecoveryMu.Lock()
	attempts := psiphonRecoveryAttempts[channelID]
	backoff := time.Duration((attempts+1)*5) * time.Second
	if attempts >= 3 {
		attempts = 0
		backoff = 5 * time.Minute
	} else {
		attempts++
	}
	psiphonRecoveryAttempts[channelID] = attempts
	psiphonRecoveryMu.Unlock()
	psiphonWarmRetryAfter[channelID] = time.Now().Add(backoff)
}

func truncatePsiphonErr(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		return s[:300]
	}
	return s
}

const (
	psiphonExitProbeInterval = 30 * time.Second
	psiphonExitProbeWorkers  = 4
	psiphonExitProbeTimeout  = 8 * time.Second
)

var tunnelEgressProbeTargets = []string{egressCheckURL, egressTraceURL}

// newTunnelProbeClient builds a fresh client for one managed tunnel endpoint
// (embedded vpngate://, SOCKS5 Psiphon/WARP, or an HTTP proxy). A fresh
// transport per call guarantees a new tunnel connection so load-balanced
// Psiphon exits stay observable.
func newTunnelProbeClient(proxyURL string) (*http.Client, error) {
	trimmed := strings.TrimSpace(proxyURL)
	if trimmed == "" {
		return nil, errors.New("empty tunnel proxy URL")
	}
	if strings.HasPrefix(trimmed, "vpngate://") {
		dialFn, ok := GetEmbeddedVPNGateDialer(trimmed)
		if !ok || dialFn == nil {
			return nil, fmt.Errorf("embedded vpngate tunnel %s is no longer active", trimmed)
		}
		transport := newRelayHTTPTransport()
		transport.Proxy = nil
		transport.DialContext = dialFn
		return &http.Client{Transport: transport}, nil
	}
	parsedProxy, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
	}
	return newProxyHTTPClient(parsedProxy)
}

func parsePublicEgressIP(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
		return ""
	}
	return ip.String()
}

func parseEgressProbeBody(body string) string {
	var parsed struct {
		IP string `json:"ip"`
	}
	if common.Unmarshal([]byte(body), &parsed) == nil {
		if ip := parsePublicEgressIP(parsed.IP); ip != "" {
			return ip
		}
	}
	for _, line := range strings.Split(body, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && key == "ip" {
			if ip := parsePublicEgressIP(value); ip != "" {
				return ip
			}
		}
	}
	return parsePublicEgressIP(body)
}

// probeTunnelEgressTargets probes one managed tunnel through the given oracle
// URLs and reports the first valid public egress IP. Probes bypass provider
// cooldown state (keepResponse) so an earlier 429 can never block a later
// probe, and an observed HTTP 429 is returned explicitly without creating
// cross-request blocking state.
func probeTunnelEgressTargets(ctx context.Context, proxyURL string, targets []string) (string, int64, *WebRateLimitError, error) {
	client, err := newTunnelProbeClient(proxyURL)
	if err != nil {
		return "", 0, nil, err
	}
	defer client.CloseIdleConnections()
	var (
		lastErr     error
		lastLimited *WebRateLimitError
		lastLatency int64
	)
	for i, targetURL := range targets {
		if ctx.Err() != nil {
			break
		}
		target, parseErr := url.Parse(targetURL)
		if parseErr != nil || target == nil {
			continue
		}
		attemptCtx, attemptCancel := context.WithCancel(ctx)
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			remainingTargets := len(targets) - i
			if remaining <= 0 {
				attemptCancel()
				break
			}
			budget := remaining / time.Duration(remainingTargets)
			if budget < time.Second {
				budget = min(remaining, time.Second)
			}
			attemptCtx, attemptCancel = context.WithTimeout(ctx, budget)
		} else {
			attemptCtx, attemptCancel = context.WithTimeout(ctx, 8*time.Second)
		}
		req, reqErr := http.NewRequestWithContext(attemptCtx, http.MethodGet, targetURL, nil)
		if reqErr != nil {
			attemptCancel()
			lastErr = reqErr
			continue
		}
		start := time.Now()
		resp, doErr := doProviderRequest(client, req, providerKey(target), true, false)
		elapsed := max(1, time.Since(start).Milliseconds())
		if doErr != nil {
			attemptCancel()
			var lim *WebRateLimitError
			if errors.As(doErr, &lim) {
				if lim.observedDeadline.IsZero() {
					lim = &WebRateLimitError{Seconds: max(1, lim.Seconds)}
				}
				lastLimited, lastLatency = lim, elapsed
				break
			}
			lastErr = doErr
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
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4097))
		_ = resp.Body.Close()
		attemptCancel()
		if readErr != nil || len(body) > 4096 {
			lastErr = errors.New("egress probe response too large")
			continue
		}
		ip := parseEgressProbeBody(string(body))
		if ip == "" {
			lastErr = errors.New("egress probe returned an invalid address")
			continue
		}
		return ip, elapsed, nil, nil
	}
	if lastLimited != nil {
		return "", lastLatency, lastLimited, nil
	}
	if lastErr == nil {
		lastErr = errors.New("egress probe failed")
	}
	return "", 0, nil, lastErr
}

// fetchPsiphonEgressProbe opens one fresh SOCKS connection through the local
// Psiphon proxy and returns the observed exit IP and probe latency. A new
// client per call is intentional: keep-alive reuse would stay on the same core
// tunnel and never reveal the other exits.
func fetchPsiphonEgressProbe(channelID int, proxyURL string, timeout time.Duration) (string, int64) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ip, latency, limited, err := probeTunnelEgressTargets(ctx, proxyURL, tunnelEgressProbeTargets)
	if limited != nil && !limited.observedDeadline.IsZero() {
		recordProxyDeadline(proxyURL, channelID, limited.observedDeadline)
	}
	if err != nil {
		return "", 0
	}
	return ip, latency
}

// fetchTunnelEgressProbe measures the exit IP and latency of one fresh SOCKS
// connection through a managed tunnel. A new client per call is intentional:
// keep-alive reuse would stay on the same core tunnel and never reveal other
// exits.
func fetchTunnelEgressProbe(channelID int, proxyURL string, timeout time.Duration, targetURL string) (string, int64) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ip, latency, limited, err := probeTunnelEgressTargets(ctx, proxyURL, []string{targetURL})
	if limited != nil && !limited.observedDeadline.IsZero() {
		recordProxyDeadline(proxyURL, channelID, limited.observedDeadline)
	}
	if err != nil {
		return "", 0
	}
	return ip, latency
}

func fetchPsiphonEgressIP(channelID int, proxyURL string, timeout time.Duration) string {
	ip, _ := fetchPsiphonEgressProbe(channelID, proxyURL, timeout)
	return ip
}

// recordPsiphonExitLocked appends one distinct observed exit IP. Caller holds psiphonMu.
func recordPsiphonExitLocked(inst *psiphonTunnelInstance, ip string, latencyMs int64) bool {
	if inst == nil || net.ParseIP(ip) == nil || inst.status != "connected" || inst.tunnelCount <= 0 {
		return false
	}
	maxExits := inst.tunnelCount
	if maxExits > psiphonTunnelPoolSize {
		maxExits = psiphonTunnelPoolSize
	}
	if inst.egressLatency == nil {
		inst.egressLatency = make(map[string]int64)
	}
	if latencyMs > 0 {
		inst.egressLatency[ip] = latencyMs
	}
	for _, existing := range inst.egressIPs {
		if existing == ip {
			return false
		}
	}
	if len(inst.egressIPs) >= maxExits {
		return false
	}
	inst.egressIPs = append(inst.egressIPs, ip)
	inst.egressIP = inst.egressIPs[0]
	return true
}

// probePsiphonEgressIPSync records one freshly observed exit and returns it.
func probePsiphonEgressIPSync(channelID int, inst *psiphonTunnelInstance, proxyURL string, timeout time.Duration) string {
	ip, latencyMs := fetchPsiphonEgressProbe(channelID, proxyURL, timeout)
	if ip == "" {
		return ""
	}
	psiphonMu.Lock()
	defer psiphonMu.Unlock()
	if psiphonInstances[channelID] == inst {
		recordPsiphonExitLocked(inst, ip, latencyMs)
		if inst.status == "connected" {
			_ = model.SetChannelPsiphon(channelID, true, inst.region, inst.status, inst.egressIP, inst.lastError)
		}
		return ip
	}
	return ""
}

// probePsiphonEgressIP discovers distinct exit IPs by opening fresh SOCKS
// connections through the tunnel core, which balances connections across its
// tunnels. Results accumulate progressively for the proxy-pool detail table.
func probePsiphonEgressIP(channelID int, inst *psiphonTunnelInstance, proxyURL string) {
	if inst == nil {
		return
	}
	psiphonMu.Lock()
	if psiphonInstances[channelID] != inst || inst.status != "connected" || inst.tunnelCount <= 0 {
		psiphonMu.Unlock()
		return
	}
	if inst.exitProbeRunning || (!inst.lastProbeAt.IsZero() && time.Since(inst.lastProbeAt) < 15*time.Second) {
		psiphonMu.Unlock()
		return
	}
	inst.lastProbeAt = time.Now()
	inst.exitProbeRunning = true
	target := inst.tunnelCount
	if target > psiphonTunnelPoolSize {
		target = psiphonTunnelPoolSize
	}
	psiphonMu.Unlock()

	defer func() {
		psiphonMu.Lock()
		inst.exitProbeRunning = false
		psiphonMu.Unlock()
	}()

	attempts := target + 4
	if attempts > 2*psiphonTunnelPoolSize {
		attempts = 2 * psiphonTunnelPoolSize
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	var next atomic.Int32
	var wg sync.WaitGroup
	for w := 0; w < psiphonExitProbeWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				psiphonMu.Lock()
				current := psiphonInstances[channelID] == inst && inst.status == "connected" && inst.tunnelCount > 0
				done := current && len(inst.egressIPs) >= inst.tunnelCount
				psiphonMu.Unlock()
				if !current || done || int(next.Add(1)) > attempts {
					return
				}
				ip, latencyMs := fetchPsiphonEgressProbe(channelID, proxyURL, psiphonExitProbeTimeout)
				if ip == "" {
					continue
				}
				psiphonMu.Lock()
				if psiphonInstances[channelID] == inst {
					recordPsiphonExitLocked(inst, ip, latencyMs)
				}
				psiphonMu.Unlock()
			}
		}()
	}
	wg.Wait()

	psiphonMu.Lock()
	if psiphonInstances[channelID] != inst {
		psiphonMu.Unlock()
		return
	}
	first, region, status, lastErr := "", inst.region, inst.status, inst.lastError
	if len(inst.egressIPs) > 0 {
		first = inst.egressIPs[0]
	}
	if first != "" && status == "connected" {
		_ = model.SetChannelPsiphon(channelID, true, region, status, first, lastErr)
	}
	psiphonMu.Unlock()
	if first != "" && status == "connected" {
		probeCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		channelID429, deadline := probeChannelsByIDs429(probeCtx, proxyURL, []int{channelID})
		cancel()
		if channelID429 > 0 && !deadline.IsZero() {
			recordProxyDeadline(proxyURL, channelID429, deadline)
			psiphonMu.Lock()
			if psiphonInstances[channelID] == inst {
				inst.lastError = fmt.Sprintf("Anonymous channel #%d probe returned HTTP 429", channelID429)
			}
			psiphonMu.Unlock()
		}
	}
}

func stopPsiphonInstanceLocked(channelID int) {
	inst, ok := psiphonInstances[channelID]
	if !ok || inst == nil {
		return
	}
	delete(psiphonInstances, channelID)
	if inst.cancel != nil {
		inst.cancel()
	}
	if inst.cmd != nil && inst.cmd.Process != nil {
		_ = inst.cmd.Process.Kill()
	}
}

var errUnifiedTunnelChannelDisabled = errors.New("channel is disabled; tunnel traffic paused")

var psiphonLifecycleEpoch = make(map[int]uint64) // guarded by psiphonMu
var psiphonWarmPending = make(map[int]bool)      // guarded by psiphonMu
var psiphonWarmRetryAfter = make(map[int]time.Time)
var psiphonWarmSlots = make(chan struct{}, 4)

func warmPsiphonForChannel(channelID int) {
	psiphonMu.Lock()
	if channelID <= 0 || psiphonWarmPending[channelID] || time.Now().Before(psiphonWarmRetryAfter[channelID]) {
		psiphonMu.Unlock()
		return
	}
	if current := psiphonInstances[channelID]; current != nil && current.status != "error" && current.status != "stopped" {
		psiphonMu.Unlock()
		return
	}
	select {
	case psiphonWarmSlots <- struct{}{}:
	default:
		psiphonMu.Unlock()
		return
	}
	epoch := psiphonLifecycleEpoch[channelID]
	psiphonWarmPending[channelID] = true
	psiphonMu.Unlock()
	go func() {
		var startErr error
		defer func() {
			psiphonMu.Lock()
			delete(psiphonWarmPending, channelID)
			if startErr != nil && epoch == psiphonLifecycleEpoch[channelID] {
				psiphonWarmRetryAfter[channelID] = time.Now().Add(5 * time.Minute)
			}
			psiphonMu.Unlock()
			<-psiphonWarmSlots
		}()
		if model.IsChannelPsiphonEnabled(channelID) {
			_, startErr = StartPsiphonForChannel(channelID)
		}
	}()
}

// PauseUnifiedTunnelForChannel stops live tunnels for a disabled channel while
// preserving the persisted assignment so re-enabling the channel can re-arm it.
// It never deletes the DB record.
func PauseUnifiedTunnelForChannel(channelID int) {
	if channelID <= 0 {
		return
	}
	StopWarpForChannel(channelID)
	psiphonMu.Lock()
	psiphonLifecycleEpoch[channelID]++
	delete(psiphonWarmRetryAfter, channelID)
	inst := psiphonInstances[channelID]
	delete(psiphonInstances, channelID)
	psiphonMu.Unlock()
	if inst != nil {
		go func(i *psiphonTunnelInstance) {
			if i.cancel != nil {
				i.cancel()
			}
			if i.cmd != nil && i.cmd.Process != nil {
				_ = i.cmd.Process.Kill()
			}
		}(inst)
	}
	defaultVPNGateManager.StopChannel(channelID)
}

// StartPsiphonForChannel provisions and launches Psiphon for an assigned channel.
func StartPsiphonForChannel(channelID int) (PsiphonRuntimeStatus, error) {
	if isUnifiedTunnelChannelDisabled(channelID) {
		return PsiphonRuntimeStatus{Enabled: true, Status: "channel_disabled", LastError: errUnifiedTunnelChannelDisabled.Error()}, errUnifiedTunnelChannelDisabled
	}
	psiphonMu.Lock()
	if !model.IsChannelPsiphonEnabled(channelID) {
		psiphonMu.Unlock()
		return PsiphonRuntimeStatus{Status: "stopped"}, errors.New("Psiphon is not assigned to this channel")
	}
	epoch := psiphonLifecycleEpoch[channelID]
	existing := psiphonInstances[channelID]
	if existing != nil && (existing.status == "connected" || existing.status == "starting" || existing.status == "reconnecting" || existing.status == "rotating") {
		st := existing.runtimeStatusLocked()
		psiphonMu.Unlock()
		return st, nil
	}
	psiphonMu.Unlock()
	binPath, err := provisionPsiphonRuntime(context.Background())
	if isUnifiedTunnelChannelDisabled(channelID) {
		return PsiphonRuntimeStatus{Enabled: true, Status: "channel_disabled"}, errUnifiedTunnelChannelDisabled
	}
	psiphonMu.Lock()
	if epoch != psiphonLifecycleEpoch[channelID] || !model.IsChannelPsiphonEnabled(channelID) {
		psiphonMu.Unlock()
		return PsiphonRuntimeStatus{Status: "stopped"}, errors.New("Psiphon start cancelled by a lifecycle change")
	}
	if err != nil {
		_ = model.SetChannelPsiphon(channelID, true, "", "error", "", err.Error())
		psiphonMu.Unlock()
		return PsiphonRuntimeStatus{Enabled: true, Status: "error", LastError: err.Error()}, err
	}
	if existing = psiphonInstances[channelID]; existing != nil && (existing.status == "connected" || existing.status == "starting" || existing.status == "reconnecting" || existing.status == "rotating") {
		st := existing.runtimeStatusLocked()
		psiphonMu.Unlock()
		return st, nil
	}
	stopPsiphonInstanceLocked(channelID)
	if existing != nil && existing.status == "error" {
		_ = os.Remove(filepath.Join(psiphonChannelDataDir(channelID), "psiphon.boltdb"))
	}
	inst, err := startPsiphonInstanceLocked(channelID, 0, binPath)
	psiphonMu.Unlock()
	if err != nil {
		return PsiphonRuntimeStatus{
			Enabled:       true,
			Status:        "error",
			LastError:     err.Error(),
			TargetTunnels: psiphonTunnelPoolSize,
		}, err
	}

	// Wait briefly for initial tunnel handshake so UI shows connected immediately when fast.
	select {
	case <-inst.connectedCh:
	case <-time.After(8 * time.Second):
	}
	return GetPsiphonStatus(channelID), nil
}

// StopPsiphonForChannel terminates the psiphon-tunnel-core process for a channel and clears DB state immediately.
func StopPsiphonForChannel(channelID int) {
	psiphonMu.Lock()
	psiphonLifecycleEpoch[channelID]++
	delete(psiphonWarmRetryAfter, channelID)
	_ = model.DeleteChannelPsiphon(channelID)
	inst, ok := psiphonInstances[channelID]
	if ok {
		delete(psiphonInstances, channelID)
	}
	psiphonMu.Unlock()
	if inst != nil {
		go func(i *psiphonTunnelInstance) {
			if i.cancel != nil {
				i.cancel()
			}
			if i.cmd != nil && i.cmd.Process != nil {
				_ = i.cmd.Process.Kill()
			}
		}(inst)
	}
}

// RotatePsiphonForChannel reconnects psiphon-tunnel-core to a fresh egress region/IP.
// A per-channel mutex prevents concurrent 429 retries from tearing down each
// other's tunnel mid-handshake. When failedProxyURL is provided and another
// goroutine already rotated the channel to a different connected proxy, that
// proxy is reused; a late failure from the old process must not rotate it again.
func RotatePsiphonForChannel(channelID int, failedProxyURL ...string) (string, error) {
	unlock := lockPsiphonChannelRotate(channelID)
	defer unlock()
	if isUnifiedTunnelChannelDisabled(channelID) {
		return "", errUnifiedTunnelChannelDisabled
	}
	if !model.IsChannelPsiphonEnabled(channelID) {
		return "", errors.New("Psiphon is not assigned to this channel")
	}
	psiphonMu.Lock()
	epoch := psiphonLifecycleEpoch[channelID]
	psiphonMu.Unlock()
	binPath, err := provisionPsiphonRuntime(context.Background())
	if err != nil {
		return "", err
	}

	failed := ""
	if len(failedProxyURL) > 0 {
		failed = strings.TrimSpace(failedProxyURL[0])
	}

	psiphonMu.Lock()
	if epoch != psiphonLifecycleEpoch[channelID] || !model.IsChannelPsiphonEnabled(channelID) {
		psiphonMu.Unlock()
		return "", errors.New("Psiphon rotation cancelled by a lifecycle change")
	}
	nextRegionIdx := 1
	if cur, ok := psiphonInstances[channelID]; ok && cur != nil {
		curProxy := fmt.Sprintf("socks5://127.0.0.1:%d", cur.socksPort)
		if failed != "" && curProxy != failed && cur.status == "connected" {
			psiphonMu.Unlock()
			return curProxy, nil
		}
		nextRegionIdx = (cur.regionIndex + 1) % len(psiphonRotationRegions)
	}
	stopPsiphonInstanceLocked(channelID)
	// Remove cached datastore to encourage a fresh server & egress IP selection
	dataDir := psiphonChannelDataDir(channelID)
	_ = os.Remove(filepath.Join(dataDir, "psiphon.boltdb"))

	inst, err := startPsiphonInstanceLocked(channelID, nextRegionIdx, binPath)
	psiphonMu.Unlock()
	if err != nil {
		return "", err
	}

	select {
	case <-inst.connectedCh:
	case <-time.After(25 * time.Second):
	}

	psiphonMu.Lock()
	if psiphonInstances[channelID] != inst {
		psiphonMu.Unlock()
		return "", fmt.Errorf("psiphon instance replaced during rotation")
	}
	if inst.status != "connected" {
		errMsg := inst.lastError
		if errMsg == "" {
			errMsg = fmt.Sprintf("psiphon tunnel did not connect in region %q (status=%s)", inst.region, inst.status)
		}
		psiphonMu.Unlock()
		return "", fmt.Errorf("%s", errMsg)
	}
	inst.rotatedAt = time.Now()
	proxyURL := fmt.Sprintf("socks5://127.0.0.1:%d", inst.socksPort)
	psiphonMu.Unlock()

	// Synchronously probe new egress IP briefly so logs & UI reflect the rotated IP immediately.
	_ = probePsiphonEgressIPSync(channelID, inst, proxyURL, 4*time.Second)
	return proxyURL, nil
}

// ReportPsiphonTunnelFailure requests a fresh Psiphon region when the active
// local SOCKS proxy failed. It is a no-op for other proxy URLs.
func ReportPsiphonTunnelFailure(channelID int, proxyURL, reason string) {
	if channelID <= 0 || proxyURL == "" {
		return
	}
	psiphonMu.Lock()
	inst := psiphonInstances[channelID]
	match := inst != nil && inst.socksPort > 0 && fmt.Sprintf("socks5://127.0.0.1:%d", inst.socksPort) == proxyURL
	psiphonMu.Unlock()
	if !match {
		return
	}
	go func() {
		_, _ = RotatePsiphonForChannel(channelID, proxyURL)
	}()
}

// GetPsiphonProxyURL returns the active local SOCKS5 proxy URL if Psiphon is assigned to this channel.
func GetPsiphonProxyURL(channelID int) (string, bool) {
	if channelID <= 0 || isUnifiedTunnelChannelDisabled(channelID) {
		return "", false
	}
	psiphonMu.Lock()
	inst := psiphonInstances[channelID]
	if inst != nil && inst.socksPort > 0 && inst.status == "connected" {
		url := fmt.Sprintf("socks5://127.0.0.1:%d", inst.socksPort)
		psiphonMu.Unlock()
		return url, true
	}
	psiphonMu.Unlock()

	if !model.IsChannelPsiphonEnabled(channelID) {
		return "", false
	}
	st, err := StartPsiphonForChannel(channelID)
	if err != nil || st.ProxyURL == "" {
		return "", false
	}
	return st.ProxyURL, true
}

// runtimeStatusLocked reports only observed tunnel counts and observed exits.
// Caller holds psiphonMu.
func (inst *psiphonTunnelInstance) runtimeStatusLocked() PsiphonRuntimeStatus {
	st := PsiphonRuntimeStatus{
		Enabled: true, Status: inst.status, Region: inst.region, LastError: inst.lastError,
		ProxyURL:      fmt.Sprintf("socks5://127.0.0.1:%d", inst.socksPort),
		TargetTunnels: psiphonTunnelPoolSize,
	}
	if inst.status == "connected" && inst.tunnelCount > 0 {
		st.TunnelCount = inst.tunnelCount
		limit := inst.tunnelCount
		if limit > psiphonTunnelPoolSize {
			limit = psiphonTunnelPoolSize
		}
		if len(inst.egressIPs) > 0 {
			for idx, ip := range inst.egressIPs {
				if idx >= limit || net.ParseIP(ip) == nil {
					break
				}
				st.Exits = append(st.Exits, PsiphonTunnelExit{
					Index:     idx,
					EgressIP:  ip,
					Region:    inst.region,
					LatencyMs: inst.egressLatency[ip],
				})
			}
			st.EgressIP = st.Exits[0].EgressIP
		} else if net.ParseIP(inst.egressIP) != nil {
			// Backward-compatible single observed exit (legacy instances/tests).
			st.EgressIP = inst.egressIP
			st.Exits = []PsiphonTunnelExit{{Index: 0, EgressIP: inst.egressIP, Region: inst.region, LatencyMs: inst.egressLatency[inst.egressIP]}}
		}
	}
	return st
}

// isUnifiedTunnelChannelDisabled returns true only when the channel exists and
// is not enabled. Missing lookups (unit tests/no cache) do not block routing.
func isUnifiedTunnelChannelDisabled(channelID int) bool {
	if channelID <= 0 {
		return false
	}
	ch, err := model.CacheGetChannel(channelID)
	if err != nil || ch == nil {
		return false
	}
	return ch.Status != common.ChannelStatusEnabled
}

// GetPsiphonStatus returns live runtime status merged with persisted DB state.
func GetPsiphonStatus(channelID int) PsiphonRuntimeStatus {
	psiphonMu.Lock()
	inst := psiphonInstances[channelID]
	if inst != nil {
		if isUnifiedTunnelChannelDisabled(channelID) {
			psiphonMu.Unlock()
			PauseUnifiedTunnelForChannel(channelID)
			return PsiphonRuntimeStatus{
				Enabled:       true,
				Status:        "channel_disabled",
				LastError:     "channel is disabled; tunnel traffic paused",
				TargetTunnels: psiphonTunnelPoolSize,
			}
		}
		st := inst.runtimeStatusLocked()
		needProbe := inst.status == "connected" && inst.tunnelCount > len(inst.egressIPs) &&
			!inst.exitProbeRunning && inst.socksPort > 0 &&
			(inst.lastProbeAt.IsZero() || time.Since(inst.lastProbeAt) >= psiphonExitProbeInterval)
		proxyURL := fmt.Sprintf("socks5://127.0.0.1:%d", inst.socksPort)
		psiphonMu.Unlock()
		if needProbe {
			go probePsiphonEgressIP(channelID, inst, proxyURL)
		}
		return st
	}
	psiphonMu.Unlock()

	rec, err := model.GetChannelPsiphon(channelID)
	if err != nil || rec == nil || !rec.Enabled {
		return PsiphonRuntimeStatus{Enabled: false, Status: "stopped", TargetTunnels: psiphonTunnelPoolSize}
	}
	if isUnifiedTunnelChannelDisabled(channelID) {
		return PsiphonRuntimeStatus{
			Enabled:       true,
			Status:        "channel_disabled",
			LastError:     "channel is disabled; tunnel traffic paused",
			TargetTunnels: psiphonTunnelPoolSize,
		}
	}

	if rec.Status == "connected" {
		rec.Status = "reconnecting"
	}
	return PsiphonRuntimeStatus{
		Enabled:       rec.Enabled,
		Status:        rec.Status,
		Region:        rec.Region,
		LastError:     rec.LastError,
		TargetTunnels: psiphonTunnelPoolSize,
	}
}
