package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
	proxySourceFetch = func(ctx context.Context, rawURL string, consume func(io.Reader) error) (int, error) {
		status, data, err := fake(ctx, rawURL)
		if err != nil || status != http.StatusOK {
			return status, err
		}
		return status, consume(strings.NewReader(string(data)))
	}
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

func parseProxySource(format string, body []byte, scheme string) []string {
	var entries []string
	seen := make(map[string]bool)
	emit := func(entry string) error {
		if !seen[entry] {
			entries = append(entries, entry)
			seen[entry] = true
		}
		return nil
	}
	reader := strings.NewReader(string(body))
	if format == ProxySourceFormatGeonode {
		if _, err := streamGeonodeProxySource(reader, 1, emit); err != nil {
			return nil
		}
	} else if err := streamProxyList(context.Background(), reader, scheme, emit); err != nil {
		return nil
	}
	return entries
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

func TestProxySourceKeepsUnknownProtocolSeparateFromTransportFallback(t *testing.T) {
	unknown := githubProxySource("fixture all-proxies", "https://raw.githubusercontent.com/example/list/main/all.txt")
	assert.Empty(t, unknown.Protocol)
	assert.Equal(t, "http", unknown.Scheme, "bare entries still need a transport fallback")

	known := githubProxySource("fixture socks5", "https://raw.githubusercontent.com/example/list/main/socks5.txt")
	assert.Equal(t, "socks5", known.Protocol)
	assert.Equal(t, "socks5", known.Scheme)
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
	assert.Empty(t, parseProxySource(ProxySourceFormatList, []byte(htmlBody), ""))

	list := "# comment line\n1.2.3.4:8080\n\n1.2.3.4:8080\nsocks5://5.6.7.8:1080\nnot-a-proxy\n"
	assert.Equal(t, []string{"http://1.2.3.4:8080", "socks5://5.6.7.8:1080"}, parseProxySource(ProxySourceFormatList, []byte(list), ""))
}

func TestParseGeonodeProxySourceNormalizesProtocolAndPort(t *testing.T) {
	body := []byte(`{"page":1,"limit":500,"total":4,"data":[
		{"ip":"1.2.3.4","port":8080,"protocols":["socks5"]},
		{"ip":"5.6.7.8","port":"3128","protocols":["http"]},
		{"ip":"9.9.9.9","port":0,"protocols":["http"]},
		{"ip":"","port":80,"protocols":["http"]}
	]}`)
	assert.Equal(t,
		[]string{"socks5://1.2.3.4:8080", "http://5.6.7.8:3128"},
		parseProxySource(ProxySourceFormatGeonode, body, ""))
	assert.Empty(t, parseProxySource(ProxySourceFormatGeonode, []byte(`<html>blocked</html>`), ""))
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
	db := healthTestDB(t)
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
		assert.Empty(t, row.ProxyProtocol, "generic fixture names do not establish protocol")
		assert.Equal(t, row.Name, row.SourceName)
		assert.Positive(t, row.SourceSeenAt)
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
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolAssignment{}))
	require.NoError(t, model.ReplaceProxyPoolAssignments(101, map[int]int{0: rows[0].Id}))
	require.NoError(t, model.DB.Model(&rows[0]).Updates(map[string]any{
		"enabled": false, "name": "operator label", "source_seen_at": 1,
		"last_test_status": "ok", "egress_ip": "203.0.113.12", "last_tested_at": 1234, "latency_ms": 17,
	}).Error)
	third := RefreshProxySources(t.Context())
	require.Empty(t, third.Errors)
	saved, err := model.GetProxyPoolProxy(rows[0].Id)
	require.NoError(t, err)
	assert.False(t, saved.Enabled, "refresh must not undo manual disable")
	assert.Equal(t, "operator label", saved.Name)
	assert.Greater(t, saved.SourceSeenAt, int64(1), "existing endpoints are re-observed without creating rows")
	assert.Equal(t, "ok", saved.LastTestStatus)
	assert.Equal(t, "203.0.113.12", saved.EgressIP)
	assert.EqualValues(t, 1234, saved.LastTestedAt)
	assert.EqualValues(t, 17, saved.LatencyMs)
	assignments, err := model.ListProxyPoolAssignments(101)
	require.NoError(t, err)
	require.Len(t, assignments, 1)
	assert.Equal(t, rows[0].Id, assignments[0].ProxyId)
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

func TestProxySourceScheduleRefreshesHourly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ticks := proxySourceTicks(ctx)
		started := time.Now()
		time.Sleep(time.Minute)
		<-ticks // startup refresh
		time.Sleep(58 * time.Minute)
		select {
		case <-ticks:
			t.Fatal("periodic refresh ran before one hour")
		default:
		}
		time.Sleep(time.Minute)
		next := <-ticks
		assert.Equal(t, started.Add(time.Hour), next)
		cancel()
		synctest.Wait()
		_, open := <-ticks
		assert.False(t, open)
	})
}

func TestRefreshProxySourcesImportsPastFormerSourceAndSweepCaps(t *testing.T) {
	healthTestDB(t)
	resetProxySourceState(t)
	swapProxySourceInventory(t, []ProxySource{
		{Name: "large-a", URL: "https://fixture.test/a", Format: ProxySourceFormatList},
		{Name: "large-b", URL: "https://fixture.test/b", Format: ProxySourceFormatList},
	})
	var body strings.Builder
	for port := 1; port <= 5001; port++ {
		body.WriteString("192.0.2.1:" + strconv.Itoa(port) + "\n")
	}
	swapProxySourceFetch(t, func(context.Context, string) (int, []byte, error) {
		return http.StatusOK, []byte(body.String()), nil
	})
	for turn := range 2 {
		result := RefreshProxySources(t.Context())
		require.Empty(t, result.Errors)
		assert.Equal(t, 5001, result.Candidates)
		if turn == 0 {
			assert.Equal(t, 5001, result.Added)
		} else {
			assert.Zero(t, result.Added)
		}
	}
	var count int64
	require.NoError(t, model.DB.Model(&model.ProxyPoolProxy{}).Count(&count).Error)
	assert.EqualValues(t, 5001, count)
}

func TestProxySourceStreamingReadsBeyondFourMiBAndReportsReadErrors(t *testing.T) {
	var entries []string
	emit := func(entry string) error { entries = append(entries, entry); return nil }
	reader := io.MultiReader(strings.NewReader(strings.Repeat("# padding\n", 500000)), strings.NewReader("192.0.2.9:8080"))
	require.NoError(t, streamProxyList(t.Context(), reader, "http", emit))
	assert.Equal(t, []string{"http://192.0.2.9:8080"}, entries, "the last endpoint beyond the former 4 MiB cap is read through EOF")
	readErr := errors.New("fixture read failure")
	require.ErrorIs(t, streamProxyList(t.Context(), io.MultiReader(strings.NewReader("192.0.2.1:80\n"), proxySourceErrorReader{readErr}), "http", emit), readErr)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, streamProxyList(ctx, strings.NewReader("192.0.2.1:80\n"), "http", emit), context.Canceled)
	emitErr := errors.New("fixture disk write failure")
	require.ErrorIs(t, streamProxyList(t.Context(), strings.NewReader("192.0.2.1:80\n"), "http", func(string) error { return emitErr }), emitErr)
}

type proxySourceErrorReader struct{ err error }

func (r proxySourceErrorReader) Read([]byte) (int, error) { return 0, r.err }

func TestRefreshProxySourcesWalksAllGeonodePages(t *testing.T) {
	healthTestDB(t)
	resetProxySourceState(t)
	swapProxySourceInventory(t, []ProxySource{{Name: "paged", URL: "https://fixture.test/list?limit=1&page=1", Format: ProxySourceFormatGeonode}})
	var calls []string
	swapProxySourceFetch(t, func(_ context.Context, rawURL string) (int, []byte, error) {
		calls = append(calls, rawURL)
		if strings.Contains(rawURL, "page=2") {
			return 200, []byte(`{"page":2,"limit":1,"total":2,"data":[{"ip":"192.0.2.2","port":1080,"protocols":["socks5"]}]}`), nil
		}
		return 200, []byte(`{"page":1,"limit":1,"total":2,"data":[{"ip":"192.0.2.1","port":80,"protocols":["http"]}]}`), nil
	})
	result := RefreshProxySources(t.Context())
	require.Empty(t, result.Errors)
	assert.Equal(t, 2, result.Candidates)
	assert.Equal(t, 2, result.Added)
	assert.Equal(t, []string{"https://fixture.test/list?limit=1&page=1", "https://fixture.test/list?limit=1&page=2"}, calls)
}

func TestProxySourceRejectsIncompleteGeonodePagination(t *testing.T) {
	_, err := streamGeonodeProxySource(strings.NewReader(`{"page":2,"limit":500,"total":5001,"data":[]}`), 2, func(string) error { return nil })
	require.ErrorContains(t, err, "empty page")
	_, err = streamGeonodeProxySource(strings.NewReader(`{"page":1,"limit":500,"total":5001,"data":[]}`), 2, func(string) error { return nil })
	require.ErrorContains(t, err, "unexpected page")
}

func TestGeonodeRejectsInvalidPortsAndMissingPaginationMetadata(t *testing.T) {
	var entries []string
	emit := func(entry string) error { entries = append(entries, entry); return nil }
	_, err := streamGeonodeProxySource(strings.NewReader(`{"page":1,"limit":500,"total":3,"data":[{"ip":"192.0.2.1","port":80.5},{"ip":"192.0.2.2","port":65536},{"ip":"2001:db8::1","port":1080,"protocols":["socks5"]}]}`), 1, emit)
	require.NoError(t, err)
	assert.Equal(t, []string{"socks5://[2001:db8::1]:1080"}, entries)
	_, err = streamGeonodeProxySource(strings.NewReader(`{"total":5001,"data":[{"ip":"192.0.2.1","port":80}]}`), 1, emit)
	require.ErrorContains(t, err, "pagination metadata")
}

func TestProxySourceBareSOCKSEntriesKeepTheFeedProtocol(t *testing.T) {
	resetProxySourceState(t)
	swapProxySourceFetch(t, func(_ context.Context, _ string) (int, []byte, error) {
		return http.StatusOK, []byte("192.0.2.4:1080\nhttp://192.0.2.5:8080"), nil
	})
	for _, protocol := range []string{"socks4", "socks5"} {
		source := githubProxySource("fixture "+protocol, "https://raw.githubusercontent.com/fixture/list/main/"+protocol+".txt")
		source.Feed = ""
		var aborted atomic.Bool
		outcome := loadProxySource(t.Context(), source, time.Now(), &aborted)
		require.NoError(t, outcome.err)
		data, err := os.ReadFile(outcome.path)
		require.NoError(t, err)
		require.NoError(t, os.Remove(outcome.path))
		assert.Equal(t, []string{protocol + "://192.0.2.4:1080", "http://192.0.2.5:8080"}, strings.Fields(string(data)))
	}
}

func TestProxySourceFeedRateLimitAbortsBeforeListFetch(t *testing.T) {
	resetProxySourceState(t)
	var calls atomic.Int32
	swapProxySourceFetch(t, func(_ context.Context, _ string) (int, []byte, error) {
		calls.Add(1)
		return http.StatusTooManyRequests, nil, nil
	})
	var aborted atomic.Bool
	outcome := loadProxySource(t.Context(), ProxySource{Name: "feed-limit", Feed: "https://fixture.test/feed", URL: "https://fixture.test/list"}, time.Now(), &aborted)
	assert.True(t, aborted.Load(), "Atom and raw-list limits must both stop pending work")
	assert.Error(t, outcome.err)
	assert.EqualValues(t, 1, calls.Load())
}

func TestProxySourceFetchHonoursRetryAfterAcrossRefreshCalls(t *testing.T) {
	prior := providerLimits
	providerLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
	t.Cleanup(func() { providerLimits = prior })
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(server.Close)
	for range 2 {
		status, _ := fetchProxySourceURL(t.Context(), server.URL, func(io.Reader) error { return nil })
		assert.Equal(t, http.StatusTooManyRequests, status)
	}
	assert.EqualValues(t, 1, calls.Load(), "manual refresh must not bypass the source host's cooldown")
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

func TestRefreshProxySourcesPrunesEntriesRemovedFromFreshList(t *testing.T) {
	healthTestDB(t)
	resetProxySourceState(t)
	swapProxySourceInventory(t, []ProxySource{{
		Name: "fixture-prune", URL: "http://fixture.test/prune.txt", Format: ProxySourceFormatList,
	}})
	var list atomic.Value
	list.Store([]byte("1.1.1.1:8080\n2.2.2.2:8080\n"))
	swapProxySourceFetch(t, func(_ context.Context, rawURL string) (int, []byte, error) {
		if rawURL == "http://fixture.test/prune.txt" {
			return http.StatusOK, append([]byte(nil), list.Load().([]byte)...), nil
		}
		return http.StatusNotFound, nil, nil
	})

	first := RefreshProxySources(t.Context())
	require.Empty(t, first.Errors)
	require.Equal(t, 2, first.Added)
	assert.Zero(t, first.Removed)

	list.Store([]byte("1.1.1.1:8080\n"))
	second := RefreshProxySources(t.Context())
	require.Empty(t, second.Errors)
	assert.Zero(t, second.Added)
	assert.Equal(t, 1, second.Removed)

	var rows []model.ProxyPoolProxy
	require.NoError(t, model.DB.Order("id ASC").Find(&rows).Error)
	require.Len(t, rows, 1)
	assert.Equal(t, "http://1.1.1.1:8080", rows[0].URL)
}
