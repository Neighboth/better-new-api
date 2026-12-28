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

func TestFindArtificialAnalysisModelMatchesUuidAndSlugPayload(t *testing.T) {
	setupArtificialAnalysisDB(t)
	body := []byte(`{"data":[
		{"id":"0b6a6e4e-1111-2222-3333-444455556666","slug":"gpt-5-2","name":"GPT-5.2","model_creator":{"name":"OpenAI"},"evaluations":{"artificial_analysis_intelligence_index":82}},
		{"id":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee","slug":"claude-opus-5","name":"Claude Opus 5","model_creator":{"name":"Anthropic"},"pricing":{"price_1m_input_tokens":5}}
	]}`)
	entries, err := parseArtificialAnalysisModels(body)
	require.NoError(t, err)
	require.NoError(t, model.ReplaceArtificialAnalysisModels(entries, 1700000000))

	found, ok := model.FindArtificialAnalysisModel("", "https://artificialanalysis.ai/models/gpt-5-2")
	require.True(t, ok, "explicit AA model link uses the slug, not the UUID")
	assert.Equal(t, "GPT-5.2", found.Name)

	found, ok = model.FindArtificialAnalysisModel("", "0b6a6e4e-1111-2222-3333-444455556666")
	require.True(t, ok, "raw UUID must also match the cached entry")
	assert.Equal(t, "GPT-5.2", found.Name)

	found, ok = model.FindArtificialAnalysisModel("anthropic/claude-opus-5", "")
	require.True(t, ok, "model name should match the cached slug alias")
	assert.Equal(t, "Claude Opus 5", found.Name)
}

func TestSyncArtificialAnalysisFollowsPaginationAndUsesSupportedEndpoint(t *testing.T) {
	setupArtificialAnalysisDB(t)
	var pages []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages = append(pages, r.URL.Query().Get("page"))
		assert.Equal(t, "/free", r.URL.Path) // env override URL path is unchanged here
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`{"tier":"free","pagination":{"page":1,"page_size":1,"total_pages":2,"has_more":true},"data":[{"id":"gpt-5","name":"GPT-5","slug":"gpt-5"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"tier":"free","pagination":{"page":2,"page_size":1,"total_pages":2,"has_more":false},"data":[{"id":"claude-4","name":"Claude 4","slug":"claude-4"}]}`))
	}))
	defer server.Close()
	t.Setenv("ARTIFICIAL_ANALYSIS_API_URL", server.URL+"/free")

	setting := operation_setting.GetArtificialAnalysisSetting()
	previousKey, previousLimit, previousInterval := setting.ApiKey, setting.DailyLimit, setting.SyncIntervalMinutes
	setting.ApiKey = "test-key"
	setting.DailyLimit = 90
	setting.SyncIntervalMinutes = 30
	t.Cleanup(func() {
		setting.ApiKey = previousKey
		setting.DailyLimit = previousLimit
		setting.SyncIntervalMinutes = previousInterval
	})

	require.NoError(t, SyncArtificialAnalysisNow(t.Context()))
	assert.Equal(t, []string{"1", "2"}, pages)
	status := GetArtificialAnalysisStatus()
	assert.Equal(t, 2, status.RequestsToday)
	assert.Equal(t, 2, status.TotalModels)
	models, err := model.ListArtificialAnalysisModels()
	require.NoError(t, err)
	assert.Len(t, models, 2)
}

func TestArtificialAnalysisProEndpointFallsBackToFreeOnForbidden(t *testing.T) {
	setupArtificialAnalysisDB(t)
	var paths []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/pro" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"pro required"}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5","name":"GPT-5"}]}`))
	}))
	defer server.Close()
	previousPro, previousFree := artificialAnalysisProURL, artificialAnalysisFreeURL
	artificialAnalysisProURL = server.URL + "/pro"
	artificialAnalysisFreeURL = server.URL + "/free"
	t.Cleanup(func() {
		artificialAnalysisProURL = previousPro
		artificialAnalysisFreeURL = previousFree
	})
	t.Setenv("ARTIFICIAL_ANALYSIS_API_URL", "")

	setting := operation_setting.GetArtificialAnalysisSetting()
	previousKey, previousLimit := setting.ApiKey, setting.DailyLimit
	setting.ApiKey = "free-tier-key"
	setting.DailyLimit = 90
	t.Cleanup(func() {
		setting.ApiKey = previousKey
		setting.DailyLimit = previousLimit
	})

	require.NoError(t, SyncArtificialAnalysisNow(t.Context()))
	assert.Equal(t, []string{"/pro", "/free"}, paths)
	status := GetArtificialAnalysisStatus()
	assert.Equal(t, 2, status.RequestsToday)
	assert.Equal(t, 1, status.TotalModels)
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
