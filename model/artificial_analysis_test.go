package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupArtificialAnalysisModelTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&ArtificialAnalysisModel{}))
	previous := DB
	DB = db
	t.Cleanup(func() { DB = previous })
	return db
}

func TestBuildArtificialAnalysisComparisonSelectsLeadersPeersAndNearestModels(t *testing.T) {
	setupArtificialAnalysisModelTestDB(t)
	entries := []ArtificialAnalysisModel{
		{ExternalId: "gpt-5", Name: "GPT-5", Creator: "OpenAI", Payload: `{"id":"uuid-gpt-5","slug":"gpt-5","name":"GPT-5","model_creator":{"name":"OpenAI"},"evaluations":{"artificial_analysis_intelligence_index":70,"artificial_analysis_coding_index":60},"pricing":{"price_1m_input_tokens":1.25,"price_1m_output_tokens":10},"median":{"median_output_tokens_per_second":100}}`},
		{ExternalId: "gpt-5-mini", Name: "GPT-5 Mini", Creator: "OpenAI", Payload: `{"id":"uuid-mini","slug":"gpt-5-mini","name":"GPT-5 Mini","evaluations":{"artificial_analysis_intelligence_index":60}}`},
		{ExternalId: "claude-opus-5", Name: "Claude Opus 5", Creator: "Anthropic", Payload: `{"id":"uuid-claude","slug":"claude-opus-5","name":"Claude Opus 5","evaluations":{"artificial_analysis_intelligence_index":85}}`},
		{ExternalId: "gemini-5", Name: "Gemini 5", Creator: "Google", Payload: `{"id":"uuid-gemini","slug":"gemini-5","name":"Gemini 5","evaluations":{"artificial_analysis_intelligence_index":80}}`},
		{ExternalId: "llama-5", Name: "Llama 5", Creator: "Meta", Payload: `{"id":"uuid-llama","slug":"llama-5","name":"Llama 5","evaluations":{"artificial_analysis_intelligence_index":72}}`},
		{ExternalId: "low-1", Name: "Low 1", Creator: "Acme", Payload: `{"id":"uuid-low","slug":"low-1","name":"Low 1","evaluations":{"artificial_analysis_intelligence_index":30}}`},
		{ExternalId: "bad-json", Name: "Bad", Creator: "Acme", Payload: `{not-json`},
		{ExternalId: "empty", Name: "Empty", Creator: "OpenAI", Payload: `{"id":"empty","name":"Empty"}`},
	}
	require.NoError(t, ReplaceArtificialAnalysisModels(entries, 1700000000))
	current, ok := FindArtificialAnalysisModel("gpt-5", "")
	require.True(t, ok)

	result := BuildArtificialAnalysisComparison(current, 4)
	assert.Equal(t, 4, result.Rank)
	assert.Equal(t, 6, result.RankedModels)
	require.Len(t, result.Comparisons, 4)
	ids := make([]string, 0, len(result.Comparisons))
	for _, comparison := range result.Comparisons {
		ids = append(ids, comparison.ExternalId)
		assert.NotEqual(t, "gpt-5", comparison.ExternalId)
		assert.NotEmpty(t, comparison.Slug)
		assert.NotEmpty(t, comparison.Metrics)
	}
	assert.ElementsMatch(t, []string{"claude-opus-5", "gpt-5-mini", "llama-5", "gemini-5"}, ids)
	assert.Contains(t, result.Comparisons, ArtificialAnalysisComparison{
		ExternalId: "claude-opus-5",
		Slug:       "claude-opus-5",
		Name:       "Claude Opus 5",
		Creator:    "Anthropic",
		Metrics:    map[string]float64{"evaluations.artificial_analysis_intelligence_index": 85},
	})
}

func TestBuildArtificialAnalysisComparisonHandlesMissingAndMalformedInput(t *testing.T) {
	setupArtificialAnalysisModelTestDB(t)
	assert.Empty(t, BuildArtificialAnalysisComparison(nil, 12).Comparisons)

	require.NoError(t, ReplaceArtificialAnalysisModels([]ArtificialAnalysisModel{
		{ExternalId: "current", Name: "Current", Payload: `{"evaluations":{"artificial_analysis_intelligence_index":50}}`},
		{ExternalId: "malformed", Name: "Malformed", Payload: `not json`},
	}, 1700000000))
	current, ok := FindArtificialAnalysisModel("current", "")
	require.True(t, ok)
	result := BuildArtificialAnalysisComparison(current, 12)
	assert.Empty(t, result.Comparisons)
	assert.Equal(t, 1, result.Rank)
	assert.Equal(t, 1, result.RankedModels)
}
