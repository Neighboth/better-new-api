package service

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// Public inventory feeds keep the proxy pool supplied with maintained lists.
// A GitHub source only contributes when its own file was committed within
// proxySourceFreshnessWindow, so an abandoned repository can never keep
// feeding dead proxies. Live API sources have no history to check, so they
// are validated by parsing instead and cooled down after repeated failures.
const (
	proxySourceRefreshInterval = time.Hour
	proxySourceInitialDelay    = time.Minute
	proxySourceFreshnessWindow = 72 * time.Hour
	proxySourceMaxConcurrency  = 4
	proxySourceMaxPerSource    = 500
	proxySourceMaxTotal        = 4000
	proxySourceMaxBytes        = 4 << 20
	proxySourceFetchTimeout    = 25 * time.Second
	proxySourceFailureLimit    = 3
	proxySourceFailureCooldown = 6 * time.Hour
)

// ProxySourceFormat selects how a source body is decoded.
const (
	ProxySourceFormatList    = "list"
	ProxySourceFormatGeonode = "geonode"
)

// ProxySource is one public inventory feed. Feed is the GitHub commits Atom
// feed of the same file and acts as the freshness gate.
type ProxySource struct {
	Name   string
	URL    string
	Format string
	Feed   string
}

// githubProxySource derives the per-file commits feed of a raw GitHub URL so
// every GitHub list is gated by its own commit history.
func githubProxySource(name, rawURL string) ProxySource {
	return ProxySource{Name: name, URL: rawURL, Format: ProxySourceFormatList, Feed: githubCommitsFeedURL(rawURL)}
}

func githubCommitsFeedURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(parsed.Host, "raw.githubusercontent.com") {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(parts) < 4 {
		return ""
	}
	branchPath := strings.Join(parts[3:], "/")
	return "https://github.com/" + parts[0] + "/" + parts[1] + "/commits/" + parts[2] + "/" + branchPath + ".atom"
}

// DefaultProxySources is the built-in inventory: maintained public GitHub
// lists plus public proxy APIs outside GitHub. Every URL here was reachable
// when the list was written; a source that stops working is cooled down
// instead of blocking the rest of the sweep.
func DefaultProxySources() []ProxySource {
	return []ProxySource{
		githubProxySource("TheSpeedX/PROXY-List http", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/http.txt"),
		githubProxySource("TheSpeedX/PROXY-List socks4", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks4.txt"),
		githubProxySource("TheSpeedX/PROXY-List socks5", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks5.txt"),
		githubProxySource("monosans/proxy-list http", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/http.txt"),
		githubProxySource("monosans/proxy-list socks4", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks4.txt"),
		githubProxySource("monosans/proxy-list socks5", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks5.txt"),
		githubProxySource("proxifly/free-proxy-list http", "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/http/data.txt"),
		githubProxySource("proxifly/free-proxy-list https", "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/https/data.txt"),
		githubProxySource("proxifly/free-proxy-list socks4", "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/socks4/data.txt"),
		githubProxySource("proxifly/free-proxy-list socks5", "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/socks5/data.txt"),
		githubProxySource("jetkai/proxy-list http", "https://raw.githubusercontent.com/jetkai/proxy-list/master/online-proxies/txt/proxies-http.txt"),
		githubProxySource("jetkai/proxy-list https", "https://raw.githubusercontent.com/jetkai/proxy-list/master/online-proxies/txt/proxies-https.txt"),
		githubProxySource("jetkai/proxy-list socks4", "https://raw.githubusercontent.com/jetkai/proxy-list/master/online-proxies/txt/proxies-socks4.txt"),
		githubProxySource("jetkai/proxy-list socks5", "https://raw.githubusercontent.com/jetkai/proxy-list/master/online-proxies/txt/proxies-socks5.txt"),
		githubProxySource("roosterkid/openproxylist https", "https://raw.githubusercontent.com/roosterkid/openproxylist/master/HTTPS_RAW.txt"),
		githubProxySource("roosterkid/openproxylist socks4", "https://raw.githubusercontent.com/roosterkid/openproxylist/master/SOCKS4_RAW.txt"),
		githubProxySource("roosterkid/openproxylist socks5", "https://raw.githubusercontent.com/roosterkid/openproxylist/master/SOCKS5_RAW.txt"),
		githubProxySource("MuRongPIG/Proxy-Master http", "https://raw.githubusercontent.com/MuRongPIG/Proxy-Master/main/http.txt"),
		githubProxySource("MuRongPIG/Proxy-Master socks5", "https://raw.githubusercontent.com/MuRongPIG/Proxy-Master/main/socks5.txt"),
		{Name: "ProxyScrape http", URL: "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=http&timeout=10000&country=all&ssl=all&anonymity=all", Format: ProxySourceFormatList},
		{Name: "ProxyScrape socks5", URL: "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=socks5&timeout=10000&country=all", Format: ProxySourceFormatList},
		{Name: "Proxy List Download http", URL: "https://www.proxy-list.download/api/v1/get?type=http", Format: ProxySourceFormatList},
		{Name: "Proxy List Download socks5", URL: "https://www.proxy-list.download/api/v1/get?type=socks5", Format: ProxySourceFormatList},
		{Name: "Geonode http", URL: "https://proxylist.geonode.com/api/proxy-list?limit=500&page=1&sort_by=lastChecked&sort_type=desc&protocols=http", Format: ProxySourceFormatGeonode},
		{Name: "OpenProxyList http", URL: "https://api.openproxylist.xyz/http.txt", Format: ProxySourceFormatList},
	}
}

// ProxySourceRefreshResult is the audit summary of one sweep.
type ProxySourceRefreshResult struct {
	Sources    int      `json:"sources"`
	Fresh      int      `json:"fresh"`
	Stale      int      `json:"stale"`
	Failed     int      `json:"failed"`
	CooledDown int      `json:"cooled_down"`
	Candidates int      `json:"candidates"`
	Added      int      `json:"added"`
	Skipped    bool     `json:"skipped"`
	Errors     []string `json:"errors,omitempty"`
	StartedAt  int64    `json:"started_at"`
	FinishedAt int64    `json:"finished_at"`
}

type proxySourceOutcomeState int

const (
	proxySourceStateFresh proxySourceOutcomeState = iota
	proxySourceStateStale
	proxySourceStateFailed
	proxySourceStateCooledDown
	proxySourceStateAborted
)

type proxySourceOutcome struct {
	source  ProxySource
	state   proxySourceOutcomeState
	entries []string
	err     error
}

// proxySourceFetch is a test seam: unit tests never touch the network.
var proxySourceFetch = fetchProxySourceURL

// proxySourceInventory is the configured source list. Tests swap it to run a
// small fixture set instead of the public defaults.
var proxySourceInventory = DefaultProxySources

func fetchProxySourceURL(ctx context.Context, rawURL string) (int, []byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, proxySourceFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "new-api-proxy-inventory/1.0")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, proxySourceMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if len(body) > proxySourceMaxBytes {
		return resp.StatusCode, nil, errors.New("proxy source response exceeds the size limit")
	}
	return resp.StatusCode, body, nil
}

type proxySourceAtomFeed struct {
	Entries []struct {
		Updated string `xml:"updated"`
	} `xml:"entry"`
}

// proxySourceFresh reports whether the newest commit in the feed is inside
// the freshness window.
func proxySourceFresh(feed []byte, now time.Time) (bool, time.Time) {
	var parsed proxySourceAtomFeed
	if err := xml.Unmarshal(feed, &parsed); err != nil {
		return false, time.Time{}
	}
	var newest time.Time
	for _, entry := range parsed.Entries {
		commit, err := time.Parse(time.RFC3339, entry.Updated)
		if err != nil {
			continue
		}
		if commit.After(newest) {
			newest = commit
		}
	}
	if newest.IsZero() {
		return false, time.Time{}
	}
	return !newest.Before(now.Add(-proxySourceFreshnessWindow)), newest
}

// proxySourceFailure tracks consecutive failures so a dead endpoint is tried
// once per cooldown instead of on every sweep.
type proxySourceFailure struct {
	count int
	until time.Time
}

var proxySourceFailures = struct {
	sync.Mutex
	entries map[string]proxySourceFailure
}{entries: make(map[string]proxySourceFailure)}

func proxySourceCooledDown(name string, now time.Time) bool {
	proxySourceFailures.Lock()
	defer proxySourceFailures.Unlock()
	failure, ok := proxySourceFailures.entries[name]
	return ok && failure.count >= proxySourceFailureLimit && now.Before(failure.until)
}

func proxySourceRecordOutcome(name string, failed bool, now time.Time) {
	proxySourceFailures.Lock()
	defer proxySourceFailures.Unlock()
	if !failed {
		delete(proxySourceFailures.entries, name)
		return
	}
	failure := proxySourceFailures.entries[name]
	failure.count++
	if failure.count >= proxySourceFailureLimit {
		failure.until = now.Add(proxySourceFailureCooldown)
	}
	proxySourceFailures.entries[name] = failure
}

func loadProxySource(ctx context.Context, source ProxySource, now time.Time, aborted *atomic.Bool) proxySourceOutcome {
	if proxySourceCooledDown(source.Name, now) {
		return proxySourceOutcome{source: source, state: proxySourceStateCooledDown}
	}
	if source.Feed != "" {
		status, feed, err := proxySourceFetch(ctx, source.Feed)
		if err != nil || status != http.StatusOK {
			proxySourceRecordOutcome(source.Name, true, now)
			if err == nil {
				err = fmt.Errorf("commits feed returned HTTP %d", status)
			}
			return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: err}
		}
		if fresh, _ := proxySourceFresh(feed, now); !fresh {
			proxySourceRecordOutcome(source.Name, false, now)
			return proxySourceOutcome{source: source, state: proxySourceStateStale}
		}
	}
	status, body, err := proxySourceFetch(ctx, source.URL)
	if status == http.StatusTooManyRequests {
		aborted.Store(true)
	}
	if err != nil || status != http.StatusOK {
		proxySourceRecordOutcome(source.Name, true, now)
		if err == nil {
			err = fmt.Errorf("list returned HTTP %d", status)
		}
		return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: err}
	}
	entries := parseProxySource(source.Format, body)
	if len(entries) == 0 {
		proxySourceRecordOutcome(source.Name, true, now)
		return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: errors.New("no valid proxies in response")}
	}
	proxySourceRecordOutcome(source.Name, false, now)
	return proxySourceOutcome{source: source, state: proxySourceStateFresh, entries: entries}
}

// proxySourceTokenSeparators split the loose line formats public lists use:
// one entry per line, comma or semicolon separated values.
func proxySourceTokenSeparators(r rune) bool {
	return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\r'
}

func parseProxySource(format string, body []byte) []string {
	if format == ProxySourceFormatGeonode {
		return parseGeonodeProxySource(body)
	}
	seen := make(map[string]bool)
	entries := make([]string, 0, 512)
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		// A captive portal or an HTML error page is not a proxy list.
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "<") {
			continue
		}
		for _, token := range strings.FieldsFunc(line, proxySourceTokenSeparators) {
			normalized, ok := normalizeProxyURL(token)
			if !ok || seen[normalized] {
				continue
			}
			seen[normalized] = true
			entries = append(entries, normalized)
			if len(entries) >= proxySourceMaxPerSource {
				return entries
			}
		}
	}
	return entries
}

func parseGeonodeProxySource(body []byte) []string {
	var payload struct {
		Data []struct {
			IP        string   `json:"ip"`
			Port      any      `json:"port"`
			Protocols []string `json:"protocols"`
		} `json:"data"`
	}
	if err := common.Unmarshal(body, &payload); err != nil {
		return nil
	}
	seen := make(map[string]bool)
	entries := make([]string, 0, 512)
	for _, item := range payload.Data {
		var port string
		switch value := item.Port.(type) {
		case string:
			port = value
		case float64:
			port = strconv.Itoa(int(value))
		}
		if port == "" || item.IP == "" {
			continue
		}
		scheme := "http"
		if len(item.Protocols) > 0 && item.Protocols[0] != "" {
			scheme = item.Protocols[0]
		}
		normalized, ok := normalizeProxyURL(scheme + "://" + item.IP + ":" + port)
		if !ok || seen[normalized] {
			continue
		}
		seen[normalized] = true
		entries = append(entries, normalized)
		if len(entries) >= proxySourceMaxPerSource {
			break
		}
	}
	return entries
}

// normalizeProxyURL rewrites one list token into a proxy URL the relay can
// dial: bare ip:port, scheme://ip:port, ip:port:user:pass and bracketed IPv6
// are accepted, everything else is dropped.
func normalizeProxyURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	scheme := "http"
	if idx := strings.Index(raw, "://"); idx >= 0 {
		scheme = strings.ToLower(raw[:idx])
		raw = raw[idx+3:]
	}
	if idx := strings.IndexAny(raw, "/?#"); idx >= 0 {
		raw = raw[:idx]
	}
	switch scheme {
	case "http", "https", "socks4", "socks5", "socks5h":
	default:
		return "", false
	}
	if !strings.Contains(raw, "@") && strings.Count(raw, ":") == 3 {
		parts := strings.Split(raw, ":")
		if parts[0] != "" && parts[1] != "" {
			raw = parts[2] + ":" + parts[3] + "@" + parts[0] + ":" + parts[1]
		}
	}
	userinfo := ""
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		userinfo = raw[:at+1]
		raw = raw[at+1:]
	}
	host, port := "", ""
	if strings.HasPrefix(raw, "[") {
		end := strings.Index(raw, "]")
		if end < 0 || !strings.HasPrefix(raw[end+1:], ":") {
			return "", false
		}
		host, port = raw[:end+1], raw[end+2:]
	} else {
		parts := strings.Split(raw, ":")
		if len(parts) != 2 {
			return "", false
		}
		host, port = parts[0], parts[1]
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 || strings.TrimSpace(host) == "" {
		return "", false
	}
	return scheme + "://" + userinfo + host + ":" + strconv.Itoa(number), true
}

var proxySourceRefreshRunning atomic.Bool

var proxySourceLastResult = struct {
	sync.Mutex
	hasRun bool
	result ProxySourceRefreshResult
}{}

// LastProxySourceRefresh returns the most recent sweep summary.
func LastProxySourceRefresh() (ProxySourceRefreshResult, bool) {
	proxySourceLastResult.Lock()
	defer proxySourceLastResult.Unlock()
	return proxySourceLastResult.result, proxySourceLastResult.hasRun
}

// RefreshProxySources fetches every configured source with bounded
// concurrency, applies the freshness gate, deduplicates across sources and
// inserts the new proxies in batches.
func RefreshProxySources(ctx context.Context) ProxySourceRefreshResult {
	if !proxySourceRefreshRunning.CompareAndSwap(false, true) {
		now := time.Now().Unix()
		return ProxySourceRefreshResult{
			Skipped:    true,
			Errors:     []string{"another proxy source refresh is already running"},
			StartedAt:  now,
			FinishedAt: now,
		}
	}
	defer proxySourceRefreshRunning.Store(false)

	started := time.Now()
	result := ProxySourceRefreshResult{StartedAt: started.Unix()}
	sources := proxySourceInventory()
	result.Sources = len(sources)

	outcomes := make([]proxySourceOutcome, len(sources))
	semaphore := make(chan struct{}, proxySourceMaxConcurrency)
	var aborted atomic.Bool
	var wg sync.WaitGroup
	for index := range sources {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				outcomes[offset] = proxySourceOutcome{source: sources[offset], state: proxySourceStateFailed, err: ctx.Err()}
				return
			}
			if aborted.Load() {
				outcomes[offset] = proxySourceOutcome{source: sources[offset], state: proxySourceStateAborted}
				return
			}
			outcomes[offset] = loadProxySource(ctx, sources[offset], started, &aborted)
		}(index)
	}
	wg.Wait()

	seen := make(map[string]bool)
	queued := make([]model.ProxyPoolProxy, 0, proxySourceMaxPerSource)
	for index := range outcomes {
		outcome := &outcomes[index]
		switch outcome.state {
		case proxySourceStateFresh:
			result.Fresh++
		case proxySourceStateStale:
			result.Stale++
		case proxySourceStateCooledDown:
			result.CooledDown++
		case proxySourceStateAborted:
			result.Failed++
			result.Errors = append(result.Errors, outcome.source.Name+": aborted after a rate limit")
		case proxySourceStateFailed:
			result.Failed++
			result.Errors = append(result.Errors, outcome.source.Name+": "+outcome.err.Error())
			common.SysError("proxy source " + outcome.source.Name + " failed: " + outcome.err.Error())
		}
		for _, entry := range outcome.entries {
			if seen[entry] {
				continue
			}
			seen[entry] = true
			if len(queued) >= proxySourceMaxTotal {
				break
			}
			queued = append(queued, model.ProxyPoolProxy{
				Name:      outcome.source.Name,
				URL:       entry,
				ProxyType: "standard",
				Enabled:   true,
			})
		}
	}
	result.Candidates = len(queued)

	for start := 0; start < len(queued); start += proxySourceMaxPerSource {
		end := min(start+proxySourceMaxPerSource, len(queued))
		added, err := model.BatchCreateProxyPoolProxies(queued[start:end])
		if err != nil {
			result.Errors = append(result.Errors, "inventory insert failed: "+err.Error())
			common.SysError("proxy source inventory insert failed: " + err.Error())
			break
		}
		result.Added += added
	}

	result.FinishedAt = time.Now().Unix()
	model.RecordProxyPoolEvent(0, -1, 0, "", "source_refresh", fmt.Sprintf(
		"Public proxy refresh: %d sources, %d fresh, %d stale, %d failed, %d cooled down, %d candidates, %d new",
		result.Sources, result.Fresh, result.Stale, result.Failed, result.CooledDown, result.Candidates, result.Added))

	proxySourceLastResult.Lock()
	proxySourceLastResult.result, proxySourceLastResult.hasRun = result, true
	proxySourceLastResult.Unlock()
	return result
}

// ProxySourceRefreshEnabled reports whether the hourly sweep runs.
func ProxySourceRefreshEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return common.OptionMap["ProxySourceRefreshEnabled"] == "true"
}

func refreshProxySourceCycle(ctx context.Context) {
	if !ProxySourceRefreshEnabled() {
		return
	}
	result := RefreshProxySources(ctx)
	if len(result.Errors) > 0 {
		summary := strings.Join(result.Errors, "; ")
		if len(summary) > 500 {
			summary = summary[:500]
		}
		common.SysError("proxy source refresh incomplete: " + summary)
	}
}

// proxySourceTicks emits one tick after the initial delay and then one tick
// per refresh interval.
func proxySourceTicks(ctx context.Context) <-chan time.Time {
	ticks := make(chan time.Time)
	go func() {
		defer close(ticks)
		initial := time.NewTimer(proxySourceInitialDelay)
		interval := time.NewTicker(proxySourceRefreshInterval)
		defer initial.Stop()
		defer interval.Stop()
		for {
			var tick time.Time
			select {
			case <-ctx.Done():
				return
			case tick = <-initial.C:
			case tick = <-interval.C:
			}
			select {
			case ticks <- tick:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ticks
}

// runProxySourceRefreshLoop consumes ticks until the context ends. The tick
// channel is injected so the schedule can be exercised without real timers.
func runProxySourceRefreshLoop(ctx context.Context, ticks <-chan time.Time, refresh func(context.Context)) {
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
			refresh(ctx)
		}
	}
}

// StartProxySourceRefresh runs the hourly inventory sweep for the process
// lifetime.
func StartProxySourceRefresh() {
	ctx := context.Background()
	ticks := proxySourceTicks(ctx)
	go runProxySourceRefreshLoop(ctx, ticks, refreshProxySourceCycle)
}
