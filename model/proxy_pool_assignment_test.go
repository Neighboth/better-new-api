/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

package model

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteAllProxyPoolAssignmentsRemovesEverything(t *testing.T) {
	truncateTables(t)
	DB.Exec("DELETE FROM proxy_pool_assignments")
	DB.Exec("DELETE FROM proxy_pool_proxies")

	// Two channels, two proxies, assignments scattered across both.
	now := int64(1000)
	proxies := []ProxyPoolProxy{
		{Name: "p1", URL: "socks5://p1.example:3128", ProxyType: "standard", Enabled: true},
		{Name: "p2", URL: "socks5://p2.example:3128", ProxyType: "standard", Enabled: true},
		{Name: "p3", URL: "socks5://p3.example:3128", ProxyType: "standard", Enabled: true},
	}
	for i := range proxies {
		require.NoError(t, DB.Create(&proxies[i]).Error)
	}
	assignments := []ProxyPoolAssignment{
		{ChannelId: 10, KeyIndex: 0, ProxyId: proxies[0].Id, CreatedAt: now, UpdatedAt: now},
		{ChannelId: 10, KeyIndex: 1, ProxyId: proxies[1].Id, CreatedAt: now, UpdatedAt: now},
		{ChannelId: 20, KeyIndex: 0, ProxyId: proxies[2].Id, CreatedAt: now, UpdatedAt: now},
		{ChannelId: 30, KeyIndex: 0, ProxyId: proxies[0].Id, CreatedAt: now, UpdatedAt: now},
	}
	for i := range assignments {
		require.NoError(t, DB.Create(&assignments[i]).Error)
	}

	require.NoError(t, DeleteAllProxyPoolAssignments())

	var remaining int64
	require.NoError(t, DB.Model(&ProxyPoolAssignment{}).Count(&remaining).Error)
	require.Equal(t, int64(0), remaining)
}

func TestDeleteProxyPoolAssignmentsChannelScoped(t *testing.T) {
	truncateTables(t)
	DB.Exec("DELETE FROM proxy_pool_assignments")
	DB.Exec("DELETE FROM proxy_pool_proxies")

	now := int64(1000)
	proxies := []ProxyPoolProxy{
		{Name: "p1", URL: "socks5://p1.example:3128", ProxyType: "standard", Enabled: true},
		{Name: "p2", URL: "socks5://p2.example:3128", ProxyType: "standard", Enabled: true},
	}
	for i := range proxies {
		require.NoError(t, DB.Create(&proxies[i]).Error)
	}
	assignments := []ProxyPoolAssignment{
		{ChannelId: 10, KeyIndex: 0, ProxyId: proxies[0].Id, CreatedAt: now, UpdatedAt: now},
		{ChannelId: 10, KeyIndex: 1, ProxyId: proxies[1].Id, CreatedAt: now, UpdatedAt: now},
		{ChannelId: 20, KeyIndex: 0, ProxyId: proxies[0].Id, CreatedAt: now, UpdatedAt: now},
	}
	for i := range assignments {
		require.NoError(t, DB.Create(&assignments[i]).Error)
	}

	require.NoError(t, DeleteProxyPoolAssignments(10))

	var remaining []ProxyPoolAssignment
	require.NoError(t, DB.Order("id ASC").Find(&remaining).Error)
	require.Len(t, remaining, 1)
	require.Equal(t, 20, remaining[0].ChannelId)
}

func TestProxyPoolPagedListShowsOnlyManualRows(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM proxy_pool_assignments").Error)
	require.NoError(t, DB.Exec("DELETE FROM proxy_pool_proxies").Error)
	t.Cleanup(func() {
		DB.Exec("DELETE FROM proxy_pool_assignments")
		DB.Exec("DELETE FROM proxy_pool_proxies")
	})
	rows := []ProxyPoolProxy{
		{Name: "manual", URL: "http://192.0.2.1:8080", Enabled: true},
		{Name: "public", URL: "http://192.0.2.2:8080", SourceName: "fixture-source", Enabled: true},
		{Name: "manual-disabled", URL: "http://192.0.2.3:8080", Enabled: false},
	}
	require.NoError(t, DB.Create(&rows).Error)

	result, err := ListProxyPoolProxiesPaged(1, 20, "", "")
	require.NoError(t, err)
	assert.EqualValues(t, 2, result.Total)
	assert.EqualValues(t, 1, result.EnabledCount)
	require.Len(t, result.Items, 2)
	for _, item := range result.Items {
		assert.Empty(t, item.SourceName)
	}

	filtered, err := ListProxyPoolProxiesPaged(1, 20, "", "enabled")
	require.NoError(t, err)
	require.Len(t, filtered.Items, 1)
	assert.Equal(t, "manual", filtered.Items[0].Name)
}

func TestProxyAutoTestBatchPrioritizesManualRowsOverLargerPublicQueue(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM proxy_pool_proxies").Error)
	t.Cleanup(func() { DB.Exec("DELETE FROM proxy_pool_proxies") })
	now := time.Now().Unix()
	publicRows := make([]ProxyPoolProxy, 64)
	for i := range publicRows {
		publicRows[i] = ProxyPoolProxy{
			Name: "public", URL: "http://192.0.2.10:" + strconv.Itoa(1000+i),
			SourceName: "fixture-source", Enabled: true, LastTestedAt: 10 + int64(i),
		}
	}
	require.NoError(t, DB.Create(&publicRows).Error)
	manual := ProxyPoolProxy{Name: "manual", URL: "http://192.0.2.9:8080", Enabled: true, LastTestedAt: now}
	require.NoError(t, DB.Create(&manual).Error)

	batch, err := ProxyAutoTestBatch(t.Context(), now, 0, 0)
	require.NoError(t, err)
	require.NotEmpty(t, batch)
	assert.Equal(t, manual.Id, batch[0].Id, "manual rows must not be starved by the public inventory queue")
}

func TestBatchDeleteProxyPoolProxiesRemovesAssignmentsAndKeepsUnselected(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM proxy_pool_assignments").Error)
	require.NoError(t, DB.Exec("DELETE FROM proxy_pool_proxies").Error)
	t.Cleanup(func() {
		DB.Exec("DELETE FROM proxy_pool_assignments")
		DB.Exec("DELETE FROM proxy_pool_proxies")
	})
	rows := make([]ProxyPoolProxy, 1203)
	for i := range rows {
		rows[i] = ProxyPoolProxy{Name: "bulk", URL: "http://192.0.2.20:" + strconv.Itoa(2000+i), Enabled: true}
	}
	keep := ProxyPoolProxy{Name: "keep", URL: "http://192.0.2.21:8080", Enabled: true}
	require.NoError(t, DB.Create(&rows).Error)
	require.NoError(t, DB.Create(&keep).Error)
	require.NoError(t, DB.Create(&ProxyPoolAssignment{ChannelId: 9, KeyIndex: 0, ProxyId: rows[0].Id}).Error)
	require.NoError(t, DB.Create(&ProxyPoolAssignment{ChannelId: 9, KeyIndex: 1, ProxyId: keep.Id}).Error)

	ids := make([]int, 0, len(rows)+2)
	for _, row := range rows {
		ids = append(ids, row.Id)
	}
	ids = append(ids, -1, rows[0].Id)
	deleted, err := DeleteProxyPoolProxies(ids)
	require.NoError(t, err)
	assert.EqualValues(t, len(rows), deleted)

	var proxies []ProxyPoolProxy
	require.NoError(t, DB.Find(&proxies).Error)
	require.Len(t, proxies, 1)
	assert.Equal(t, keep.Id, proxies[0].Id)
	var assignments []ProxyPoolAssignment
	require.NoError(t, DB.Find(&assignments).Error)
	require.Len(t, assignments, 1)
	assert.Equal(t, keep.Id, assignments[0].ProxyId)
}

func TestPruneProxySourceSweepRemovesOnlyUnseenUnassignedFreshSourceRows(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM proxy_pool_assignments").Error)
	require.NoError(t, DB.Exec("DELETE FROM proxy_pool_proxies").Error)
	t.Cleanup(func() {
		DB.Exec("DELETE FROM proxy_pool_assignments")
		DB.Exec("DELETE FROM proxy_pool_proxies")
	})
	rows := []ProxyPoolProxy{
		{Name: "removed", URL: "http://192.0.2.31:8080", SourceName: "fresh-source", SourceSweep: "old", Enabled: true},
		{Name: "current", URL: "http://192.0.2.32:8080", SourceName: "fresh-source", SourceSweep: "new", Enabled: true},
		{Name: "bound", URL: "http://192.0.2.33:8080", SourceName: "fresh-source", SourceSweep: "old", Enabled: true},
		{Name: "other-source", URL: "http://192.0.2.34:8080", SourceName: "stale-source", SourceSweep: "old", Enabled: true},
	}
	require.NoError(t, DB.Create(&rows).Error)
	require.NoError(t, DB.Create(&ProxyPoolAssignment{ChannelId: 7, KeyIndex: 0, ProxyId: rows[2].Id}).Error)

	removed, err := PruneProxySourceSweep("new", []string{"fresh-source"})
	require.NoError(t, err)
	assert.Equal(t, 1, removed)

	var remaining []ProxyPoolProxy
	require.NoError(t, DB.Order("id ASC").Find(&remaining).Error)
	require.Len(t, remaining, 3)
	for _, row := range remaining {
		assert.NotEqual(t, "removed", row.Name)
	}
}
