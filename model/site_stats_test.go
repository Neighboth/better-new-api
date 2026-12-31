package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cleanSiteStatsTables empties the tables that the site statistics read so
// that the assertions of this file never see the rows of another test.
func cleanSiteStatsTables(t *testing.T) {
	t.Helper()
	clean := func() {
		DB.Exec("DELETE FROM logs")
		DB.Exec("DELETE FROM users")
		DB.Exec("DELETE FROM channels")
		DB.Exec("DELETE FROM byog_nodes")
	}
	clean()
	t.Cleanup(clean)
}

func TestGetSiteStatsSeriesCarriesTokenSplitsAndByog(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Log{}, &User{}, &ByogNode{}))
	cleanSiteStatsTables(t)

	now := time.Now().Unix()
	users := []User{{Username: "alice", AffCode: "aff-alice", Status: 1}, {Username: "bob", AffCode: "aff-bob", Status: 1}}
	require.NoError(t, DB.Create(&users).Error)

	logs := []Log{
		{
			UserId: users[0].Id, Username: "alice", CreatedAt: now - 3600,
			Type: LogTypeConsume, ModelName: "gpt-4o", TokenName: "alice-key",
			ChannelId: 5, Group: "default", Ip: "10.0.0.1",
			Quota: 700, PromptTokens: 100, CompletionTokens: 40, UseTime: 1200,
			Other: `{"byog":true}`, // A provider channel is never a BYOG request.
		},
		{
			UserId: users[1].Id, Username: "bob", CreatedAt: now - 1800,
			Type: LogTypeConsume, ModelName: "byog-qwen", TokenName: "bob-key",
			ChannelId: 0, Group: "default", Ip: "10.0.0.2",
			Quota: 300, PromptTokens: 50, CompletionTokens: 10, UseTime: 800,
			Other: `{"byog":true,"admin_info":{}}`,
		},
		{UserId: users[0].Id, Username: "alice", CreatedAt: now - 900, Type: LogTypeError, Content: "upstream timeout"},
	}
	require.NoError(t, DB.Create(&logs).Error)

	f := SiteStatsFilter{StartTs: now - 86400, EndTs: now + 60, TzOffsetSec: 0}

	// The day buckets can split around the UTC midnight, the totals of every
	// bucket together are the stable assertion.
	series, err := GetSiteStatsSeries(f, 86400)
	require.NoError(t, err)
	var requests, tokens, prompt, completion, quota, byog int64
	for _, row := range series {
		requests += row.Requests
		tokens += row.Tokens
		prompt += row.PromptTokens
		completion += row.CompletionTokens
		quota += row.Quota
		byog += row.ByogRequests
	}
	assert.Equal(t, int64(2), requests)
	assert.Equal(t, int64(200), tokens)
	assert.Equal(t, int64(150), prompt)
	assert.Equal(t, int64(50), completion)
	assert.Equal(t, int64(1000), quota)
	assert.Equal(t, int64(1), byog)

	// The day and the user pairs of the week and the month merge carry the
	// same columns.
	pairs, err := GetSiteStatsDayUserPairs(f)
	require.NoError(t, err)
	var pairRequests, pairPrompt, pairCompletion, pairByog int64
	for _, pair := range pairs {
		pairRequests += pair.Requests
		pairPrompt += pair.PromptTokens
		pairCompletion += pair.CompletionTokens
		pairByog += pair.ByogRequests
	}
	assert.Equal(t, int64(2), pairRequests)
	assert.Equal(t, int64(150), pairPrompt)
	assert.Equal(t, int64(50), pairCompletion)
	assert.Equal(t, int64(1), pairByog)

	summary, err := GetSiteStatsSummary(f)
	require.NoError(t, err)
	assert.Equal(t, int64(2), summary.Requests)
	assert.Equal(t, int64(150), summary.PromptTokens)
	assert.Equal(t, int64(50), summary.CompletionTokens)
	assert.Equal(t, int64(200), summary.Tokens)
	assert.Equal(t, int64(1000), summary.Quota)
	assert.Equal(t, int64(2), summary.UniqueUsers)
	assert.Equal(t, int64(1), summary.ByogRequests)
	assert.InDelta(t, 1000.0, summary.AvgUseTimeSecond, 0.01)
}

func TestGetSiteStatsTopGroupsUsesTheGroupColumn(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Log{}, &User{}))
	cleanSiteStatsTables(t)

	now := time.Now().Unix()
	user := User{Username: "carol", AffCode: "aff-carol", Status: 1}
	require.NoError(t, DB.Create(&user).Error)
	logs := []Log{
		{UserId: user.Id, Username: "carol", CreatedAt: now - 3600, Type: LogTypeConsume, ModelName: "gpt-4o", Group: "default", Quota: 100, PromptTokens: 10, CompletionTokens: 5},
		{UserId: user.Id, Username: "carol", CreatedAt: now - 1800, Type: LogTypeConsume, ModelName: "gpt-4o", Group: "vip", Quota: 200, PromptTokens: 20, CompletionTokens: 5},
		{UserId: user.Id, Username: "carol", CreatedAt: now - 900, Type: LogTypeConsume, ModelName: "gpt-4o", Group: "vip", Quota: 300, PromptTokens: 30, CompletionTokens: 5},
	}
	require.NoError(t, DB.Create(&logs).Error)

	f := SiteStatsFilter{StartTs: now - 86400, EndTs: now + 60, TzOffsetSec: 0}

	// TestMain runs initCol so the quoted group column of the dialect is in
	// place, the ranking must answer without an error.
	groups, err := GetSiteStatsTopGroups(f, "requests", "desc", 10)
	require.NoError(t, err)
	require.Len(t, groups, 2)
	assert.Equal(t, "vip", groups[0].GroupName)
	assert.Equal(t, int64(2), groups[0].Requests)
	assert.Equal(t, "default", groups[1].GroupName)
	assert.Equal(t, int64(1), groups[1].Requests)

	// The group filter of the request applies on the same column.
	filtered := f
	filtered.Group = "vip"
	summary, err := GetSiteStatsSummary(filtered)
	require.NoError(t, err)
	assert.Equal(t, int64(2), summary.Requests)
	assert.Equal(t, int64(500), summary.Quota)
}

func TestGetSiteStatsByogDistributions(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&ByogNode{}, &User{}))
	cleanSiteStatsTables(t)

	now := time.Now().Unix()
	user := User{Username: "dave", AffCode: "aff-dave", Status: 1}
	require.NoError(t, DB.Create(&user).Error)
	nodes := []ByogNode{
		{NodeId: "dist-n1", UserId: user.Id, HWID: "hw-dist-1", DeviceName: "dave-desktop", DeviceType: "desktop", Country: "Turkey", Status: "online", LastHeartbeatAt: now},
		{NodeId: "dist-n2", UserId: user.Id, HWID: "hw-dist-2", DeviceName: "dave-phone", DeviceType: "mobile", Country: "Germany", Status: "offline"},
		{NodeId: "dist-n3", UserId: user.Id, HWID: "hw-dist-3", DeviceName: "dave-tablet", DeviceType: "mobile", Country: "Germany", Status: "paused"},
		{NodeId: "dist-n4", UserId: user.Id, HWID: "hw-dist-4", DeviceName: "dave-empty", DeviceType: "", Country: "", Status: "offline"},
	}
	require.NoError(t, DB.Create(&nodes).Error)
	// GORM applies schema defaults on zero-valued fields during Create.
	require.NoError(t, DB.Model(&ByogNode{}).Where("node_id = ?", "dist-n4").Updates(map[string]interface{}{"device_type": "", "country": ""}).Error)

	deviceTypes, err := GetSiteStatsByogDeviceTypes()
	require.NoError(t, err)
	require.Len(t, deviceTypes, 2)
	assert.Equal(t, "mobile", deviceTypes[0].Name)
	assert.Equal(t, int64(2), deviceTypes[0].Count)
	assert.Equal(t, "desktop", deviceTypes[1].Name)
	assert.Equal(t, int64(1), deviceTypes[1].Count)

	countries, err := GetSiteStatsByogCountries(10)
	require.NoError(t, err)
	require.Len(t, countries, 2)
	assert.Equal(t, "Germany", countries[0].Name)
	assert.Equal(t, int64(2), countries[0].Count)
	assert.Equal(t, "Turkey", countries[1].Name)
}

func TestGetSiteStatsTopClientsSeparatesApplicationsFromKeys(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Log{}))
	cleanSiteStatsTables(t)
	now := time.Now().Unix()
	logs := []Log{
		{UserId: 1, CreatedAt: now - 5, Type: LogTypeConsume, ModelName: "test", TokenName: "my-key", ClientName: "Roo Code", PromptTokens: 10, CompletionTokens: 5, Quota: 9},
		{UserId: 1, CreatedAt: now - 4, Type: LogTypeConsume, ModelName: "test", TokenName: "my-key", ClientName: "Claude Code", PromptTokens: 20, CompletionTokens: 7, Quota: 8},
		{UserId: 2, CreatedAt: now - 3, Type: LogTypeConsume, ModelName: "other", TokenName: "other-key", ClientName: "", PromptTokens: 2},
	}
	require.NoError(t, DB.Create(&logs).Error)
	filter := SiteStatsFilter{StartTs: now - 60, EndTs: now + 60, UserIds: []int{1}}
	clients, err := GetSiteStatsTopClients(filter, "tokens", "desc", 10)
	require.NoError(t, err)
	require.Len(t, clients, 2)
	assert.Equal(t, "Claude Code", clients[0].ClientName)
	assert.Equal(t, int64(27), clients[0].Tokens)
	assert.Equal(t, "Roo Code", clients[1].ClientName)
	keys, err := GetSiteStatsTopTokens(filter, "tokens", "desc", 10)
	require.NoError(t, err)
	require.Len(t, keys, 1)
	assert.Equal(t, "my-key", keys[0].TokenName)
	assert.Equal(t, int64(2), keys[0].Requests)
	all, err := GetSiteStatsTopClients(SiteStatsFilter{StartTs: now - 60, EndTs: now + 60}, "requests", "desc", 10)
	require.NoError(t, err)
	require.Len(t, all, 3)
}

func TestAggregateSiteStatsSinglePassMatchesSQLResults(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Log{}, &User{}, &Channel{}))
	cleanSiteStatsTables(t)

	now := time.Now().Unix()
	users := []User{
		{Username: "alice", AffCode: "aff-sp-1", Status: 1},
		{Username: "bob", AffCode: "aff-sp-2", Status: 1},
	}
	require.NoError(t, DB.Create(&users).Error)

	logs := []Log{
		{
			UserId: users[0].Id, Username: "alice", CreatedAt: now - 3600,
			Type: LogTypeConsume, ModelName: "gpt-4o", TokenName: "alice-key", ClientName: "Cursor",
			ChannelId: 7, Group: "vip", Ip: "10.0.0.1",
			Quota: 700, PromptTokens: 100, CompletionTokens: 40, UseTime: 1200,
		},
		{
			UserId: users[1].Id, Username: "bob", CreatedAt: now - 1800,
			Type: LogTypeConsume, ModelName: "byog-qwen", TokenName: "bob-key", ClientName: "Roo Code",
			ChannelId: 0, Group: "default", Ip: "10.0.0.2",
			Quota: 300, PromptTokens: 50, CompletionTokens: 10, UseTime: 800,
			Other: `{"byog":true}`,
		},
		{UserId: users[0].Id, Username: "alice", CreatedAt: now - 900, Type: LogTypeError, Content: "upstream timeout"},
	}
	require.NoError(t, DB.Create(&logs).Error)

	f := SiteStatsFilter{StartTs: now - 86400, EndTs: now + 60, TzOffsetSec: 0}
	sp, err := AggregateSiteStatsSinglePass(f, "day", 86400, 86400, "requests", "desc", 10)
	require.NoError(t, err)
	require.NotNil(t, sp)

	assert.Equal(t, int64(2), sp.Summary.Requests)
	assert.Equal(t, int64(150), sp.Summary.PromptTokens)
	assert.Equal(t, int64(50), sp.Summary.CompletionTokens)
	assert.Equal(t, int64(200), sp.Summary.Tokens)
	assert.Equal(t, int64(1000), sp.Summary.Quota)
	assert.Equal(t, int64(2), sp.Summary.UniqueUsers)
	assert.Equal(t, int64(1), sp.Summary.ByogRequests)
	assert.InDelta(t, 1000.0, sp.Summary.AvgUseTimeSecond, 0.01)
	assert.Len(t, sp.ErrorRows, 1)
	assert.Len(t, sp.TopModels, 2)
	assert.Len(t, sp.TopUsers, 2)
	assert.Len(t, sp.TopGroups, 2)
	assert.Len(t, sp.TopClients, 2)
	assert.Len(t, sp.TopTokens, 2)
	assert.Len(t, sp.TopIps, 2)

	additional := []Log{
		{UserId: users[1].Id, CreatedAt: now - 60, Type: LogTypeConsume, ModelName: "byog-qwen", ChannelId: 0, Other: `{"byog":false}`},
		{UserId: users[1].Id, CreatedAt: now - 48*3600, Type: LogTypeConsume, ChannelId: 0, Other: `{"byog":true}`},
		{UserId: users[1].Id, CreatedAt: now - 60, Type: LogTypeError, ChannelId: 0, Other: `{"byog":true}`},
	}
	require.NoError(t, DB.Create(&additional).Error)
	for _, tc := range []struct {
		name   string
		filter SiteStatsFilter
	}{
		{name: "all", filter: f},
		{name: "provider channel", filter: SiteStatsFilter{StartTs: f.StartTs, EndTs: f.EndTs, ChannelId: 7}},
		{name: "model", filter: SiteStatsFilter{StartTs: f.StartTs, EndTs: f.EndTs, ModelName: "qwen"}},
		{name: "group", filter: SiteStatsFilter{StartTs: f.StartTs, EndTs: f.EndTs, Group: "default"}},
		{name: "user", filter: SiteStatsFilter{StartTs: f.StartTs, EndTs: f.EndTs, UserIds: []int{users[1].Id}}},
		{name: "excluded user", filter: SiteStatsFilter{StartTs: f.StartTs, EndTs: f.EndTs, ExcludeUserIds: []int{users[1].Id}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actual, err := AggregateSiteStatsSinglePass(tc.filter, "day", 86400, 86400, "requests", "desc", 10)
			require.NoError(t, err)
			expectedSummary, err := GetSiteStatsSummary(tc.filter)
			require.NoError(t, err)
			assert.Equal(t, *expectedSummary, actual.Summary)
			expectedSeries, err := GetSiteStatsSeries(tc.filter, 86400)
			require.NoError(t, err)
			assert.ElementsMatch(t, expectedSeries, actual.Series)
		})
	}
}
