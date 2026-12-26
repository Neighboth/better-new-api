package service

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupArtificialAnalysisDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.ArtificialAnalysisModel{}, &model.ArtificialAnalysisSyncState{}))
	previous := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previous })
	return db
}

func TestParseArtificialAnalysisModelsAndMatchExplicitAndNormalized(t *testing.T) {
	setupArtificialAnalysisDB(t)
	body := []byte(`{"data":[
		{"id":"gpt-5","name":"GPT-5","slug":"gpt-5","model_creator":{"name":"OpenAI"},"evaluations":{"artificial_analysis_intelligence_index":70}},
		{"id":"claude-4-sonnet","name":"Claude 4 Sonnet","slug":"claude-4-sonnet","model_creator":{"name":"Anthropic"},"median":{"median_output_tokens_per_second":120}},
		{"id":"dup-a","name":"Same Name"},
		{"id":"dup-b","name":"Same Name"}
	]}`)
	entries, err := parseArtificialAnalysisModels(body)
	require.NoError(t, err)
	require.Len(t, entries, 4)
	require.NoError(t, model.ReplaceArtificialAnalysisModels(entries, 1700000000))

	found, ok := model.FindArtificialAnalysisModel("openai/gpt-5", "")
	require.True(t, ok)
	assert.Equal(t, "gpt-5", found.ExternalId)
	assert.Equal(t, "OpenAI", found.Creator)
	payload := model.MarshalArtificialAnalysisPayload(found.Payload)
	require.NotNil(t, payload)

	found, ok = model.FindArtificialAnalysisModel("odd-internal-name", "https://artificialanalysis.ai/models/claude-4-sonnet")
	require.True(t, ok)
	assert.Equal(t, "claude-4-sonnet", found.ExternalId)

	_, ok = model.FindArtificialAnalysisModel("Same Name", "")
	assert.False(t, ok, "an ambiguous display name must not pick an arbitrary benchmark entry")

	_, ok = model.FindArtificialAnalysisModel("unknown-model", "")
	assert.False(t, ok)
	_, ok = model.FindArtificialAnalysisModel("gpt-5", "explicit-missing-id")
	assert.False(t, ok, "an explicit id that is missing must not fall back to the name")
}

func TestSyncArtificialAnalysisRespectsDailyRequestCap(t *testing.T) {
	setupArtificialAnalysisDB(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "test-key", r.Header.Get("x-api-key"))
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5","name":"GPT-5","model_creator":{"name":"OpenAI"}}]}`))
	}))
	defer server.Close()
	t.Setenv("ARTIFICIAL_ANALYSIS_API_URL", server.URL)

	setting := operation_setting.GetArtificialAnalysisSetting()
	previousKey, previousLimit, previousInterval := setting.ApiKey, setting.DailyLimit, setting.SyncIntervalMinutes
	setting.ApiKey = "test-key"
	setting.DailyLimit = 2
	setting.SyncIntervalMinutes = 30
	t.Cleanup(func() {
		setting.ApiKey = previousKey
		setting.DailyLimit = previousLimit
		setting.SyncIntervalMinutes = previousInterval
	})

	require.NoError(t, SyncArtificialAnalysisNow(t.Context()))
	require.NoError(t, SyncArtificialAnalysisNow(t.Context()))
	err := SyncArtificialAnalysisNow(t.Context())
	require.ErrorIs(t, err, ErrArtificialAnalysisDailyLimit)
	assert.EqualValues(t, 2, calls.Load())
	status := GetArtificialAnalysisStatus()
	assert.Equal(t, 2, status.RequestsToday)
	assert.Zero(t, status.RemainingToday)
	assert.Equal(t, 1, status.TotalModels)
	assert.Greater(t, status.LastSuccessAt, int64(0))
}
