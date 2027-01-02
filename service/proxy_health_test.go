package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestProxyHealthScheduledInventoryOnlyChecksDueRowsAndRunsManualInParallel(t *testing.T) {
	db := healthTestDB(t)
	common.OptionMapRWMutex.Lock()
	previous := common.OptionMap
	common.OptionMap = map[string]string{"ProxyPoolEnabled": "true", "ProxyAutoDisableUnhealthy": "true"}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previous
		common.OptionMapRWMutex.Unlock()
	})
	var calls atomic.Int32
	entered, resume := make(chan struct{}), make(chan struct{})
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-resume
		}
		_, _ = w.Write([]byte(`{"ip":"192.0.2.33"}`))
	}))
	defer worker.Close()
	unblock := sync.OnceFunc(func() { close(resume) })
	defer unblock()
	now := time.Now()
	rows := []model.ProxyPoolProxy{
		{URL: worker.URL, ProxyType: "cloudflare_worker", AutoDisabled: true, LastTestedAt: now.Add(-time.Hour).Unix()},
		{URL: worker.URL + "/recent", ProxyType: "cloudflare_worker", Enabled: true, LastTestedAt: now.Add(-59 * time.Minute).Unix()},
		{URL: worker.URL + "/disabled", ProxyType: "cloudflare_worker"},
	}
	require.NoError(t, db.Create(&rows).Error)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- checkDueProxies(ctx, now) }()
	select {
	case <-entered:
		// The scheduler now runs bounded concurrent workers; one blocked check
		// must not serialize a manual check of a different proxy.
		require.NoError(t, CheckProxyHealth(ctx, &rows[1], false))
		require.NoError(t, model.SaveProxyHealth(&rows[1], false))
		unblock()
	case err := <-done:
		t.Fatalf("sweep ended before due check: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.NoError(t, <-done)
	require.NoError(t, checkDueProxies(ctx, now))
	assert.EqualValues(t, 2, calls.Load())
	saved, err := model.GetProxyPoolProxy(rows[0].Id)
	require.NoError(t, err)
	assert.True(t, saved.Enabled)
	assert.False(t, saved.AutoDisabled)
	assert.Equal(t, "192.0.2.33", saved.EgressIP)
}

func TestAcquireRelayProxyAnonymousRotatesAssignmentsByExclusionsWithoutCooldown(t *testing.T) {
	db := healthTestDB(t)
	common.OptionMapRWMutex.Lock()
	previous := common.OptionMap
	common.OptionMap = map[string]string{"ProxyPoolEnabled": "true"}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previous
		common.OptionMapRWMutex.Unlock()
	})
	now := time.Now().Unix()
	rows := []model.ProxyPoolProxy{
		{Enabled: true, URL: "http://192.0.2.51:8080", LastTestStatus: "ok", LastTestedAt: now, EgressIP: "203.0.113.51"},
		{Enabled: true, URL: "http://192.0.2.52:8080", LastTestStatus: "ok", LastTestedAt: now, EgressIP: "203.0.113.52"},
	}
	require.NoError(t, db.Create(&rows).Error)
	require.NoError(t, model.ReplaceProxyPoolAssignments(777, map[int]int{0: rows[0].Id, 1: rows[1].Id}))

	first, err := AcquireRelayProxy(777, -1, true, "")
	require.NoError(t, err)
	assert.Equal(t, rows[0].URL, first.URL)
	first.Release()

	second, err := AcquireRelayProxyExcluding(777, -1, true, "", map[string]bool{rows[0].URL: true})
	require.NoError(t, err)
	assert.Equal(t, rows[1].URL, second.URL)
	second.Release()

	recordProxyDeadline(rows[0].URL, 777, time.Now().Add(time.Hour))
	assert.Zero(t, ProxyCooldownSeconds(rows[0].URL))
	assert.False(t, IsProxyRateLimited(rows[0].URL))
	retried, err := AcquireRelayProxy(777, -1, true, "")
	require.NoError(t, err)
	assert.Equal(t, rows[0].URL, retried.URL, "an observed 429 must never block a later request")
	retried.Release()
}

func TestProxyHealthDueQueueChecksRowsWithoutCooldownSkipping(t *testing.T) {
	db := healthTestDB(t)
	common.OptionMapRWMutex.Lock()
	previous := common.OptionMap
	common.OptionMap = map[string]string{"ProxyPoolEnabled": "true"}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previous
		common.OptionMapRWMutex.Unlock()
	})
	var calls atomic.Int32
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"ip":"192.0.2.33"}`))
	}))
	defer worker.Close()
	for port := 1; port <= 64; port++ {
		raw := "invalid-proxy-" + strconv.Itoa(port)
		recordProxyDeadline(raw, 0, time.Now().Add(time.Hour))
		require.NoError(t, db.Create(&model.ProxyPoolProxy{URL: raw, Enabled: true}).Error)
	}
	row := model.ProxyPoolProxy{URL: worker.URL, ProxyType: "cloudflare_worker", Enabled: true}
	require.NoError(t, db.Create(&row).Error)
	require.NoError(t, checkDueProxies(t.Context(), time.Now()))
	assert.EqualValues(t, 1, calls.Load(), "observed 429s must not starve later rows in the due queue")
	saved, err := model.GetProxyPoolProxy(row.Id)
	require.NoError(t, err)
	assert.Equal(t, "ok", saved.LastTestStatus)
}

func TestProxyHealthAssignmentPrefersMeasuredTransferAtEqualLoadAndLatency(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var rows []model.ProxyPoolProxy
		for i, endpoint := range []string{"http://a.invalid", "http://b.invalid"} {
			rows = append(rows, model.ProxyPoolProxy{Id: i + 1, Enabled: true, URL: endpoint, LastTestedAt: time.Now().Unix(), LastTestStatus: "ok", EgressIP: "192.0.2.7", LatencyMs: 25})
			route, err := AcquireRelayProxy(0, -1, false, endpoint)
			require.NoError(t, err)
			defer func() {
				proxyUsage.Lock()
				delete(proxyUsage.transfers, endpoint)
				proxyUsage.Unlock()
			}()
			body := route.LeaseBody(io.NopCloser(strings.NewReader(strings.Repeat("x", (i+1)*65536))), true, route.Release)
			time.Sleep(time.Second) // synctest virtual transfer duration
			_, err = io.Copy(io.Discard, body)
			require.NoError(t, err)
			require.NoError(t, body.Close())
		}
		ready := ReadyProxyAssignments(rows)
		require.Len(t, ready, 2)
		assert.Equal(t, 2, ready[0].Id)
		busy, err := AcquireRelayProxy(0, -1, false, rows[1].URL)
		require.NoError(t, err)
		defer busy.Release()
		assert.Equal(t, 1, ReadyProxyAssignments(rows)[0].Id)
	})
}

func TestProxyCooldownObservationNeverBlocksLaterRequests(t *testing.T) {
	now := time.Now()
	limits := proxyCooldownTable{capacity: 1}
	limits.Store("first", now.Add(3*time.Hour))
	limits.Store("second", now.Add(time.Hour))
	assert.Equal(t, now.Add(3*time.Hour), limits.deadline("first", now))
	assert.Equal(t, now.Add(time.Hour), limits.deadline("second", now))
	assert.True(t, limits.deadline("second", now.Add(2*time.Hour)).IsZero())
	assert.Equal(t, now.Add(3*time.Hour), limits.deadline("first", now.Add(2*time.Hour)))

	raw := "http://192.0.2.70:8080"
	proxy429Cooldown.Store(raw, now.Add(time.Hour))
	assert.Zero(t, ProxyCooldownSeconds(raw), "cooldown table entries must not block routes")
	assert.False(t, IsProxyRateLimited(raw))
	assert.Empty(t, ProxyCooldownSnapshot([]string{raw}))
	healthy := model.ProxyPoolProxy{
		Enabled: true, URL: raw, LastTestStatus: "ok", LastTestedAt: now.Unix(), EgressIP: "203.0.113.70",
	}
	assert.True(t, proxyHealthyWithin(healthy, now, time.Hour), "a recorded 429 must not exclude a healthy proxy")
}

func healthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	prior := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = prior; _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolProxy{}, &model.ProxyPoolEvent{}, &model.ProxyPoolAssignment{}, &model.Channel{}))
	return db
}

func TestProxyCooldownEventOnlyStoresOrigin(t *testing.T) {
	healthTestDB(t)
	const raw = "https://user:fixture@proxy.invalid:8443/private/path?key=fixture#fragment"
	RecordProxyResponseLimit(raw, 56, &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"900"}}})
	events, err := model.ListProxyPoolEvents(56, 2)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "https://proxy.invalid:8443", events[0].ProxyURL)
	assert.NotContains(t, events[0].Message, "fixture")
	assert.Zero(t, ProxyCooldownSeconds(raw))
	assert.False(t, IsProxyRateLimited(raw))
}

func TestProxyHealth429RecordsRateLimitedStateWithoutBlockingLaterChecks(t *testing.T) {
	db := healthTestDB(t)
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	rows := make([]model.ProxyPoolProxy, 0, 2)
	for range 2 {
		worker := httptest.NewServer(handler)
		t.Cleanup(worker.Close)
		p := model.ProxyPoolProxy{URL: worker.URL, ProxyType: "cloudflare_worker", Enabled: true, LastTestStatus: "ok", EgressIP: "192.0.2.4", LastTestedAt: 151}
		require.NoError(t, db.Create(&p).Error)
		rows = append(rows, p)
		var limited *WebRateLimitError
		checkErr := CheckProxyHealth(t.Context(), &p, true)
		require.ErrorAs(t, checkErr, &limited, "worker 429 must stay observable; calls=%d", calls.Load())
		assert.Positive(t, limited.Seconds)
		assert.Zero(t, ProxyCooldownSeconds(p.URL))
		assert.False(t, IsProxyRateLimited(p.URL))
		saved, err := model.GetProxyPoolProxy(p.Id)
		require.NoError(t, err)
		assert.Equal(t, "rate_limited", saved.LastTestStatus)
		assert.Contains(t, saved.LastTestError, "429")
		assert.Equal(t, "192.0.2.4", saved.EgressIP, "a 429 keeps the previously observed egress")
		assert.NotEqualValues(t, 151, saved.LastTestedAt)
	}
	assert.EqualValues(t, 4, calls.Load(), "each proxy probes both egress targets without cross-request cooldown")
	// A later manual check must still reach the proxy immediately.
	before := calls.Load()
	var limited *WebRateLimitError
	require.ErrorAs(t, CheckProxyHealth(t.Context(), &rows[0], false), &limited)
	assert.Greater(t, calls.Load(), before, "a previous 429 must never skip a later test")
	saved, err := model.GetProxyPoolProxy(rows[0].Id)
	require.NoError(t, err)
	assert.Equal(t, "rate_limited", saved.LastTestStatus)
}

func TestProxyHealth429OnAssignedAnonymousChannelRecordsRateLimitedState(t *testing.T) {
	db := healthTestDB(t)
	var calls atomic.Int32
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.Contains(r.Header.Get("X-Target-URL"), "models") {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"ip":"192.0.2.33"}`))
	}))
	defer worker.Close()
	p := model.ProxyPoolProxy{URL: worker.URL, ProxyType: "cloudflare_worker", Enabled: true}
	require.NoError(t, db.Create(&p).Error)
	ch := model.Channel{Id: 501, Type: constant.ChannelTypeOpenCode, Name: "anon", Status: common.ChannelStatusEnabled}
	require.NoError(t, db.Create(&ch).Error)
	require.NoError(t, model.ReplaceProxyPoolAssignments(ch.Id, map[int]int{0: p.Id}))

	var limited *WebRateLimitError
	require.ErrorAs(t, CheckProxyHealth(t.Context(), &p, false), &limited)
	assert.Positive(t, limited.Seconds)
	saved, err := model.GetProxyPoolProxy(p.Id)
	require.NoError(t, err)
	assert.Equal(t, "rate_limited", saved.LastTestStatus)
	assert.Equal(t, "192.0.2.33", saved.EgressIP, "egress stays observable when the anonymous target answers 429")
	assert.Contains(t, saved.LastTestError, "Anonymous channel #501")
	assert.Contains(t, saved.LastTestError, "429")
	assert.Zero(t, ProxyCooldownSeconds(p.URL))
	assert.False(t, IsProxyRateLimited(p.URL))
	before := calls.Load()
	require.ErrorAs(t, CheckProxyHealth(t.Context(), &p, false), &limited)
	assert.Greater(t, calls.Load(), before, "the next check must still probe the anonymous target")
}

func TestBatchProviderCooldownStopsBeforeLocalFallback(t *testing.T) {
	healthTestDB(t)
	InitHttpClient()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	t.Cleanup(func() {
		providerLimits.Lock()
		defer providerLimits.Unlock()
		delete(providerLimits.hosts, providerKey(target))
	})
	for _, kind := range []int{constant.ChannelTypeOpenAI, constant.ChannelTypeAnthropic} {
		ch := &model.Channel{Type: kind, BaseURL: &server.URL, Key: "fixture"}
		job := &model.BatchJob{Endpoint: "/v1/chat/completions"}
		lines := []BatchInputLine{{CustomID: "one", Body: []byte(`{"model":"fixture","messages":[]}`)}}
		var limited *WebRateLimitError
		assert.ErrorAs(t, SubmitBatchJob(job, ch, nil, lines), &limited)
		assert.Empty(t, job.ExecutionMode)
	}
	assert.EqualValues(t, 1, calls.Load())
}

func TestMultiKeyProxyDispatchAcceptsManualAndRejectsPublic(t *testing.T) {
	db := healthTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolAssignment{}))
	common.OptionMapRWMutex.Lock()
	prior := common.OptionMap
	common.OptionMap = map[string]string{"ProxyPoolEnabled": "true"}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = prior
		common.OptionMapRWMutex.Unlock()
	})
	p := model.ProxyPoolProxy{Enabled: true, URL: "http://192.0.2.42:8080", LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "203.0.113.42"}
	require.NoError(t, db.Create(&p).Error)
	require.NoError(t, model.ReplaceProxyPoolAssignments(101, map[int]int{0: p.Id}))
	route, err := AcquireRelayProxy(101, 0, false, "")
	if route.Release != nil {
		route.Release()
	}
	require.NoError(t, err)
	assert.Equal(t, p.URL, route.URL)
	require.NoError(t, db.Model(&p).Update("source_name", "public-feed").Error)
	route, err = AcquireRelayProxy(101, 0, false, "")
	if route.Release != nil {
		route.Release()
	}
	require.Error(t, err)
	assert.Empty(t, route.URL, "public feed assignments must fail closed for ordinary channels")
}
