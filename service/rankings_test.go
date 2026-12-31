package service

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildRankedModelsPreservesRealRequestAndAverageStats(t *testing.T) {
	totals := []model.RankingQuotaTotal{
		{ModelName: "chat-a", TotalTokens: 300, Requests: 3, Quota: 90},
		{ModelName: "chat-b", TotalTokens: 100, Requests: 0},
	}
	rows := buildRankedModels(totals, 400, map[string]int{}, map[string]int64{}, map[string]rankingModelMeta{}, false)
	require.Len(t, rows, 2)
	assert.Equal(t, int64(3), rows[0].Requests)
	assert.Equal(t, int64(90), rows[0].TotalQuota)
	assert.Equal(t, int64(100), rows[0].AvgTokens)
	assert.Equal(t, int64(0), rows[1].AvgTokens)
	assert.Equal(t, 0.75, rows[0].Share)
}
