package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func proxyTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	prior := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = prior; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolProxy{}, &model.ProxyPoolEvent{}, &model.ProxyPoolAssignment{}, &model.Channel{}, &model.ProxyPoolChannelPsiphon{}))
	return db
}

func TestProxyHealthCheck429ReportsRateLimitedWithoutCooldownBlocking(t *testing.T) {
	db := proxyTestDB(t)
	var calls atomic.Int32
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "90001")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer worker.Close()
	p := model.ProxyPoolProxy{URL: worker.URL, ProxyType: "cloudflare_worker", Enabled: true, LastTestStatus: "ok", EgressIP: "192.0.2.4", LastTestedAt: 151}
	require.NoError(t, db.Create(&p).Error)
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
		c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(p.Id)}}
		TestProxyPoolProxy(c)
		var result struct {
			Success bool `json:"success"`
			Data    struct {
				OK          bool   `json:"ok"`
				Skipped     bool   `json:"skipped"`
				RateLimited bool   `json:"rate_limited"`
				Status      string `json:"status"`
				Error       string `json:"error"`
				RetryAfter  int64  `json:"retry_after"`
				EgressIP    string `json:"egress_ip"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		require.True(t, result.Success, w.Body.String())
		assert.False(t, result.Data.OK)
		assert.False(t, result.Data.Skipped, "a real 429 result must not be hidden as a generic skip")
		assert.True(t, result.Data.RateLimited)
		assert.Equal(t, "rate_limited", result.Data.Status)
		assert.Contains(t, result.Data.Error, "429")
		assert.Equal(t, "192.0.2.4", result.Data.EgressIP)
		assert.Greater(t, result.Data.RetryAfter, int64(86400))
		assert.Equal(t, strconv.FormatInt(result.Data.RetryAfter, 10), w.Header().Get("Retry-After"))
		assert.Zero(t, service.ProxyCooldownSeconds(worker.URL), "429 must never create cross-request proxy cooldown")
	}
	assert.GreaterOrEqual(t, calls.Load(), int32(4), "the second manual test must probe again without cooldown blocking")
	saved, err := model.GetProxyPoolProxy(p.Id)
	require.NoError(t, err)
	assert.Equal(t, "rate_limited", saved.LastTestStatus)
	assert.Equal(t, "192.0.2.4", saved.EgressIP)
	assert.Contains(t, saved.LastTestError, "429")
}

func TestProxyPoolTestEndpointReturnsManualProxyLatencyAndFailureReason(t *testing.T) {
	db := proxyTestDB(t)
	var calls atomic.Int32
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			_, _ = w.Write([]byte(`{"ip":"192.0.2.77"}`))
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer worker.Close()
	p := model.ProxyPoolProxy{Name: "manual", URL: worker.URL, ProxyType: "cloudflare_worker", Enabled: true}
	require.NoError(t, db.Create(&p).Error)

	run := func() (struct {
		Success bool `json:"success"`
		Data    struct {
			OK        bool   `json:"ok"`
			Skipped   bool   `json:"skipped"`
			Status    string `json:"status"`
			Error     string `json:"error"`
			EgressIP  string `json:"egress_ip"`
			LatencyMs int64  `json:"latency_ms"`
		} `json:"data"`
	}, *httptest.ResponseRecorder) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
		c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(p.Id)}}
		TestProxyPoolProxy(c)
		var result struct {
			Success bool `json:"success"`
			Data    struct {
				OK        bool   `json:"ok"`
				Skipped   bool   `json:"skipped"`
				Status    string `json:"status"`
				Error     string `json:"error"`
				EgressIP  string `json:"egress_ip"`
				LatencyMs int64  `json:"latency_ms"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		return result, w
	}

	okResult, _ := run()
	require.True(t, okResult.Success)
	assert.True(t, okResult.Data.OK)
	assert.False(t, okResult.Data.Skipped)
	assert.Equal(t, "ok", okResult.Data.Status)
	assert.Equal(t, "192.0.2.77", okResult.Data.EgressIP)
	assert.Positive(t, okResult.Data.LatencyMs)
	assert.Empty(t, okResult.Data.Error)
	saved, err := model.GetProxyPoolProxy(p.Id)
	require.NoError(t, err)
	assert.Equal(t, "ok", saved.LastTestStatus)
	assert.Equal(t, "192.0.2.77", saved.EgressIP)
	assert.Positive(t, saved.LastTestedAt)

	failResult, _ := run()
	require.True(t, failResult.Success)
	assert.False(t, failResult.Data.OK)
	assert.False(t, failResult.Data.Skipped)
	assert.Equal(t, "fail", failResult.Data.Status)
	assert.Contains(t, failResult.Data.Error, "HTTP 502")
	saved, err = model.GetProxyPoolProxy(p.Id)
	require.NoError(t, err)
	assert.Equal(t, "fail", saved.LastTestStatus)
	assert.Contains(t, saved.LastTestError, "HTTP 502")
}

func TestProxyHealthRequiredOnManualAndAutoAssignment(t *testing.T) {
	db := proxyTestDB(t)
	ch := model.Channel{Id: 101, Type: constant.ChannelTypeKiloCodeAnon, Name: "local", Key: "fixture"}
	require.NoError(t, db.Create(&ch).Error)
	proxies := []model.ProxyPoolProxy{
		{Enabled: true, URL: "http://first.invalid:1234", LastTestStatus: "fail"},
		{Enabled: true, URL: "http://second.invalid:1234", LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "192.0.2.2"},
		{Enabled: true, URL: "http://third.invalid:1234"},
		{Enabled: true, URL: "http://fourth.invalid:1234", LastTestStatus: "ok", LastTestedAt: time.Now().Add(-72 * time.Hour).Unix(), EgressIP: "192.0.2.4"},
	}
	require.NoError(t, db.Create(&proxies).Error)
	for _, manual := range []bool{false, true} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: "101"}}
		c.Request = httptest.NewRequest(http.MethodPost, "/assign", strings.NewReader(`{"channel_id":101,"proxy_ids":[1,3]}`))
		if manual {
			AssignProxyPoolManual(c)
		} else {
			AutoAssignProxyPool(c)
		}
		var res struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &res))
		assert.Equal(t, !manual, res.Success, w.Body.String())
		rows, err := model.ListProxyPoolAssignments(101)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, proxies[1].Id, rows[0].ProxyId)
	}
}

func TestAutoAssignProxyPoolBindsAllReadyProxiesForAnonymousChannel(t *testing.T) {
	db := proxyTestDB(t)
	ch := model.Channel{Id: 102, Type: constant.ChannelTypeKiloCodeAnon, Name: "anon", Key: ""}
	require.NoError(t, db.Create(&ch).Error)
	now := time.Now().Unix()
	rows := make([]model.ProxyPoolProxy, 0, 3)
	for i := 1; i <= 3; i++ {
		rows = append(rows, model.ProxyPoolProxy{
			Enabled: true, URL: "http://192.0.2." + strconv.Itoa(80+i) + ":8080",
			LastTestStatus: "ok", LastTestedAt: now,
			EgressIP: "203.0.113." + strconv.Itoa(80+i),
		})
	}
	require.NoError(t, db.Create(&rows).Error)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/assign", strings.NewReader(`{"channel_id":102}`))
	AutoAssignProxyPool(c)
	var res struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &res))
	require.True(t, res.Success, w.Body.String())

	assignments, err := model.ListProxyPoolAssignments(102)
	require.NoError(t, err)
	require.Len(t, assignments, 3, "anonymous channel must bind every ready proxy so 429 can rotate")
}

func TestClearProxyPoolEventsHandlerClearsChannelAndWholeTable(t *testing.T) {
	db := proxyTestDB(t)
	require.NoError(t, db.Create(&[]model.ProxyPoolEvent{
		{ChannelId: 201, Kind: "assign", Message: "one", CreatedAt: 1},
		{ChannelId: 201, Kind: "cooldown_429", Message: "two", CreatedAt: 2},
		{ChannelId: 202, Kind: "assign", Message: "three", CreatedAt: 3},
		{ChannelId: 0, Kind: "source_refresh", Message: "global", CreatedAt: 4},
	}).Error)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: "201"}}
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/proxy-pool/channels/201/events", nil)
	ClearProxyPoolEvents(c)
	require.Equal(t, http.StatusOK, w.Code)
	remaining, err := model.ListProxyPoolEvents(201, 20)
	require.NoError(t, err)
	assert.Empty(t, remaining)
	other, err := model.ListProxyPoolEvents(202, 20)
	require.NoError(t, err)
	assert.Len(t, other, 1, "clearing one channel must not touch another channel")

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/proxy-pool/events", nil)
	ClearProxyPoolEvents(c)
	require.Equal(t, http.StatusOK, w.Code)
	var total int64
	require.NoError(t, db.Model(&model.ProxyPoolEvent{}).Count(&total).Error)
	assert.Zero(t, total, "the global clear must remove every proxy event row")
}

func TestProxyHealthBatchDeduplicatesAndKeepsManualDisable(t *testing.T) {
	db := proxyTestDB(t)
	for i := 0; i < 2; i++ {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/import", strings.NewReader(`{"enabled":false,"proxies":[{"url":"http://ONE.invalid:80/"},{"url":"http://one.invalid"},{"url":"http://one.invalid:080"}]}`))
		BatchCreateProxyPoolProxies(c)
	}
	var rows []model.ProxyPoolProxy
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	assert.False(t, rows[0].Enabled)
	jobs, err := model.ListProxyPoolProxiesForAutoTest(10)
	require.NoError(t, err)
	assert.Empty(t, jobs)
}

func TestProxyPoolCreateKeepsBareTransportFallbackOutOfDisplayedProtocol(t *testing.T) {
	db := proxyTestDB(t)
	for _, request := range []struct {
		body     string
		protocol string
	}{
		{body: `{"name":"bare","url":"192.0.2.31:8080"}`},
		{body: `{"name":"known","url":"socks5://192.0.2.32:1080"}`, protocol: "socks5"},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/proxy", strings.NewReader(request.body))
		CreateProxyPoolProxy(c)
		var result struct {
			Success bool                 `json:"success"`
			Data    model.ProxyPoolProxy `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		require.True(t, result.Success, w.Body.String())
		assert.Equal(t, request.protocol, result.Data.ProxyProtocol)
	}
	var proxies []model.ProxyPoolProxy
	require.NoError(t, db.Order("id ASC").Find(&proxies).Error)
	require.Len(t, proxies, 2)
	assert.Empty(t, proxies[0].ProxyProtocol)
	assert.Equal(t, "socks5", proxies[1].ProxyProtocol)
}

func TestProxyHealthURLChangeInvalidatesMeasurements(t *testing.T) {
	db := proxyTestDB(t)
	p := model.ProxyPoolProxy{URL: "http://one.invalid:80", Enabled: true, LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "192.0.2.5"}
	require.NoError(t, db.Create(&p).Error)
	stale := p
	p.URL = "http://other.invalid:80"
	require.NoError(t, model.UpdateProxyPoolProxy(&p))
	assert.Error(t, model.SaveProxyHealth(&stale, false))
	saved, err := model.GetProxyPoolProxy(p.Id)
	require.NoError(t, err)
	assert.Empty(t, saved.LastTestStatus)
	assert.Empty(t, saved.EgressIP)
}

func TestProxyPoolAssignmentRejectsNonAnonymousChannelsAndPreservesBindings(t *testing.T) {
	db := proxyTestDB(t)
	ch := model.Channel{Id: 101, Type: constant.ChannelTypeOpenAI, Key: "fixture", ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 1}}
	require.NoError(t, db.Create(&ch).Error)
	p := model.ProxyPoolProxy{Enabled: true, URL: "http://192.0.2.8:8080", LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "203.0.113.8"}
	require.NoError(t, db.Create(&p).Error)
	require.NoError(t, model.ReplaceProxyPoolAssignments(ch.Id, map[int]int{0: p.Id}))
	for _, handler := range []gin.HandlerFunc{AutoAssignProxyPool, AssignProxyPoolManual} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: "101"}}
		c.Request = httptest.NewRequest(http.MethodPost, "/assign", strings.NewReader(`{"channel_id":101,"proxy_ids":[1]}`))
		handler(c)
		var res struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &res))
		assert.False(t, res.Success, w.Body.String())
		assert.Contains(t, w.Body.String(), "Proxy pools are only available for anonymous channels")
		assignments, err := model.ListProxyPoolAssignments(ch.Id)
		require.NoError(t, err)
		require.Len(t, assignments, 1)
		assert.Equal(t, p.Id, assignments[0].ProxyId)
	}
	eligible, err := model.ListMultiKeyChannels()
	require.NoError(t, err)
	assert.Empty(t, eligible, "non-anonymous multi-key channels cannot be rebalanced into the pool")
}

func TestBatchDeleteProxyPoolProxiesHandlerRemovesSelection(t *testing.T) {
	db := proxyTestDB(t)
	rows := []model.ProxyPoolProxy{
		{Name: "one", URL: "http://192.0.2.61:8080", Enabled: true},
		{Name: "two", URL: "http://192.0.2.62:8080", Enabled: true},
		{Name: "keep", URL: "http://192.0.2.63:8080", Enabled: true},
	}
	require.NoError(t, db.Create(&rows).Error)
	require.NoError(t, model.ReplaceProxyPoolAssignments(101, map[int]int{0: rows[0].Id, 1: rows[2].Id}))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/proxy-pool/batch", strings.NewReader(`{"ids":[`+strconv.Itoa(rows[0].Id)+`,`+strconv.Itoa(rows[1].Id)+`]}`))
	BatchDeleteProxyPoolProxies(c)
	require.Equal(t, http.StatusOK, w.Code)
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			Deleted int64 `json:"deleted"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
	require.True(t, result.Success, w.Body.String())
	assert.EqualValues(t, 2, result.Data.Deleted)

	var remaining []model.ProxyPoolProxy
	require.NoError(t, db.Order("id ASC").Find(&remaining).Error)
	require.Len(t, remaining, 1)
	assert.Equal(t, "keep", remaining[0].Name)
	var assignments []model.ProxyPoolAssignment
	require.NoError(t, db.Find(&assignments).Error)
	require.Len(t, assignments, 1)
	assert.Equal(t, rows[2].Id, assignments[0].ProxyId)
}

func TestListProxyPoolProxiesHandlerShowsOnlyManualRows(t *testing.T) {
	db := proxyTestDB(t)
	rows := []model.ProxyPoolProxy{
		{Name: "manual", URL: "http://192.0.2.71:8080", Enabled: true},
		{Name: "public", URL: "http://192.0.2.72:8080", SourceName: "fixture-source", Enabled: true},
	}
	require.NoError(t, db.Create(&rows).Error)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/proxy-pool/?page=1&page_size=20", nil)
	ListProxyPoolProxies(c)
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			Items []model.ProxyPoolProxy `json:"items"`
			Total int64                  `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
	require.True(t, result.Success, w.Body.String())
	assert.EqualValues(t, 1, result.Data.Total)
	require.Len(t, result.Data.Items, 1)
	assert.Equal(t, "manual", result.Data.Items[0].Name)
	assert.Empty(t, result.Data.Items[0].SourceName)
}
