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

func TestAcquireRelayProxyAnonymousRotatesAssignmentsPastCooldownAndExclusions(t *testing.T) {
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

	t.Cleanup(func() { proxy429Cooldown.Delete(rows[0].URL) })
	proxy429Cooldown.Store(rows[0].URL, time.Now().Add(time.Minute))
	rotated, err := AcquireRelayProxy(777, -1, true, "")
	require.NoError(t, err)
	assert.Equal(t, rows[1].URL, rotated.URL)
	rotated.Release()
}

func TestProxyHealthDueQueueContinuesPastCooledDownFirstBatch(t *testing.T) {
	db := healthTestDB(t)
	previousLimits := providerLimits
	providerLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
	t.Cleanup(func() { providerLimits = previousLimits })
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
		raw := "http://192.0.2.1:" + strconv.Itoa(port)
		proxy429Cooldown.Store(raw, time.Now().Add(time.Hour))
		t.Cleanup(func() { proxy429Cooldown.Delete(raw) })
		require.NoError(t, db.Create(&model.ProxyPoolProxy{URL: raw, Enabled: true}).Error)
	}
	row := model.ProxyPoolProxy{URL: worker.URL, ProxyType: "cloudflare_worker", Enabled: true}
	require.NoError(t, db.Create(&row).Error)
	require.NoError(t, checkDueProxies(t.Context(), time.Now()))
	assert.EqualValues(t, 1, calls.Load(), "cooldown entries must not starve the next page")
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

func TestProxyHealthFullCooldownTablePreservesDeadlinesAndBlocksNewRoutes(t *testing.T) {
	now := time.Now()
	limits := proxyCooldownTable{capacity: 1}
	limits.Store("first", now.Add(3*time.Hour))
	limits.Store("second", now.Add(time.Hour))
	limits.Store("first", now.Add(time.Minute))
	assert.Equal(t, now.Add(3*time.Hour), limits.deadline("first", now))
	assert.Equal(t, now.Add(time.Hour), limits.deadline("second", now))
	assert.Equal(t, now.Add(time.Hour), limits.deadline("new", now))
	assert.True(t, limits.deadline("second", now.Add(2*time.Hour)).IsZero())
	assert.Equal(t, now.Add(3*time.Hour), limits.deadline("first", now.Add(2*time.Hour)))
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
	t.Cleanup(func() { proxy429Cooldown.Delete(raw) })
	RecordProxyResponseLimit(raw, 56, &http.Response{StatusCode: http.StatusTooManyRequests})
	events, err := model.ListProxyPoolEvents(56, 2)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "https://proxy.invalid:8443", events[0].ProxyURL)
	assert.NotContains(t, events[0].Message, "fixture")
}

func TestProxyHealthProviderCooldownStopsChecksAcrossWorkers(t *testing.T) {
	db := healthTestDB(t)
	prior := providerLimits
	providerLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
	t.Cleanup(func() { providerLimits = prior })
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	for i := range 2 {
		worker := httptest.NewServer(handler)
		t.Cleanup(worker.Close)
		t.Cleanup(func() { proxy429Cooldown.Delete(worker.URL) })
		p := model.ProxyPoolProxy{URL: worker.URL, ProxyType: "cloudflare_worker", Enabled: true, LastTestStatus: "ok", EgressIP: "192.0.2.4", LastTestedAt: 151}
		require.NoError(t, db.Create(&p).Error)
		var limited *WebRateLimitError
		checkErr := CheckProxyHealth(t.Context(), &p, true)
		require.ErrorAs(t, checkErr, &limited, "worker 429 should remain observable; handler calls=%d, worker=%s", calls.Load(), worker.URL)
		assert.Positive(t, limited.Seconds)
		assert.Equal(t, i == 0, IsProxyRateLimited(worker.URL))
		saved, err := model.GetProxyPoolProxy(p.Id)
		require.NoError(t, err)
		assert.Equal(t, "ok", saved.LastTestStatus)
		assert.Equal(t, "192.0.2.4", saved.EgressIP)
		assert.EqualValues(t, 151, saved.LastTestedAt)
	}
	assert.EqualValues(t, 1, calls.Load())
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

func TestProxyPoolLegacyNonAnonymousAssignmentFailsClosed(t *testing.T) {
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
	require.Error(t, err)
	assert.Empty(t, route.URL, "a legacy binding must not leak traffic through the pool or direct egress")
}
