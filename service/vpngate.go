package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const (
	// Operators can override the URL through VPNGATE_FEED_URL (for example with a local mirror).
	vpngateFeedURL             = "http://www.vpngate.net/api/iphone/"
	vpngateFeedHTTPSURL        = "https://www.vpngate.net/api/iphone/"
	vpngateFeedMirrorCSVURL    = "https://raw.githubusercontent.com/GeorgeXie2333/vpngate-list-mirror/main/vpngate.csv"
	vpngateFeedMirrorJSONURL   = "https://raw.githubusercontent.com/fdciabdul/Vpngate-Scraper-API/main/json/data.json"
	vpngateRefreshInterval     = 10 * time.Minute
	vpngateWatchdogInterval    = 20 * time.Second
	vpngateDefaultWarmPoolSize = 24
	vpngatePrimaryMaxSessions  = 5
	vpngateDefaultMaxLatencyMs = 8000
	vpngateSlotConnectTimeout  = 15 * time.Second
	vpngateMaxInflightPerSlot  = 4
	// Keep the watchdog from probing or replacing the entire pool in one burst:
	// a brief local network hiccup must not drop all healthy exits at once.
	vpngateMaxConcurrentProbes        = 4
	vpngateMaxReplacementsPerWatchdog = 4
	// A single relay hiccup is common on public relays. Require two relay
	// failures inside this window before replacing a warm slot; one-off errors
	// only exclude the slot for the current request.
	vpngateSlotFailureThreshold = 2
	vpngateSlotFailureWindow    = 2 * time.Minute
	// Limit how many dead relays one slot tries in a row before the watchdog
	// picks it up again. A 24-server loop produced minutes of unreachable /
	// connection refused churn per slot.
	vpngateMaxLaunchAttempts = 4
)

// VPNGateServer represents one relay parsed from VPNGate's public CSV feed.
type VPNGateServer struct {
	HostName       string `json:"host_name"`
	IP             string `json:"ip"`
	Score          int64  `json:"score"`
	Ping           int    `json:"ping"`
	Speed          int64  `json:"speed"`
	CountryLong    string `json:"country_long"`
	CountryShort   string `json:"country_short"`
	NumVpnSessions int    `json:"num_vpn_sessions"`
	Uptime         int64  `json:"uptime"`
	TotalUsers     int64  `json:"total_users"`
	TotalTraffic   int64  `json:"total_traffic"`
	Operator       string `json:"operator"`
	OVPNConfig     string `json:"-"`
}

// VPNGateSlotSummary reports live telemetry for one pre-warmed local port slot.
type VPNGateSlotSummary struct {
	SlotIndex   int    `json:"slot_index"`
	ProxyURL    string `json:"proxy_url"`
	HostName    string `json:"host_name"`
	IP          string `json:"ip"` // VPNGate server address, not the observed Internet egress.
	EgressIP    string `json:"egress_ip"`
	Country     string `json:"country"`
	Sessions    int    `json:"sessions"`
	LatencyMs   int64  `json:"latency_ms"`
	Inflight    int    `json:"inflight"`
	Status      string `json:"status"` // warming | connected | degraded | error
	CooldownSec int64  `json:"cooldown_sec"`
	LastError   string `json:"last_error,omitempty"`
}

// VPNGatePoolStatus summarizes the live multi-tunnel VPNGate pool.
type VPNGatePoolStatus struct {
	Running              bool                 `json:"running"`
	TargetSlots          int                  `json:"target_slots"`
	ActiveSlots          int                  `json:"active_slots"`
	WarmingSlots         int                  `json:"warming_slots"`
	TotalCandidates      int                  `json:"total_candidates"`
	LowSessionCandidates int                  `json:"low_session_candidates"`
	ExpandedMaxSessions  int                  `json:"expanded_max_sessions"`
	LastRefreshedAt      int64                `json:"last_refreshed_at"`
	LastError            string               `json:"last_error,omitempty"`
	Slots                []VPNGateSlotSummary `json:"slots,omitempty"`
}

// UnifiedTunnelSelection describes the chosen outbound proxy for one request.
type UnifiedTunnelSelection struct {
	ProxyURL  string
	Provider  string // "vpngate" | "psiphon"
	EgressIP  string
	Country   string
	Sessions  int
	SlotIndex int
	Release   func()
}

type vpngateTunnelSlot struct {
	index         int
	server        VPNGateServer
	egressIP      string
	port          int
	proxyURL      string
	status        string // warming | connected | degraded | error
	latencyMs     int64
	inflight      int
	lastUsedAt    time.Time
	startedAt     time.Time
	lastProbed    time.Time
	lastError     string
	probeFailures int
	reportFails   int
	lastFailedAt  time.Time
	replacing     bool
	cancel        context.CancelFunc
	cmd           *exec.Cmd
	readyCh       chan struct{}
	onceReady     sync.Once
}

type vpngateSlotLauncher func(ctx context.Context, slotIdx int, srv VPNGateServer) (proxyURL string, port int, cmd *exec.Cmd, err error)
type vpngateSlotProber func(ctx context.Context, proxyURL string) (latencyMs int64, egressIP string, err error)
type vpngateFeedFetcher func(ctx context.Context) ([]VPNGateServer, error)

// VPNGateManager maintains a scheduled 10-minute server feed, pre-warmed
// multi-port concurrent tunnels, weighted load balancing, and isolated
// per-port health replacement.
type VPNGateManager struct {
	mu                   sync.Mutex
	running              bool
	stopped              bool
	stopCh               chan struct{}
	runCancel            context.CancelFunc
	activeChannels       map[int]bool
	targetSlots          int
	maxLatencyMs         int64
	servers              []VPNGateServer
	triedIPs             map[string]time.Time
	slots                map[int]*vpngateTunnelSlot
	lastRefreshedAt      time.Time
	lastError            string
	expandedMaxSessions  int
	lowSessionCandidates int

	fetcher  vpngateFeedFetcher
	launcher vpngateSlotLauncher
	prober   vpngateSlotProber
	// unified429Prober checks the anonymous channels bound to this manager's
	// active channels through a slot. Tests replace it for deterministic 429
	// handling; production uses the real models probe.
	unified429Prober func(ctx context.Context, proxyURL string) (int, time.Time)
}

func resolveVPNGateMaxLatencyMs() int64 {
	if raw := strings.TrimSpace(os.Getenv("VPNGATE_MAX_LATENCY_MS")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n >= 500 {
			return n
		}
	}
	return vpngateDefaultMaxLatencyMs
}

func NewVPNGateManager() *VPNGateManager {
	return &VPNGateManager{
		activeChannels: map[int]bool{},
		targetSlots:    vpngateDefaultWarmPoolSize,
		maxLatencyMs:   resolveVPNGateMaxLatencyMs(),
		triedIPs:       map[string]time.Time{},
		slots:          map[int]*vpngateTunnelSlot{},
		fetcher:        fetchVPNGateServersFromAPI,
		launcher:       launchEmbeddedVPNGateSlotCompat,
		prober:         probeVPNGateSlotLatency,
	}
}

func (m *VPNGateManager) probeActiveChannels429(ctx context.Context, proxyURL string) (int, time.Time) {
	if m.unified429Prober != nil {
		return m.unified429Prober(ctx, proxyURL)
	}
	m.mu.Lock()
	ids := make([]int, 0, len(m.activeChannels))
	for id := range m.activeChannels {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	return probeChannelsByIDs429(ctx, proxyURL, ids)
}

var defaultVPNGateManager = NewVPNGateManager()

// decodeVPNGateOVPNConfig decodes one feed's base64 OpenVPN profile. Real
// mirrors wrap the base64 text with whitespace/newlines and occasionally use
// URL-safe encoding; tolerating both avoids dropping otherwise valid relays.
func decodeVPNGateOVPNConfig(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		}
		return r
	}, strings.TrimSpace(raw))
	if cleaned == "" {
		return ""
	}
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		decoded, err := encoding.DecodeString(cleaned)
		if err != nil {
			continue
		}
		text := strings.ReplaceAll(strings.TrimPrefix(string(decoded), "\ufeff"), "\r\n", "\n")
		if strings.Contains(text, "remote ") {
			return text
		}
	}
	return ""
}

// ParseVPNGateCSV parses the VPNGate /api/iphone/ CSV payload into validated VPNGateServer structs.
func ParseVPNGateCSV(raw []byte) []VPNGateServer {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	servers := make([]VPNGateServer, 0, 128)
	seenIP := map[string]bool{}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "*") || strings.HasPrefix(line, "#") {
			continue
		}
		r := csv.NewReader(strings.NewReader(line))
		r.FieldsPerRecord = -1
		cols, err := r.Read()
		if err != nil || len(cols) < 15 {
			continue
		}
		ip := strings.TrimSpace(cols[1])
		if net.ParseIP(ip) == nil || seenIP[ip] {
			continue
		}
		ovpnText := decodeVPNGateOVPNConfig(cols[14])
		if ovpnText == "" {
			continue
		}
		score, _ := strconv.ParseInt(strings.TrimSpace(cols[2]), 10, 64)
		ping, _ := strconv.Atoi(strings.TrimSpace(cols[3]))
		speed, _ := strconv.ParseInt(strings.TrimSpace(cols[4]), 10, 64)
		sessions, _ := strconv.Atoi(strings.TrimSpace(cols[7]))
		uptime, _ := strconv.ParseInt(strings.TrimSpace(cols[8]), 10, 64)
		totalUsers, _ := strconv.ParseInt(strings.TrimSpace(cols[9]), 10, 64)
		totalTraffic, _ := strconv.ParseInt(strings.TrimSpace(cols[10]), 10, 64)
		if sessions < 0 {
			sessions = 0
		}
		seenIP[ip] = true
		servers = append(servers, VPNGateServer{
			HostName:       strings.TrimSpace(cols[0]),
			IP:             ip,
			Score:          score,
			Ping:           ping,
			Speed:          speed,
			CountryLong:    strings.TrimSpace(cols[5]),
			CountryShort:   strings.TrimSpace(cols[6]),
			NumVpnSessions: sessions,
			Uptime:         uptime,
			TotalUsers:     totalUsers,
			TotalTraffic:   totalTraffic,
			Operator:       strings.TrimSpace(cols[12]),
			OVPNConfig:     ovpnText,
		})
	}
	return servers
}

// ParseVPNGateJSON parses JSON mirror payloads of VPNGate servers into validated VPNGateServer structs.
func ParseVPNGateJSON(raw []byte) []VPNGateServer {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	type jsonRow struct {
		HostName       string `json:"HostName"`
		IP             string `json:"IP"`
		Score          any    `json:"Score"`
		Ping           any    `json:"Ping"`
		Speed          any    `json:"Speed"`
		CountryLong    string `json:"CountryLong"`
		CountryShort   string `json:"CountryShort"`
		NumVpnSessions any    `json:"NumVpnSessions"`
		Uptime         any    `json:"Uptime"`
		TotalUsers     any    `json:"TotalUsers"`
		TotalTraffic   any    `json:"TotalTraffic"`
		Operator       string `json:"Operator"`
		OVPNBase64     string `json:"OpenVPN_ConfigData_Base64"`
	}
	// JSON feeds appear in several shapes: a direct array of rows, a single
	// {data|servers} wrapper object, an array of wrapper objects, and the
	// fdciabdul mirror's mixed array ([{servers:[...],countries:[...]},
	// <unix-millis-number>]). Decode the top level per element so non-object
	// elements are skipped instead of failing the whole document. Field names
	// are matched case-insensitively by the JSON decoder, so the mirror's
	// lowercase keys (ip, ping, openvpn_configdata_base64) decode as well.
	type jsonRowWrapper struct {
		Data    []jsonRow `json:"data"`
		Servers []jsonRow `json:"servers"`
	}
	var rows []jsonRow
	var elements []json.RawMessage
	if err := common.Unmarshal(raw, &elements); err == nil {
		for _, element := range elements {
			trimmed := bytes.TrimSpace(element)
			if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
				continue
			}
			var wrapper jsonRowWrapper
			if err := common.Unmarshal(trimmed, &wrapper); err == nil && (len(wrapper.Data) > 0 || len(wrapper.Servers) > 0) {
				rows = append(rows, wrapper.Data...)
				rows = append(rows, wrapper.Servers...)
				continue
			}
			var row jsonRow
			if err := common.Unmarshal(trimmed, &row); err == nil && strings.TrimSpace(row.IP) != "" {
				rows = append(rows, row)
			}
		}
	} else {
		var wrapper jsonRowWrapper
		if err := common.Unmarshal(raw, &wrapper); err == nil && (len(wrapper.Data) > 0 || len(wrapper.Servers) > 0) {
			rows = append(rows, wrapper.Data...)
			rows = append(rows, wrapper.Servers...)
		} else {
			var row jsonRow
			if err := common.Unmarshal(raw, &row); err == nil && strings.TrimSpace(row.IP) != "" {
				rows = append(rows, row)
			}
		}
	}
	toInt64 := func(v any) int64 {
		switch x := v.(type) {
		case float64:
			return int64(x)
		case int64:
			return x
		case int:
			return int64(x)
		case string:
			n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
			return n
		}
		return 0
	}
	servers := make([]VPNGateServer, 0, len(rows))
	seenIP := map[string]bool{}
	for _, row := range rows {
		ip := strings.TrimSpace(row.IP)
		if net.ParseIP(ip) == nil || seenIP[ip] {
			continue
		}
		ovpnText := decodeVPNGateOVPNConfig(row.OVPNBase64)
		if ovpnText == "" {
			continue
		}
		sessions := int(toInt64(row.NumVpnSessions))
		if sessions < 0 {
			sessions = 0
		}
		seenIP[ip] = true
		servers = append(servers, VPNGateServer{
			HostName:       strings.TrimSpace(row.HostName),
			IP:             ip,
			Score:          toInt64(row.Score),
			Ping:           int(toInt64(row.Ping)),
			Speed:          toInt64(row.Speed),
			CountryLong:    strings.TrimSpace(row.CountryLong),
			CountryShort:   strings.TrimSpace(row.CountryShort),
			NumVpnSessions: sessions,
			Uptime:         toInt64(row.Uptime),
			TotalUsers:     toInt64(row.TotalUsers),
			TotalTraffic:   toInt64(row.TotalTraffic),
			Operator:       strings.TrimSpace(row.Operator),
			OVPNConfig:     ovpnText,
		})
	}
	return servers
}

// vpngateFeedURLs returns the ordered feed endpoints: an operator override
// first, then the official HTTP/HTTPS API endpoints and both GitHub mirrors
// (CSV and JSON). The CSV mirror was previously defined but never attempted,
// leaving only one working fallback when vpngate.net itself was blocked.
func vpngateFeedURLs() []string {
	urls := make([]string, 0, 5)
	if custom := strings.TrimSpace(os.Getenv("VPNGATE_FEED_URL")); custom != "" {
		urls = append(urls, custom)
	}
	urls = append(urls,
		vpngateFeedHTTPSURL,
		vpngateFeedURL,
		vpngateFeedMirrorCSVURL,
		vpngateFeedMirrorJSONURL,
	)
	return urls
}

func fetchVPNGateServersFromAPI(ctx context.Context) ([]VPNGateServer, error) {
	urls := vpngateFeedURLs()

	var errs []string
	for _, feedURL := range urls {
		reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, feedURL, nil)
		if err != nil {
			cancel()
			errs = append(errs, fmt.Sprintf("%s: %v", feedURL, err))
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; VPNGateClient/1.0)")
		req.Header.Set("Accept", "application/json, text/csv, */*")
		client := &http.Client{Timeout: 12 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			errs = append(errs, fmt.Sprintf("%s: %v", feedURL, err))
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			errs = append(errs, fmt.Sprintf("%s: HTTP %d", feedURL, resp.StatusCode))
			continue
		}
		trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
		lowerTrimmed := strings.ToLower(string(trimmed))
		if strings.HasPrefix(lowerTrimmed, "<!doctype") || strings.HasPrefix(lowerTrimmed, "<html") {
			errs = append(errs, fmt.Sprintf("%s: HTML block page", feedURL))
			continue
		}
		var servers []VPNGateServer
		if len(trimmed) > 0 && (trimmed[0] == '[' || trimmed[0] == '{') {
			servers = ParseVPNGateJSON(trimmed)
		} else {
			servers = ParseVPNGateCSV(trimmed)
		}
		if len(servers) > 0 {
			return servers, nil
		}
		errs = append(errs, fmt.Sprintf("%s: 0 valid servers", feedURL))
	}
	return nil, fmt.Errorf("all vpngate feed sources failed (%s)", strings.Join(errs, "; "))
}

// SelectVPNGateCandidates prioritizes servers with NumVpnSessions <= 5.
// If fewer than target servers satisfy <= 5, it expands upward by ascending
// session count (6, 7, 8, ...) until target servers are selected or candidates
// are exhausted.
func SelectVPNGateCandidates(servers []VPNGateServer, target int, excludeIPs map[string]bool) ([]VPNGateServer, int, int) {
	if target <= 0 {
		target = vpngateDefaultWarmPoolSize
	}
	primary := make([]VPNGateServer, 0, len(servers))
	overflow := make([]VPNGateServer, 0, len(servers))
	for _, s := range servers {
		if excludeIPs != nil && excludeIPs[s.IP] {
			continue
		}
		if s.NumVpnSessions <= vpngatePrimaryMaxSessions {
			primary = append(primary, s)
		} else {
			overflow = append(overflow, s)
		}
	}

	sortVPNGateByQuality := func(list []VPNGateServer) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].NumVpnSessions != list[j].NumVpnSessions {
				return list[i].NumVpnSessions < list[j].NumVpnSessions
			}
			pi, pj := list[i].Ping, list[j].Ping
			if pi <= 0 {
				pi = 9999
			}
			if pj <= 0 {
				pj = 9999
			}
			if pi != pj {
				return pi < pj
			}
			if list[i].Speed != list[j].Speed {
				return list[i].Speed > list[j].Speed
			}
			return list[i].Score > list[j].Score
		})
	}

	sortVPNGateByQuality(primary)
	lowCount := len(primary)
	maxSess := vpngatePrimaryMaxSessions

	selected := make([]VPNGateServer, 0, target)
	for _, s := range primary {
		selected = append(selected, s)
		if len(selected) >= target {
			return selected, lowCount, maxSess
		}
	}

	// Expand ascending by NumVpnSessions (6, 7, 8, ...) until target is satisfied.
	sortVPNGateByQuality(overflow)
	for _, s := range overflow {
		selected = append(selected, s)
		if s.NumVpnSessions > maxSess {
			maxSess = s.NumVpnSessions
		}
		if len(selected) >= target {
			break
		}
	}
	return selected, lowCount, maxSess
}

func findVPNGateHelperBinary() (string, string) {
	if custom := strings.TrimSpace(os.Getenv("VPNGATE_TUNNEL_HELPER")); custom != "" {
		if _, err := os.Stat(custom); err == nil {
			return "helper", custom
		}
	}
	if runtime.GOOS == "linux" {
		if ovpn, err := exec.LookPath("openvpn"); err == nil {
			if _, unshareErr := exec.LookPath("unshare"); unshareErr == nil {
				return "linux_netns", ovpn
			}
		}
	}
	return "", ""
}

func launchVPNGateSlotProcess(ctx context.Context, slotIdx int, srv VPNGateServer) (string, int, *exec.Cmd, error) {
	mode, binPath := findVPNGateHelperBinary()
	if mode == "" {
		return "", 0, nil, errors.New("vpngate OpenVPN tunnel helper not installed (set VPNGATE_TUNNEL_HELPER or run on Linux with openvpn + unshare)")
	}
	port, err := allocateLocalPort()
	if err != nil {
		return "", 0, nil, err
	}
	slotDir := filepath.Join("vpngate", fmt.Sprintf("slot_%d", slotIdx))
	if absDir, absErr := filepath.Abs(slotDir); absErr == nil {
		slotDir = absDir
	}
	if err := os.MkdirAll(slotDir, 0o755); err != nil {
		return "", 0, nil, err
	}
	ovpnPath := filepath.Join(slotDir, "client.ovpn")
	sanitized := strings.TrimSpace(srv.OVPNConfig) + "\nconnect-retry-max 2\nhand-window 15\nresolv-retry 5\n"
	if err := os.WriteFile(ovpnPath, []byte(sanitized), 0o600); err != nil {
		return "", 0, nil, err
	}

	var cmd *exec.Cmd
	if mode == "helper" {
		cmd = exec.CommandContext(ctx, binPath, "--ovpn", ovpnPath, "--socks", fmt.Sprintf("127.0.0.1:%d", port))
	} else {
		// Linux isolated network namespace launcher using openvpn + microsocks/gost if available.
		proxyBin, pErr := exec.LookPath("microsocks")
		if pErr != nil {
			return "", 0, nil, errors.New("linux vpngate isolated mode requires microsocks alongside openvpn + unshare")
		}
		script := fmt.Sprintf("ip link set lo up && %q --config %q --daemon && sleep 3 && exec %q -i 127.0.0.1 -p %d", binPath, ovpnPath, proxyBin, port)
		cmd = exec.CommandContext(ctx, "unshare", "--net", "--map-root-user", "sh", "-c", script)
	}
	if err := cmd.Start(); err != nil {
		return "", 0, nil, err
	}
	proxyURL := fmt.Sprintf("socks5://127.0.0.1:%d", port)
	// Wait up to 15s for the local SOCKS5 port to begin accepting connections.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			_ = cmd.Process.Kill()
			return "", 0, nil, ctx.Err()
		}
		conn, dErr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 400*time.Millisecond)
		if dErr == nil {
			_ = conn.Close()
			return proxyURL, port, cmd, nil
		}
		time.Sleep(350 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return "", 0, nil, fmt.Errorf("vpngate slot %d (%s) did not open local SOCKS5 port %d within timeout", slotIdx, srv.IP, port)
}

func probeVPNGateSlotLatency(ctx context.Context, proxyURL string) (int64, string, error) {
	ip, latency, limited, err := probeTunnelEgressTargets(ctx, proxyURL, tunnelEgressProbeTargets)
	if limited != nil {
		return 0, "", fmt.Errorf("egress probe rate limited (HTTP 429, retry after %ds)", limited.Seconds)
	}
	if err != nil {
		return 0, "", err
	}
	if ip == "" {
		return 0, "", errors.New("egress probe returned an invalid address")
	}
	return latency, ip, nil
}

func parseVPNGateProbeEgressIP(body []byte) (string, error) {
	var payload struct {
		IP string `json:"ip"`
	}
	if err := common.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("parse egress probe response: %w", err)
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(payload.IP))
	if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsMulticast() || ip.IsUnspecified() {
		return "", errors.New("egress probe returned an invalid public IP")
	}
	return ip.Unmap().String(), nil
}

// Start registers channelID as an active consumer and boots the scheduled
// 10-minute server list refresher, pre-warmed slot pool, and health watchdog.
func (m *VPNGateManager) Start(channelID int) {
	m.mu.Lock()
	if channelID > 0 {
		m.activeChannels[channelID] = true
	}
	if m.running {
		m.mu.Unlock()
		return
	}
	m.running = true
	m.stopped = false
	stopCh := make(chan struct{})
	m.stopCh = stopCh
	ctx, cancel := context.WithCancel(context.Background())
	m.runCancel = cancel
	m.mu.Unlock()

	go m.runLoop(ctx, stopCh)
}

// StopChannel removes channelID from active consumers and stops the shared pool
// when no channels remain subscribed.
func (m *VPNGateManager) StopChannel(channelID int) {
	m.mu.Lock()
	delete(m.activeChannels, channelID)
	if len(m.activeChannels) > 0 || !m.running {
		m.mu.Unlock()
		return
	}
	m.running = false
	m.stopped = true
	if m.runCancel != nil {
		m.runCancel()
		m.runCancel = nil
	}
	stopCh := m.stopCh
	m.stopCh = nil
	slotsCopy := make([]*vpngateTunnelSlot, 0, len(m.slots))
	for _, s := range m.slots {
		slotsCopy = append(slotsCopy, s)
	}
	m.slots = map[int]*vpngateTunnelSlot{}
	m.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	// Close tunnels asynchronously so HTTP Clear/Stop returns immediately without waiting on remote handshakes.
	go func(toStop []*vpngateTunnelSlot) {
		for _, s := range toStop {
			stopVPNGateSlot(s)
		}
	}(slotsCopy)
}

func stopVPNGateSlot(s *vpngateTunnelSlot) {
	if s == nil {
		return
	}
	if s.proxyURL != "" {
		CloseEmbeddedVPNGateSlot(s.proxyURL)
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
}

func (m *VPNGateManager) runLoop(ctx context.Context, stopCh chan struct{}) {
	_ = m.RefreshServerList(ctx)
	if ctx.Err() != nil {
		return
	}
	m.EnsureWarmSlots()

	refreshTicker := time.NewTicker(vpngateRefreshInterval)
	watchdogTicker := time.NewTicker(vpngateWatchdogInterval)
	defer refreshTicker.Stop()
	defer watchdogTicker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-refreshTicker.C:
			_ = m.RefreshServerList(ctx)
			if ctx.Err() != nil {
				return
			}
			m.EnsureWarmSlots()
		case <-watchdogTicker.C:
			m.RunHealthWatchdog(ctx)
		}
	}
}

// RefreshServerList downloads the latest VPNGate CSV list and updates selection tiers.
func (m *VPNGateManager) RefreshServerList(ctx context.Context) error {
	m.mu.Lock()
	fetcher := m.fetcher
	target := m.targetSlots
	m.mu.Unlock()

	servers, err := fetcher(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		m.lastError = err.Error()
		return err
	}
	m.servers = servers
	m.lastRefreshedAt = time.Now()
	m.lastError = ""
	_, lowCount, maxSess := SelectVPNGateCandidates(servers, target, nil)
	m.lowSessionCandidates = lowCount
	m.expandedMaxSessions = maxSess

	// Evict stale triedIPs older than 30 minutes so recycled servers can be re-evaluated.
	cutoff := time.Now().Add(-30 * time.Minute)
	for ip, ts := range m.triedIPs {
		if ts.Before(cutoff) {
			delete(m.triedIPs, ip)
		}
	}
	return nil
}

// EnsureWarmSlots launches concurrent slots up to targetSlots without disturbing healthy ones.
func (m *VPNGateManager) EnsureWarmSlots() {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return
	}
	target := m.targetSlots
	usedIPs := m.currentSlotIPsLocked()
	missingIndices := make([]int, 0, target)
	for idx := 0; idx < target; idx++ {
		slot, ok := m.slots[idx]
		if !ok || slot == nil || slot.status == "error" || slot.status == "degraded" {
			missingIndices = append(missingIndices, idx)
			continue
		}
		// A slot that has been warming for too long is stuck in a slow or
		// dead relay handshake. Recycle it instead of letting one index block
		// the pool until all retry attempts are exhausted.
		if slot.status == "warming" && time.Since(slot.startedAt) > 50*time.Second {
			missingIndices = append(missingIndices, idx)
		}
	}
	if len(missingIndices) == 0 || len(m.servers) == 0 {
		m.mu.Unlock()
		return
	}
	// Exclude both currently mounted IPs and recently failed/tried IPs first so
	// broken relays do not keep getting re-picked while healthy servers remain untried.
	excludeIPs := make(map[string]bool, len(usedIPs)+len(m.triedIPs))
	for ip := range usedIPs {
		excludeIPs[ip] = true
	}
	for ip := range m.triedIPs {
		excludeIPs[ip] = true
	}
	candidates, lowCount, maxSess := SelectVPNGateCandidates(m.servers, len(missingIndices), excludeIPs)
	if len(candidates) < len(missingIndices) {
		// If untried candidates are exhausted, recycle excluding only currently active/warming slots.
		activeOnly := map[string]bool{}
		for _, s := range m.slots {
			if s != nil && (s.status == "connected" || s.status == "warming") && s.server.IP != "" {
				activeOnly[s.server.IP] = true
			}
		}
		more, lc2, ms2 := SelectVPNGateCandidates(m.servers, len(missingIndices), activeOnly)
		seen := make(map[string]bool, len(candidates))
		for _, c := range candidates {
			seen[c.IP] = true
		}
		for _, c := range more {
			if !seen[c.IP] {
				candidates = append(candidates, c)
				seen[c.IP] = true
				if len(candidates) >= len(missingIndices) {
					break
				}
			}
		}
		if lowCount == 0 {
			lowCount = lc2
		}
		if ms2 > maxSess {
			maxSess = ms2
		}
	}
	m.lowSessionCandidates = lowCount
	m.expandedMaxSessions = maxSess
	if len(candidates) == 0 {
		m.mu.Unlock()
		return
	}
	// Launch missing slots asynchronously so all ports warm up in parallel.
	assignments := make([]struct {
		ctx       context.Context
		slot, old *vpngateTunnelSlot
	}, 0, len(missingIndices))
	for i, idx := range missingIndices {
		if i >= len(candidates) {
			break
		}
		srv := candidates[i]
		m.triedIPs[srv.IP] = time.Now()
		ctx, slot, old := m.reserveSlotLocked(idx, srv)
		assignments = append(assignments, struct {
			ctx       context.Context
			slot, old *vpngateTunnelSlot
		}{ctx: ctx, slot: slot, old: old})
	}
	m.mu.Unlock()

	for _, a := range assignments {
		go m.launchSlot(a.ctx, a.slot, a.old)
	}
}

func (m *VPNGateManager) currentSlotIPsLocked() map[string]bool {
	out := make(map[string]bool, len(m.slots))
	for _, s := range m.slots {
		if s != nil && s.server.IP != "" {
			out[s.server.IP] = true
		}
	}
	return out
}

func (m *VPNGateManager) startSlot(slotIdx int, srv VPNGateServer) *vpngateTunnelSlot {
	m.mu.Lock()
	ctx, slot, old := m.reserveSlotLocked(slotIdx, srv)
	m.mu.Unlock()
	return m.launchSlot(ctx, slot, old)
}

// reserveSlotLocked publishes warming state before asynchronous launch, so
// concurrent refill and replacement requests cannot start the same index twice.
func (m *VPNGateManager) reserveSlotLocked(slotIdx int, srv VPNGateServer) (context.Context, *vpngateTunnelSlot, *vpngateTunnelSlot) {
	ctx, cancel := context.WithCancel(context.Background())
	slot := &vpngateTunnelSlot{
		index:     slotIdx,
		server:    srv,
		status:    "warming",
		latencyMs: int64(srv.Ping),
		startedAt: time.Now(),
		cancel:    cancel,
		readyCh:   make(chan struct{}),
	}

	if m.stopped {
		cancel()
		return ctx, slot, nil
	}
	old := m.slots[slotIdx]
	m.slots[slotIdx] = slot
	return ctx, slot, old
}

func (m *VPNGateManager) launchSlot(ctx context.Context, slot, old *vpngateTunnelSlot) *vpngateTunnelSlot {
	slotIdx, srv, cancel := slot.index, slot.server, slot.cancel
	m.mu.Lock()
	current := m.slots[slotIdx] == slot
	launcher := m.launcher
	m.mu.Unlock()
	if old != nil {
		stopVPNGateSlot(old)
	}
	if !current || ctx.Err() != nil {
		cancel()
		slot.onceReady.Do(func() { close(slot.readyCh) })
		return slot
	}

	var (
		proxyURL string
		port     int
		cmd      *exec.Cmd
		err      error
	)
	currentSrv := srv
	m.mu.Lock()
	maxSlotAttempts := len(m.servers)
	m.mu.Unlock()
	if maxSlotAttempts > vpngateMaxLaunchAttempts {
		maxSlotAttempts = vpngateMaxLaunchAttempts
	}
	if maxSlotAttempts < 1 {
		maxSlotAttempts = 1
	}
	for attempt := 0; attempt < maxSlotAttempts; attempt++ {
		if ctx.Err() != nil {
			err = ctx.Err()
			break
		}
		proxyURL, port, cmd, err = launcher(ctx, slotIdx, currentSrv)
		if err == nil {
			// A completed OpenVPN handshake does not guarantee that the relay
			// forwards traffic: some VPNGate nodes accept the session and then
			// silently blackhole every packet. Probe through the new tunnel
			// before exposing it to callers, otherwise a slot reports
			// "connected" while every request through it times out.
			if m.prober != nil {
				probeCtx, probeCancel := context.WithTimeout(ctx, 8*time.Second)
				latency, egressIP, probeErr := m.prober(probeCtx, proxyURL)
				probeCancel()
				if probeErr == nil {
					m.mu.Lock()
					if m.slots[slotIdx] == slot {
						duplicateEgress := false
						for otherIndex, other := range m.slots {
							if egressIP != "" && otherIndex != slotIdx && other != nil && other.egressIP == egressIP && other.status != "error" {
								duplicateEgress = true
								break
							}
						}
						if duplicateEgress {
							err = fmt.Errorf("duplicate observed VPNGate egress IP %s", egressIP)
						} else {
							slot.egressIP = egressIP
							slot.latencyMs = latency
							slot.lastProbed = time.Now()
						}
					}
					m.mu.Unlock()
					if err == nil {
						break
					}
					if cmd != nil && cmd.Process != nil {
						_ = cmd.Process.Kill()
					}
					CloseEmbeddedVPNGateSlot(proxyURL)
					proxyURL = ""
				} else {
					err = fmt.Errorf("traffic probe failed: %w", probeErr)
					if cmd != nil && cmd.Process != nil {
						_ = cmd.Process.Kill()
					}
					CloseEmbeddedVPNGateSlot(proxyURL)
					proxyURL = ""
				}
			} else {
				m.mu.Lock()
				if m.slots[slotIdx] == slot {
					slot.lastProbed = time.Now()
				}
				m.mu.Unlock()
				break
			}
		}
		if attempt+1 >= maxSlotAttempts || ctx.Err() != nil {
			break
		}
		// Pick a fresh untried backup relay immediately so dead/incompatible nodes don't leave slots at 0.
		m.mu.Lock()
		if m.slots[slotIdx] != slot {
			m.mu.Unlock()
			break
		}
		exclude := m.currentSlotIPsLocked()
		for ip := range m.triedIPs {
			exclude[ip] = true
		}
		exclude[currentSrv.IP] = true
		nextCandidates, _, _ := SelectVPNGateCandidates(m.servers, 1, exclude)
		if len(nextCandidates) == 0 {
			m.mu.Unlock()
			break
		}
		currentSrv = nextCandidates[0]
		m.triedIPs[currentSrv.IP] = time.Now()
		slot.server = currentSrv
		slot.latencyMs = int64(currentSrv.Ping)
		m.mu.Unlock()
	}

	m.mu.Lock()
	if m.slots[slotIdx] != slot {
		m.mu.Unlock()
		cancel()
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		if proxyURL != "" {
			CloseEmbeddedVPNGateSlot(proxyURL)
		}
		slot.onceReady.Do(func() { close(slot.readyCh) })
		return slot
	}
	if err != nil {
		slot.status = "error"
		slot.lastError = err.Error()
		m.lastError = err.Error()
		cancel()
	} else {
		slot.server = currentSrv
		slot.proxyURL = proxyURL
		slot.port = port
		slot.cmd = cmd
		slot.status = "connected"
		slot.lastError = ""
		slot.probeFailures = 0
		slot.reportFails = 0
		slot.replacing = false
		if slot.latencyMs <= 0 {
			slot.latencyMs = 150
		}
	}
	m.mu.Unlock()
	slot.onceReady.Do(func() { close(slot.readyCh) })
	return slot
}

// RunHealthWatchdog probes each connected slot and replaces ONLY degraded or dead
// ports with fresh servers from the latest 10-minute server list.
func (m *VPNGateManager) RunHealthWatchdog(ctx context.Context) {
	m.mu.Lock()
	if m.stopped || ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	prober := m.prober
	maxLatency := m.maxLatencyMs
	noServers := len(m.servers) == 0
	snapshot := make([]*vpngateTunnelSlot, 0, len(m.slots))
	hasMissingOrErrored := len(m.slots) < m.targetSlots
	for _, s := range m.slots {
		if s == nil || s.status == "error" || s.status == "degraded" {
			hasMissingOrErrored = true
			continue
		}
		if s.status == "warming" && time.Since(s.startedAt) > 50*time.Second {
			// A stuck warming slot must be recycled instead of blocking an
			// index forever while the rest of the pool looks healthy.
			hasMissingOrErrored = true
			continue
		}
		if s.status == "connected" && s.proxyURL != "" && !s.replacing {
			snapshot = append(snapshot, s)
		}
	}
	m.mu.Unlock()

	// If initial feed fetch failed (0 candidates), retry immediately on each watchdog tick
	// instead of leaving the pool stuck at 0 / 24 (0 candidates) for 10 minutes.
	if noServers {
		_ = m.RefreshServerList(ctx)
		hasMissingOrErrored = true
	}

	if hasMissingOrErrored {
		m.EnsureWarmSlots()
	}

	var replaceMu sync.Mutex
	replacements := 0
	tryReplace := func(slot *vpngateTunnelSlot, reason string) {
		replaceMu.Lock()
		if replacements >= vpngateMaxReplacementsPerWatchdog {
			replaceMu.Unlock()
			return
		}
		replacements++
		replaceMu.Unlock()
		m.replaceSlot(slot.index, reason, slot)
	}
	for start := 0; start < len(snapshot); start += vpngateMaxConcurrentProbes {
		end := start + vpngateMaxConcurrentProbes
		if end > len(snapshot) {
			end = len(snapshot)
		}
		var wg sync.WaitGroup
		for _, s := range snapshot[start:end] {
			wg.Add(1)
			go func(slot *vpngateTunnelSlot) {
				defer wg.Done()
				// Slots that just passed the start-up traffic probe get a grace
				// window: the first HTTPS probe through a cold tunnel is slow even
				// on healthy long-haul relays, and degrading them immediately
				// caused the pool to churn forever.
				m.mu.Lock()
				recentlyProbed := !slot.lastProbed.IsZero() && time.Since(slot.lastProbed) < 60*time.Second
				m.mu.Unlock()
				if recentlyProbed {
					return
				}
				probeCtx, cancel := context.WithTimeout(ctx, time.Duration(maxLatency+1000)*time.Millisecond)
				defer cancel()
				lat, egressIP, err := prober(probeCtx, slot.proxyURL)
				if err != nil {
					// One probe timeout on a long-haul relay is common; require two
					// consecutive errors before replacing a slot. This keeps the
					// observed connected count stable instead of churning several
					// slots on a transient network hiccup.
					replace := false
					m.mu.Lock()
					if m.slots[slot.index] == slot && !slot.replacing {
						slot.lastError = err.Error()
						slot.probeFailures++
						if slot.probeFailures >= 2 {
							replace = true
						}
					}
					m.mu.Unlock()
					if replace {
						tryReplace(slot, err.Error())
					}
					return
				}
				if lat > maxLatency {
					replace := false
					m.mu.Lock()
					if m.slots[slot.index] == slot && !slot.replacing {
						slot.lastError = fmt.Sprintf("latency %dms exceeded threshold %dms", lat, maxLatency)
						slot.probeFailures++
						if slot.probeFailures >= vpngateSlotFailureThreshold {
							replace = true
						}
					}
					m.mu.Unlock()
					if replace {
						tryReplace(slot, "latency threshold exceeded")
					}
					return
				}
				duplicateEgress := false
				m.mu.Lock()
				if m.slots[slot.index] == slot {
					for otherIndex, other := range m.slots {
						if egressIP != "" && otherIndex != slot.index && other != nil && other.egressIP == egressIP && other.status != "error" {
							duplicateEgress = true
							break
						}
					}
					if !duplicateEgress {
						slot.egressIP = egressIP
						slot.latencyMs = lat
						slot.lastProbed = time.Now()
						slot.probeFailures = 0
						slot.reportFails = 0
						slot.lastError = ""
					}
				}
				m.mu.Unlock()
				if duplicateEgress {
					tryReplace(slot, "duplicate observed egress IP")
					return
				}
				probe429Ctx, cancel429 := context.WithTimeout(ctx, 8*time.Second)
				channelID, deadline := m.probeActiveChannels429(probe429Ctx, slot.proxyURL)
				cancel429()
				if channelID > 0 && !deadline.IsZero() {
					recordProxyDeadline(slot.proxyURL, channelID, deadline)
					m.mu.Lock()
					if m.slots[slot.index] == slot {
						slot.lastError = fmt.Sprintf("Anonymous channel #%d probe returned HTTP 429", channelID)
					}
					m.mu.Unlock()
					tryReplace(slot, "upstream 429")
				}
			}(s)
		}
		wg.Wait()
	}
}

// ReplaceSlot replaces ONLY the single degraded/dead slot index with a fresh
// server from the current server list without disturbing other healthy slots.
func (m *VPNGateManager) ReplaceSlot(slotIdx int, reason string) *vpngateTunnelSlot {
	return m.replaceSlot(slotIdx, reason, nil)
}

// replaceSlot ignores failures from a previous occupant of this slot index.
func (m *VPNGateManager) replaceSlot(slotIdx int, reason string, expected *vpngateTunnelSlot) *vpngateTunnelSlot {
	m.mu.Lock()
	cur := m.slots[slotIdx]
	if m.stopped || (expected != nil && cur != expected) || (cur != nil && (cur.replacing || (cur.status == "warming" && time.Since(cur.startedAt) < 50*time.Second))) {
		m.mu.Unlock()
		return cur
	}
	if cur != nil {
		cur.replacing = true
	}
	exclude := m.currentSlotIPsLocked()
	if cur != nil {
		exclude[cur.server.IP] = true
	}
	for ip := range m.triedIPs {
		exclude[ip] = true
	}
	candidates, _, _ := SelectVPNGateCandidates(m.servers, 1, exclude)
	if len(candidates) == 0 {
		// Allow recycling servers not currently held by another slot (or by
		// another concurrent replacement), keeping the failed slot's own server
		// excluded so a dead relay is not immediately reused.
		activeOnly := map[string]bool{}
		if cur != nil && cur.server.IP != "" {
			activeOnly[cur.server.IP] = true
		}
		for idx, s := range m.slots {
			if idx != slotIdx && s != nil && s.status != "error" && s.server.IP != "" {
				activeOnly[s.server.IP] = true
			}
		}
		candidates, _, _ = SelectVPNGateCandidates(m.servers, 1, activeOnly)
	}
	if len(candidates) == 0 {
		if cur != nil {
			cur.replacing = false
		}
		m.mu.Unlock()
		return nil
	}
	if cur != nil {
		// Only mark the old slot degraded once a replacement candidate is
		// available; otherwise the pool permanently loses a live slot.
		cur.status = "degraded"
		cur.lastError = reason
		cur.replacing = false
	}
	nextSrv := candidates[0]
	m.triedIPs[nextSrv.IP] = time.Now()
	ctx, slot, old := m.reserveSlotLocked(slotIdx, nextSrv)
	m.mu.Unlock()

	return m.launchSlot(ctx, slot, old)
}

// AcquireTunnel selects the best healthy warm VPNGate port using weighted
// least-inflight + least-sessions + lowest-latency load balancing.
func (m *VPNGateManager) AcquireTunnel(excludeProxies map[string]bool) (*UnifiedTunnelSelection, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var best *vpngateTunnelSlot
	bestScore := math.MaxFloat64

	for _, slot := range m.slots {
		if slot == nil || slot.status != "connected" || slot.proxyURL == "" {
			continue
		}
		// A slot is usable only after its traffic probe has passed. The
		// connected state alone only describes the VPN handshake and is not
		// evidence that relay traffic can leave the tunnel.
		if slot.lastProbed.IsZero() || slot.egressIP == "" || slot.inflight >= vpngateMaxInflightPerSlot {
			continue
		}
		if excludeProxies != nil && excludeProxies[slot.proxyURL] {
			continue
		}
		if IsProxyRateLimited(slot.proxyURL) {
			continue
		}
		if m.maxLatencyMs > 0 && slot.latencyMs > m.maxLatencyMs {
			continue
		}
		score := float64(slot.inflight)*1000.0 + float64(slot.server.NumVpnSessions)*25.0 + float64(slot.latencyMs)*0.2
		if best == nil || score < bestScore || (score == bestScore && slot.lastUsedAt.Before(best.lastUsedAt)) {
			best = slot
			bestScore = score
		}
	}
	if best == nil {
		return nil, false
	}
	best.inflight++
	best.lastUsedAt = time.Now()
	chosenSlot := best
	proxyURL := best.proxyURL
	sel := &UnifiedTunnelSelection{
		ProxyURL:  proxyURL,
		Provider:  "vpngate",
		EgressIP:  best.egressIP,
		Country:   best.server.CountryShort,
		Sessions:  best.server.NumVpnSessions,
		SlotIndex: best.index,
	}
	var releaseOnce sync.Once
	sel.Release = func() {
		releaseOnce.Do(func() {
			m.mu.Lock()
			if chosenSlot.inflight > 0 {
				chosenSlot.inflight--
			}
			m.mu.Unlock()
		})
	}
	return sel, true
}

// HasUntestedServers reports whether the latest server list still has servers
// not currently mounted on a warm slot and not tried recently.
func (m *VPNGateManager) HasUntestedServers() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	used := m.currentSlotIPsLocked()
	for _, s := range m.servers {
		if !used[s.IP] {
			if _, tried := m.triedIPs[s.IP]; !tried {
				return true
			}
		}
	}
	return false
}

// SpinUpFreshUntestedTunnel opens a fresh VPNGate tunnel from untested servers
// in the latest list (used when Psiphon fails and untested VPNGate servers remain).
func (m *VPNGateManager) SpinUpFreshUntestedTunnel(excludeProxies map[string]bool) (*UnifiedTunnelSelection, bool) {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return nil, false
	}
	excludeIPs := m.currentSlotIPsLocked()
	for ip := range m.triedIPs {
		excludeIPs[ip] = true
	}
	candidates, _, _ := SelectVPNGateCandidates(m.servers, 1, excludeIPs)
	if len(candidates) == 0 {
		m.mu.Unlock()
		return nil, false
	}
	srv := candidates[0]

	// Pick an empty, unhealthy, cooled, or explicitly excluded slot, but never
	// tear down a slot while a request still holds a capacity lease.
	slotIdx := -1
	for i := 0; i < m.targetSlots; i++ {
		s := m.slots[i]
		if s == nil || (s.inflight == 0 && s.status != "warming" && (s.status != "connected" || IsProxyRateLimited(s.proxyURL) || (excludeProxies != nil && excludeProxies[s.proxyURL]))) {
			slotIdx = i
			break
		}
	}
	if slotIdx < 0 {
		m.mu.Unlock()
		return nil, false
	}
	m.triedIPs[srv.IP] = time.Now()
	ctx, slot, old := m.reserveSlotLocked(slotIdx, srv)
	m.mu.Unlock()

	m.launchSlot(ctx, slot, old)
	select {
	case <-slot.readyCh:
	case <-time.After(vpngateSlotConnectTimeout):
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.slots[slot.index] != slot || slot.status != "connected" || slot.proxyURL == "" || (excludeProxies != nil && excludeProxies[slot.proxyURL]) {
		return nil, false
	}
	if slot.lastProbed.IsZero() || slot.egressIP == "" || slot.inflight >= vpngateMaxInflightPerSlot {
		return nil, false
	}
	slot.inflight++
	slot.lastUsedAt = time.Now()
	var releaseOnce sync.Once
	return &UnifiedTunnelSelection{
		ProxyURL:  slot.proxyURL,
		Provider:  "vpngate",
		EgressIP:  slot.egressIP,
		Country:   slot.server.CountryShort,
		Sessions:  slot.server.NumVpnSessions,
		SlotIndex: slot.index,
		Release: func() {
			releaseOnce.Do(func() {
				m.mu.Lock()
				if slot.inflight > 0 {
					slot.inflight--
				}
				m.mu.Unlock()
			})
		},
	}, true
}

// ReportFailure records a relay failure on one VPNGate slot and replaces the
// slot only after consecutive failures inside a short window. A single failed
// request already excludes the slot for that request; replacing it immediately
// made the pool rotate on every transient relay hiccup.
func (m *VPNGateManager) ReportFailure(proxyURL string, reason string) {
	trimmed := strings.TrimSpace(proxyURL)
	if trimmed == "" {
		return
	}
	m.mu.Lock()
	var target *vpngateTunnelSlot
	shouldReplace := false
	now := time.Now()
	for _, s := range m.slots {
		if s == nil || s.proxyURL != trimmed || s.replacing {
			continue
		}
		if s.lastFailedAt.IsZero() || now.Sub(s.lastFailedAt) > vpngateSlotFailureWindow {
			s.reportFails = 0
		}
		s.reportFails++
		s.lastFailedAt = now
		target = s
		shouldReplace = s.reportFails >= vpngateSlotFailureThreshold
		break
	}
	m.mu.Unlock()
	if shouldReplace {
		go m.replaceSlot(target.index, reason, target)
	}
}

// Status returns a snapshot of the live VPNGate multi-tunnel pool.
func (m *VPNGateManager) Status() VPNGatePoolStatus {
	m.mu.Lock()
	defer m.mu.Unlock()

	st := VPNGatePoolStatus{
		Running:              m.running,
		TargetSlots:          m.targetSlots,
		TotalCandidates:      len(m.servers),
		LowSessionCandidates: m.lowSessionCandidates,
		ExpandedMaxSessions:  m.expandedMaxSessions,
		LastError:            m.lastError,
	}
	if !m.lastRefreshedAt.IsZero() {
		st.LastRefreshedAt = m.lastRefreshedAt.Unix()
	}
	keys := make([]int, 0, len(m.slots))
	for k := range m.slots {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		s := m.slots[k]
		if s == nil {
			continue
		}
		switch s.status {
		case "connected":
			if s.lastProbed.IsZero() || s.egressIP == "" || IsProxyRateLimited(s.proxyURL) {
				break
			}
			st.ActiveSlots++
		case "warming":
			st.WarmingSlots++
		}
		latency := int64(0)
		if s.status == "connected" && !s.lastProbed.IsZero() {
			latency = s.latencyMs
		}
		st.Slots = append(st.Slots, VPNGateSlotSummary{
			SlotIndex:   s.index,
			ProxyURL:    s.proxyURL,
			HostName:    s.server.HostName,
			IP:          s.server.IP,
			EgressIP:    s.egressIP,
			Country:     s.server.CountryShort,
			Sessions:    s.server.NumVpnSessions,
			LatencyMs:   latency,
			Inflight:    s.inflight,
			Status:      s.status,
			CooldownSec: ProxyCooldownSeconds(s.proxyURL),
			LastError:   s.lastError,
		})
	}
	sort.SliceStable(st.Slots, func(i, j int) bool {
		a, b := st.Slots[i], st.Slots[j]
		if (a.LatencyMs > 0) != (b.LatencyMs > 0) {
			return a.LatencyMs > 0
		}
		if a.LatencyMs != b.LatencyMs {
			return a.LatencyMs < b.LatencyMs
		}
		return a.SlotIndex < b.SlotIndex
	})
	if st.ActiveSlots > 0 {
		st.LastError = ""
	}
	return st
}

// --- Unified VPNGate + Psiphon Public Entrypoints ---

// GetVPNGatePoolStatus returns the live status of the global VPNGate warm tunnel pool.
func GetVPNGatePoolStatus() VPNGatePoolStatus {
	return defaultVPNGateManager.Status()
}

// ReportVPNGateTunnelFailure reports a dead/broken VPNGate port for single-port replacement.
func ReportVPNGateTunnelFailure(proxyURL string, reason string) {
	defaultVPNGateManager.ReportFailure(proxyURL, reason)
}

// RefreshVPNGateSlot forces an immediate isolated replacement of one slot index.
func RefreshVPNGateSlot(slotIdx int) VPNGatePoolStatus {
	if slotIdx >= 0 {
		go defaultVPNGateManager.ReplaceSlot(slotIdx, "manual refresh")
	}
	return defaultVPNGateManager.Status()
}

// RefreshVPNGatePoolFeed immediately re-fetches the VPNGate server list and fills missing slots.
func RefreshVPNGatePoolFeed(ctx context.Context) (VPNGatePoolStatus, error) {
	err := defaultVPNGateManager.RefreshServerList(ctx)
	defaultVPNGateManager.EnsureWarmSlots()
	return defaultVPNGateManager.Status(), err
}

// StartUnifiedTunnelForChannel enables the unified embedded VPNGate + Psiphon pool for a channel.
// Pure-Go embedded VPNGate starts immediately with zero external binaries; optional Psiphon warms in background.
func StartUnifiedTunnelForChannel(channelID int) (PsiphonRuntimeStatus, VPNGatePoolStatus, error) {
	if isUnifiedTunnelChannelDisabled(channelID) {
		return PsiphonRuntimeStatus{Enabled: true, Status: "channel_disabled", LastError: errUnifiedTunnelChannelDisabled.Error()},
			defaultVPNGateManager.Status(), errUnifiedTunnelChannelDisabled
	}
	defaultVPNGateManager.Start(channelID)
	_ = model.SetChannelPsiphon(channelID, true, "", "vpngate_active", "", "")

	// WARP warms in-process in parallel (no account/team login required; the
	// SDK registers a free device identity from code).
	warmWarpForChannel(channelID)

	// Runtime provisioning is automatic and asynchronous; it never delays the
	// embedded VPNGate pool or holds the global channel lifecycle mutex.
	warmPsiphonForChannel(channelID)
	return PsiphonRuntimeStatus{Enabled: true, Status: "starting"}, defaultVPNGateManager.Status(), nil
}

// StopUnifiedTunnelForChannel disables both VPNGate and Psiphon for a channel.
func StopUnifiedTunnelForChannel(channelID int) {
	StopWarpForChannel(channelID)
	StopPsiphonForChannel(channelID)
	defaultVPNGateManager.StopChannel(channelID)
}

// IsUnifiedTunnelEnabledForChannel reports whether the unified VPNGate + Psiphon mode is enabled.
func IsUnifiedTunnelEnabledForChannel(channelID int) bool {
	if channelID <= 0 {
		return false
	}
	psiphonMu.Lock()
	if inst := psiphonInstances[channelID]; inst != nil {
		psiphonMu.Unlock()
		return true
	}
	psiphonMu.Unlock()
	return model.IsChannelPsiphonEnabled(channelID)
}

// AcquireUnifiedAnonTunnel selects an enabled Psiphon tunnel, a probed warm
// VPNGate slot, or a fresh probed slot, subject to cooldown and capacity.
func AcquireUnifiedAnonTunnel(channelID int, excludeProxies map[string]bool) (*UnifiedTunnelSelection, bool) {
	if !IsUnifiedTunnelEnabledForChannel(channelID) || isUnifiedTunnelChannelDisabled(channelID) {
		return nil, false
	}
	defaultVPNGateManager.Start(channelID)

	// The configured pool size does not establish the number of live tunnels
	// or distinct exits. Readiness comes from observed core notices.
	if psURL, ok := GetPsiphonProxyURL(channelID); ok && psURL != "" {
		if (excludeProxies == nil || !excludeProxies[psURL]) && !IsProxyRateLimited(psURL) {
			st := GetPsiphonStatus(channelID)
			return &UnifiedTunnelSelection{
				ProxyURL:  psURL,
				Provider:  "psiphon",
				EgressIP:  st.EgressIP,
				Country:   st.Region,
				SlotIndex: -1,
				Release:   func() {},
			}, true
		}
	}

	// Priority 2: managed Cloudflare WARP tunnel (userspace WireGuard).
	if warpURL, ok := GetWarpProxyURL(channelID); ok && warpURL != "" {
		if (excludeProxies == nil || !excludeProxies[warpURL]) && !IsProxyRateLimited(warpURL) {
			st := GetWarpStatus(channelID)
			return &UnifiedTunnelSelection{
				ProxyURL:  warpURL,
				Provider:  "warp",
				EgressIP:  st.EgressIP,
				SlotIndex: -1,
				Release:   func() {},
			}, true
		}
	}

	// Priority 3: Active healthy warm VPNGate pool as backup.
	if sel, ok := defaultVPNGateManager.AcquireTunnel(excludeProxies); ok {
		return sel, true
	}

	// Priority 4: No warm VPNGate slot yet -> spin up a fresh untested server.
	if defaultVPNGateManager.HasUntestedServers() {
		if sel, ok := defaultVPNGateManager.SpinUpFreshUntestedTunnel(excludeProxies); ok {
			return sel, true
		}
	}

	return nil, false
}

// RotateUnifiedAnonTunnel obtains the next distinct exit after a transport error.
//  1. Rotate Psiphon to a new egress region/IP (primary provider).
//  2. Fall back to an already warmed healthy VPNGate tunnel.
//  3. Spin up a fresh untested VPNGate server when the warm pool is empty.
func RotateUnifiedAnonTunnel(channelID int, excludeProxies map[string]bool, failedProxyURL string) (*UnifiedTunnelSelection, error) {
	nextPsiphon, psErr := RotatePsiphonForChannel(channelID, failedProxyURL)
	if psErr == nil && nextPsiphon != "" {
		st := GetPsiphonStatus(channelID)
		return &UnifiedTunnelSelection{
			ProxyURL:  nextPsiphon,
			Provider:  "psiphon",
			EgressIP:  st.EgressIP,
			Country:   st.Region,
			SlotIndex: -1,
			Release:   func() {},
		}, nil
	}

	if warpURL, ok := GetWarpProxyURL(channelID); ok && warpURL != "" {
		if failedProxyURL == "" || strings.TrimSpace(failedProxyURL) == warpURL {
			if rotated, err := RotateWarpForChannel(channelID); err == nil && rotated != "" {
				st := GetWarpStatus(channelID)
				return &UnifiedTunnelSelection{
					ProxyURL:  rotated,
					Provider:  "warp",
					EgressIP:  st.EgressIP,
					SlotIndex: -1,
					Release:   func() {},
				}, nil
			}
		}
	}

	if sel, ok := AcquireUnifiedAnonTunnel(channelID, excludeProxies); ok {
		return sel, nil
	}
	if psErr != nil {
		return nil, psErr
	}
	return nil, errors.New("no healthy Psiphon, WARP or VPNGate exit available")
}
