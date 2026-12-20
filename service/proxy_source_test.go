package service

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resetProxySourceState clears the shared failure and result bookkeeping so
// each test starts from a known state.
func resetProxySourceState(t *testing.T) {
	t.Helper()
	proxySourceFailures.Lock()
	previous := proxySourceFailures.entries
	proxySourceFailures.entries = make(map[string]proxySourceFailure)
	proxySourceFailures.Unlock()
	t.Cleanup(func() {
		proxySourceFailures.Lock()
		proxySourceFailures.entries = previous
		proxySourceFailures.Unlock()
		proxySourceLastResult.Lock()
		proxySourceLastResult.hasRun = false
		proxySourceLastResult.result = ProxySourceRefreshResult{}
		proxySourceLastResult.Unlock()
	})
}

func swapProxySourceFetch(t *testing.T, fake func(context.Context, string) (int, []byte, error)) {
	t.Helper()
	previous := proxySourceFetch
	proxySourceFetch = fake
	t.Cleanup(func() { proxySourceFetch = previous })
}

func swapProxySourceInventory(t *testing.T, sources []ProxySource) {
	t.Helper()
	previous := proxySourceInventory
	proxySourceInventory = func() []ProxySource { return sources }
	t.Cleanup(func() { proxySourceInventory = previous })
}

func atomFeed(updated time.Time) []byte {
	return []byte(`<feed><entry><updated>` + updated.UTC().Format(time.RFC3339) + `</updated></entry></feed>`)
}

func TestProxySourceFreshnessGateUsesNewestCommit(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		feed  []byte
		fresh bool
	}{
		{"committed an hour ago", atomFeed(now.Add(-time.Hour)), true},
		{"committed exactly at the window edge", atomFeed(now.Add(-proxySourceFreshnessWindow)), true},
		{"committed before the window", atomFeed(now.Add(-73 * time.Hour)), false},
		{"newest entry wins", []byte(`<feed><entry><updated>` + now.Add(-time.Hour).Format(time.RFC3339) +
			`</updated></entry><entry><updated>` + now.Add(-96*time.Hour).Format(time.RFC3339) + `</updated></entry></feed>`), true},
		{"malformed feed", []byte(`not xml at all`), false},
		{"feed without entries", []byte(`<feed></feed>`), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fresh, newest := proxySourceFresh(tc.feed, now)
			assert.Equal(t, tc.fresh, fresh)
			if tc.fresh {
				assert.False(t, newest.IsZero())
			}
		})
	}
}

func TestGitHubProxySourceDerivesPerFileCommitFeed(t *testing.T) {
	source := githubProxySource("fixture", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/http.txt")
	require.Equal(t, "https://github.com/TheSpeedX/PROXY-List/commits/master/http.txt.atom", source.Feed)

	nonGitHub := githubProxySource("fixture", "https://example.com/proxies.txt")
	assert.Empty(t, nonGitHub.Feed)

	truncated := githubProxySource("fixture", "https://raw.githubusercontent.com/only/one")
	assert.Empty(t, truncated.Feed)
}

func TestNormalizeProxyURLAcceptsOnlyDialableEntries(t *testing.T) {
	cases := []struct {
		raw    string
		want   string
		wantOK bool
	}{
		{"1.2.3.4:8080", "http://1.2.3.4:8080", true},
		{"  1.2.3.4:8080  ", "http://1.2.3.4:8080", true},
		{"socks5://1.2.3.4:1080", "socks5://1.2.3.4:1080", true},
		{"SOCKS4://1.2.3.4:1080", "socks4://1.2.3.4:1080", true},
		{"1.2.3.4:8080:theuser:thepass", "http://theuser:thepass@1.2.3.4:8080", true},
		{"theuser:thepass@1.2.3.4:8080", "http://theuser:thepass@1.2.3.4:8080", true},
		{"socks5://theuser:thepass@1.2.3.4:1080", "socks5://theuser:thepass@1.2.3.4:1080", true},
		{"[2001:db8::1]:8080", "http://[2001:db8::1]:8080", true},
		{"socks5://[2001:db8::1]:1080", "socks5://[2001:db8::1]:1080", true},
		{"1.2.3.4:8080/ignored/path", "http://1.2.3.4:8080", true},
		{"1.2.3.4", "", false},
		{"1.2.3.4:0", "", false},
		{"1.2.3.4:70000", "", false},
		{"1.2.3.4:8080:9090", "", false},
		{"ftp://1.2.3.4:21", "", false},
		{"[2001:db8::1]", "", false},
		{"", "", false},
		{"   ", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, ok := normalizeProxyURL(tc.raw)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestParseProxySourceDropsHTMLPagesAndDuplicates(t *testing.T) {
	htmlBody := "<html>\n<head><title>Access denied</title></head>\n<body>blocked</body>\n</html>"
	assert.Empty(t, parseProxySource(ProxySourceFormatList, []byte(htmlBody)))

	list := "# comment line\n1.2.3.4:8080\n\n1.2.3.4:8080\nsocks5://5.6.7.8:1080\nnot-a-proxy\n"
	assert.Equal(t, []string{"http://1.2.3.4:8080", "socks5://5.6.7.8:1080"}, parseProxySource(ProxySourceFormatList, []byte(list)))
}

func TestParseGeonodeProxySourceNormalizesProtocolAndPort(t *testing.T) {
	body := []byte(`{"data":[
		{"ip":"1.2.3.4","port":8080,"protocols":["socks5"]},
		{"ip":"5.6.7.8","port":"3128","protocols":["http"]},
		{"ip":"9.9.9.9","port":0,"protocols":["http"]},
		{"ip":"","port":80,"protocols":["http"]}
	]}`)
	assert.Equal(t,
		[]string{"socks5://1.2.3.4:8080", "http://5.6.7.8:3128"},
		parseProxySource(ProxySourceFormatGeonode, body))
	assert.Empty(t, parseProxySource(ProxySourceFormatGeonode, []byte(`<html>blocked</html>`)))
}

func TestProxySourceCircuitBreakerCoolsDownAfterRepeatedFailures(t *testing.T) {
	resetProxySourceState(t)
	name := "fixture-failing-source"
	now := time.Now()
	for range proxySourceFailureLimit {
		proxySourceRecordOutcome(name, true, now)
	}
	require.True(t, proxySourceCooledDown(name, now))
	assert.False(t, proxySourceCooledDown(name, now.Add(proxySourceFailureCooldown)))
	proxySourceRecordOutcome(name, false, now)
	assert.False(t, proxySourceCooledDown(name, now))
}

func TestRefreshProxySourcesDeduplicatesAcrossSourcesAndSkipsStale(t *testing.T) {
	healthTestDB(t)
	resetProxySourceState(t)
	swapProxySourceInventory(t, []ProxySource{
		{Name: "fixture-a", URL: "http://fixture.test/a.txt", Format: ProxySourceFormatList, Feed: "http://fixture.test/a.atom"},
		{Name: "fixture-b", URL: "http://fixture.test/b.txt", Format: ProxySourceFormatList},
		{Name: "fixture-c", URL: "http://fixture.test/c.txt", Format: ProxySourceFormatList, Feed: "http://fixture.test/c.atom"},
	})
	var staleListRequested atomic.Bool
	swapProxySourceFetch(t, func(_ context.Context, rawURL string) (int, []byte, error) {
		switch rawURL {
		case "http://fixture.test/a.atom":
			return http.StatusOK, atomFeed(time.Now().Add(-time.Hour)), nil
		case "http://fixture.test/a.txt":
			return http.StatusOK, []byte("1.1.1.1:8080\n2.2.2.2:8080\n"), nil
		case "http://fixture.test/b.txt":
			return http.StatusOK, []byte("2.2.2.2:8080\n3.3.3.3:8080\n"), nil
		case "http://fixture.test/c.atom":
			return http.StatusOK, atomFeed(time.Now().Add(-96 * time.Hour)), nil
		case "http://fixture.test/c.txt":
			staleListRequested.Store(true)
			return http.StatusOK, []byte("9.9.9.9:8080\n"), nil
		}
		return http.StatusNotFound, nil, nil
	})

	result := RefreshProxySources(t.Context())
	require.Empty(t, result.Errors)
	assert.Equal(t, 3, result.Sources)
	assert.Equal(t, 2, result.Fresh)
	assert.Equal(t, 1, result.Stale)
	assert.Zero(t, result.Failed)
	assert.Equal(t, 3, result.Candidates)
	assert.Equal(t, 3, result.Added)
	assert.False(t, staleListRequested.Load(), "a stale source must not fetch its list")

	var rows []model.ProxyPoolProxy
	require.NoError(t, model.DB.Order("url").Find(&rows).Error)
	require.Len(t, rows, 3)
	assert.Equal(t, "http://1.1.1.1:8080", rows[0].URL)
	assert.Equal(t, "fixture-a", rows[0].Name)
	assert.Equal(t, "http://2.2.2.2:8080", rows[1].URL)
	assert.Equal(t, "fixture-a", rows[1].Name, "the first source keeps the shared entry")
	assert.Equal(t, "http://3.3.3.3:8080", rows[2].URL)
	assert.Equal(t, "fixture-b", rows[2].Name)
	for _, row := range rows {
		assert.True(t, row.Enabled)
		assert.Equal(t, "standard", row.ProxyType)
	}

	events, err := model.ListProxyPoolEvents(0, 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "source_refresh", events[0].Kind)

	second := RefreshProxySources(t.Context())
	require.Empty(t, second.Errors)
	assert.Equal(t, 3, second.Candidates, "already stored proxies are still counted")
	assert.Zero(t, second.Added, "an unchanged refresh must not create duplicates")
	var total int64
	require.NoError(t, model.DB.Model(&model.ProxyPoolProxy{}).Count(&total).Error)
	assert.EqualValues(t, 3, total)
}

func TestRefreshProxySourcesBoundsConcurrentFetches(t *testing.T) {
	healthTestDB(t)
	resetProxySourceState(t)
	sources := make([]ProxySource, 0, 8)
	for i := range 8 {
		index := strconv.Itoa(i)
		sources = append(sources, ProxySource{
			Name:   "fixture-concurrent-" + index,
			URL:    "http://fixture.test/list-" + index + ".txt",
			Format: ProxySourceFormatList,
		})
	}
	swapProxySourceInventory(t, sources)

	var active, maxActive atomic.Int32
	fourActive := make(chan struct{})
	release := make(chan struct{})
	var reached sync.Once
	swapProxySourceFetch(t, func(_ context.Context, _ string) (int, []byte, error) {
		current := active.Add(1)
		for {
			observed := maxActive.Load()
			if current <= observed || maxActive.CompareAndSwap(observed, current) {
				break
			}
		}
		if current >= proxySourceMaxConcurrency {
			reached.Do(func() { close(fourActive) })
		}
		<-release
		active.Add(-1)
		return http.StatusOK, []byte("10.0.0.1:8080\n"), nil
	})

	type outcome struct{ result ProxySourceRefreshResult }
	done := make(chan outcome, 1)
	go func() { done <- outcome{RefreshProxySources(t.Context())} }()

	select {
	case <-fourActive:
	case <-time.After(10 * time.Second):
		t.Fatal("expected the refresh to reach the concurrency limit")
	}
	require.EqualValues(t, proxySourceMaxConcurrency, active.Load(), "the limit is reached before any fetch returns")
	close(release)
	result := (<-done).result

	require.Empty(t, result.Errors)
	assert.Equal(t, 8, result.Fresh)
	assert.Equal(t, 1, result.Candidates, "the shared entry is deduplicated across sources")
	assert.Equal(t, 1, result.Added)
	assert.LessOrEqual(t, maxActive.Load(), int32(proxySourceMaxConcurrency),
		"never more than four sources are fetched at once")
}

func TestRefreshProxySourcesCoolsDownSourceAfterRepeatedFailures(t *testing.T) {
	healthTestDB(t)
	resetProxySourceState(t)
	swapProxySourceInventory(t, []ProxySource{
		{Name: "fixture-dead", URL: "http://fixture.test/dead.txt", Format: ProxySourceFormatList},
	})
	var calls atomic.Int32
	swapProxySourceFetch(t, func(_ context.Context, _ string) (int, []byte, error) {
		calls.Add(1)
		return http.StatusInternalServerError, nil, nil
	})

	for range proxySourceFailureLimit {
		result := RefreshProxySources(t.Context())
		require.Equal(t, 1, result.Failed)
	}
	require.EqualValues(t, proxySourceFailureLimit, calls.Load())

	cooled := RefreshProxySources(t.Context())
	assert.Equal(t, 1, cooled.CooledDown)
	assert.Zero(t, cooled.Failed)
	assert.EqualValues(t, proxySourceFailureLimit, calls.Load(), "a cooled down source is not fetched again")
}

func TestProxySourceRefreshLoopRunsOncePerTickAndStopsOnCancel(t *testing.T) {
	ticks := make(chan time.Time)
	ctx, cancel := context.WithCancel(context.Background())
	var calls atomic.Int32
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		runProxySourceRefreshLoop(ctx, ticks, func(context.Context) { calls.Add(1) })
	}()

	ticks <- time.Now()
	ticks <- time.Now()
	cancel()
	<-loopDone
	assert.EqualValues(t, 2, calls.Load())
}

func TestProxySourceRefreshLoopStopsWhenTicksClose(t *testing.T) {
	ticks := make(chan time.Time)
	var calls atomic.Int32
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		runProxySourceRefreshLoop(context.Background(), ticks, func(context.Context) { calls.Add(1) })
	}()

	close(ticks)
	<-loopDone
	assert.Zero(t, calls.Load())
}

func TestProxySourceRefreshDisabledSkipsCycle(t *testing.T) {
	healthTestDB(t)
	resetProxySourceState(t)
	swapProxySourceInventory(t, []ProxySource{
		{Name: "fixture-disabled", URL: "http://fixture.test/list.txt", Format: ProxySourceFormatList},
	})
	var calls atomic.Int32
	swapProxySourceFetch(t, func(_ context.Context, _ string) (int, []byte, error) {
		calls.Add(1)
		return http.StatusOK, []byte("10.0.0.1:8080\n"), nil
	})
	common.OptionMapRWMutex.Lock()
	previousOption := common.OptionMap
	common.OptionMap = map[string]string{"ProxySourceRefreshEnabled": "false"}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previousOption
		common.OptionMapRWMutex.Unlock()
	})

	refreshProxySourceCycle(t.Context())
	assert.Zero(t, calls.Load(), "the hourly sweep honours the option switch")
	_, hasRun := LastProxySourceRefresh()
	assert.False(t, hasRun)
}

func TestDefaultProxySourcesAreAllMaintainedEntries(t *testing.T) {
	sources := DefaultProxySources()
	require.NotEmpty(t, sources)
	names := make(map[string]bool, len(sources))
	githubLists := 0
	for _, source := range sources {
		require.NotEmpty(t, source.Name)
		require.True(t, strings.HasPrefix(source.URL, "https://"), source.URL)
		require.Contains(t, []string{ProxySourceFormatList, ProxySourceFormatGeonode}, source.Format)
		require.False(t, names[source.Name], "duplicate source name %q", source.Name)
		names[source.Name] = true
		if source.Feed != "" {
			githubLists++
			require.Contains(t, source.Feed, "/commits/", source.Name)
		}
	}
	assert.GreaterOrEqual(t, githubLists, 10, "the sweep is dominated by maintained GitHub lists")
}
