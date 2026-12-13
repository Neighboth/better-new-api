package service

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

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
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolProxy{}, &model.ProxyPoolEvent{}))
	return db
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
		require.ErrorAs(t, CheckProxyHealth(t.Context(), &p, true), &limited)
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
