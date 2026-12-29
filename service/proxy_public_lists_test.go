package service

import (
	"io"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublicProxyObservationsExcludeUnusableHealthAndHideCredentials(t *testing.T) {
	db := healthTestDB(t)
	now := time.Now()
	rows := []model.ProxyPoolProxy{
		{URL: "socks5://fixture-user:fixture-password@192.0.2.1:1080", SourceName: "fixture", ProxyProtocol: "socks5", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Unix(), EgressIP: "203.0.113.1"},
		{URL: "http://192.0.2.2:8080", SourceName: "fixture", Enabled: false, LastTestStatus: "ok", LastTestedAt: now.Unix(), EgressIP: "203.0.113.2"},
		{URL: "http://192.0.2.3:8080", SourceName: "fixture", Enabled: true, AutoDisabled: true, LastTestStatus: "ok", LastTestedAt: now.Unix(), EgressIP: "203.0.113.3"},
		{URL: "http://192.0.2.4:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Add(25 * time.Hour).Unix(), EgressIP: "203.0.113.4"},
		{URL: "http://192.0.2.5:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Unix(), EgressIP: "not an IP"},
		{URL: "http://192.0.2.6:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Unix(), EgressIP: "203.0.113.6"},
		{URL: "http://192.0.2.7:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Add(-49 * time.Hour).Unix(), EgressIP: "203.0.113.7"},
		{URL: "ftp://192.0.2.8:21", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Unix(), EgressIP: "203.0.113.8"},
		{URL: "http://192.0.2.9:99999", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Unix(), EgressIP: "203.0.113.9"},
	}
	require.NoError(t, db.Create(&rows).Error)
	proxy429Cooldown.Store(rows[5].URL, now.Add(time.Hour))
	t.Cleanup(func() { proxy429Cooldown.Delete(rows[5].URL) })
	page, err := ListPublicProxyObservations(1, 20)
	require.NoError(t, err)
	assert.Equal(t, 2, page.Total)
	require.Len(t, page.Items, 2, "an observed 429 must not filter a healthy public observation")
	assert.Equal(t, "192.0.2.1", page.Items[0].Host)
	assert.Equal(t, "1080", page.Items[0].Port)
	assert.Equal(t, "socks5", page.Items[0].Protocol)
	assert.Equal(t, "192.0.2.6", page.Items[1].Host)
	body, err := common.Marshal(page)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "fixture-user")
	assert.NotContains(t, string(body), "fixture-password")
}

func TestPublicProxyObservationsUseOnlyFreshCompletedApplicationThroughput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := healthTestDB(t)
		common.OptionMapRWMutex.Lock()
		prior := common.OptionMap
		common.OptionMap = map[string]string{"ProxyAutoTestIntervalMinutes": "60"}
		common.OptionMapRWMutex.Unlock()
		t.Cleanup(func() {
			common.OptionMapRWMutex.Lock()
			common.OptionMap = prior
			common.OptionMapRWMutex.Unlock()
		})
		p := model.ProxyPoolProxy{URL: "http://192.0.2.51:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "203.0.113.51"}
		require.NoError(t, db.Create(&p).Error)
		t.Cleanup(func() {
			proxyUsage.Lock()
			delete(proxyUsage.transfers, p.URL)
			proxyUsage.Unlock()
		})
		route := RelayProxy{URL: p.URL}
		body := route.LeaseBody(io.NopCloser(strings.NewReader(strings.Repeat("x", 64*1024))), true, func() {})
		time.Sleep(time.Second)
		_, err := io.Copy(io.Discard, body)
		require.NoError(t, err)
		require.NoError(t, body.Close())
		page, err := ListPublicProxyObservations(1, 20)
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.NotNil(t, page.Items[0].ThroughputMbps)
		assert.InDelta(t, 0.524288, *page.Items[0].ThroughputMbps, 0.000001)
		assert.Equal(t, time.Now().Unix(), page.Items[0].SpeedMeasuredAt)
		time.Sleep(time.Hour + time.Second)
		page, err = ListPublicProxyObservations(1, 20)
		require.NoError(t, err)
		assert.Empty(t, page.Items, "public observations expire after one configured check interval")
		// Re-checking refreshes health without inventing a new speed measurement.
		require.NoError(t, db.Model(&p).Update("last_tested_at", time.Now().Unix()).Error)
		page, err = ListPublicProxyObservations(1, 20)
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		assert.Nil(t, page.Items[0].ThroughputMbps)
		assert.Zero(t, page.Items[0].SpeedMeasuredAt)
		// A new successful check cannot revive a speed sample from before it.
		body = route.LeaseBody(io.NopCloser(strings.NewReader(strings.Repeat("x", 64*1024))), true, func() {})
		time.Sleep(time.Second)
		_, err = io.Copy(io.Discard, body)
		require.NoError(t, err)
		require.NoError(t, body.Close())
		require.NoError(t, db.Model(&p).Update("last_tested_at", time.Now().Unix()).Error)
		time.Sleep(2 * time.Second)
		require.NoError(t, db.Model(&p).Update("last_tested_at", time.Now().Unix()).Error)
		page, err = ListPublicProxyObservations(1, 20)
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		assert.Nil(t, page.Items[0].ThroughputMbps, "a fresh speed sample still predating health must be hidden")
	})
}

func TestPublicProxyObservationsKeepRowsOnlyWithinOneCheckInterval(t *testing.T) {
	db := healthTestDB(t)
	common.OptionMapRWMutex.Lock()
	prior := common.OptionMap
	common.OptionMap = map[string]string{"ProxyAutoTestIntervalMinutes": "60"}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = prior
		common.OptionMapRWMutex.Unlock()
	})
	now := time.Now()
	rows := []model.ProxyPoolProxy{
		{URL: "http://192.0.2.61:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Add(-59 * time.Minute).Unix(), EgressIP: "203.0.113.61"},
		{URL: "http://192.0.2.62:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: now.Add(-61 * time.Minute).Unix(), EgressIP: "203.0.113.62"},
	}
	require.NoError(t, db.Create(&rows).Error)
	page, err := ListPublicProxyObservations(1, 20)
	require.NoError(t, err)
	assert.Equal(t, 1, page.Total)
	require.Len(t, page.Items, 1)
	assert.Equal(t, "203.0.113.61", page.Items[0].EgressIP)
}

func TestPublicProxyObservationsPaginateBeyondAHealthBatchWithFilteredRows(t *testing.T) {
	db := healthTestDB(t)
	// Cross the 256-row database batch boundary with one row rejected by the
	// service, so a page offset cannot accidentally use raw database positions.
	rows := make([]model.ProxyPoolProxy, 258)
	for i := range rows {
		rows[i] = model.ProxyPoolProxy{
			URL: "http://192.0.2.80:" + strconv.Itoa(1000+i), SourceName: "boundary fixture",
			Enabled: true, LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "203.0.113.80",
		}
	}
	rows[0].EgressIP = "invalid"
	require.NoError(t, db.Create(&rows).Error)
	page, err := ListPublicProxyObservations(257, 1)
	require.NoError(t, err)
	assert.Equal(t, 257, page.Total)
	require.Len(t, page.Items, 1)
	assert.Equal(t, rows[257].Id, page.Items[0].ID)
	assert.Equal(t, "1257", page.Items[0].Port)
}
