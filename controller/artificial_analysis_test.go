package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestGetArtificialAnalysisModelReturnsComparisonModelsAndRank(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.ArtificialAnalysisModel{}, &model.Model{}))
	previousDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previousDB })

	require.NoError(t, model.ReplaceArtificialAnalysisModels([]model.ArtificialAnalysisModel{
		{ExternalId: "gpt-5", Name: "GPT-5", Creator: "OpenAI", Payload: `{"id":"uuid","slug":"gpt-5","name":"GPT-5","evaluations":{"artificial_analysis_intelligence_index":70}}`},
		{ExternalId: "claude-opus-5", Name: "Claude Opus 5", Creator: "Anthropic", Payload: `{"id":"uuid-claude","slug":"claude-opus-5","name":"Claude Opus 5","evaluations":{"artificial_analysis_intelligence_index":85}}`},
	}, 1700000000))

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/artificial-analysis/model?name=gpt-5", nil)
	GetArtificialAnalysisModel(c)

	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			ExternalID   string `json:"external_id"`
			Slug         string `json:"slug"`
			Rank         int    `json:"rank"`
			RankedModels int    `json:"ranked_models"`
			Comparisons  []struct {
				ExternalID string             `json:"external_id"`
				Slug       string             `json:"slug"`
				Name       string             `json:"name"`
				Creator    string             `json:"creator"`
				Metrics    map[string]float64 `json:"metrics"`
			} `json:"comparisons"`
		} `json:"data"`
	}
	require.Equal(t, http.StatusOK, recorder.Code)
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success)
	assert.Equal(t, "gpt-5", payload.Data.ExternalID)
	assert.Equal(t, "gpt-5", payload.Data.Slug)
	assert.Equal(t, 2, payload.Data.Rank)
	assert.Equal(t, 2, payload.Data.RankedModels)
	require.Len(t, payload.Data.Comparisons, 1)
	assert.Equal(t, "claude-opus-5", payload.Data.Comparisons[0].ExternalID)
	assert.Equal(t, "Anthropic", payload.Data.Comparisons[0].Creator)
	assert.Equal(t, 85.0, payload.Data.Comparisons[0].Metrics["evaluations.artificial_analysis_intelligence_index"])
}

func TestGetArtificialAnalysisModelHonorsModelDisableEvenWithExplicitID(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.ArtificialAnalysisModel{}, &model.Model{}))
	previous := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previous })
	require.NoError(t, db.Create(&model.Model{ModelName: "private-aa", ArtificialAnalysisDisabled: true}).Error)
	require.NoError(t, model.ReplaceArtificialAnalysisModels([]model.ArtificialAnalysisModel{
		{ExternalId: "gpt-5", Name: "GPT-5", Payload: `{"slug":"gpt-5","evaluations":{"intelligence_index":70}}`},
	}, 1700000000))
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/artificial-analysis/model?name=private-aa&id=gpt-5", nil)
	GetArtificialAnalysisModel(c)
	var payload struct {
		Success bool `json:"success"`
		Data    any  `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	assert.True(t, payload.Success)
	assert.Nil(t, payload.Data)
}

func TestGetArtificialAnalysisModelUsesCatalogRulePrecedenceForDisable(t *testing.T) {
	for _, test := range []struct {
		name     string
		rows     []model.Model
		disabled bool
	}{
		{"prefix", []model.Model{{ModelName: "gpt-", NameRule: model.NameRulePrefix, ArtificialAnalysisDisabled: true}}, true},
		{"suffix", []model.Model{{ModelName: "-5", NameRule: model.NameRuleSuffix, ArtificialAnalysisDisabled: true}}, true},
		{"contains", []model.Model{{ModelName: "pt-", NameRule: model.NameRuleContains, ArtificialAnalysisDisabled: true}}, true},
		{"exact overrides prefix", []model.Model{{ModelName: "gpt-", NameRule: model.NameRulePrefix, ArtificialAnalysisDisabled: true}, {ModelName: "gpt-5", NameRule: model.NameRuleExact}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			require.NoError(t, err)
			require.NoError(t, db.AutoMigrate(&model.ArtificialAnalysisModel{}, &model.Model{}))
			previous := model.DB
			model.DB = db
			t.Cleanup(func() { model.DB = previous })
			require.NoError(t, db.Create(&test.rows).Error)
			require.NoError(t, model.ReplaceArtificialAnalysisModels([]model.ArtificialAnalysisModel{{ExternalId: "gpt-5", Name: "GPT-5", Payload: `{"slug":"gpt-5"}`}}, 1700000000))
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/artificial-analysis/model?name=gpt-5&id=gpt-5", nil)
			GetArtificialAnalysisModel(c)
			var payload struct {
				Success bool `json:"success"`
				Data    any  `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
			require.True(t, payload.Success)
			assert.Equal(t, test.disabled, payload.Data == nil)
		})
	}
}
