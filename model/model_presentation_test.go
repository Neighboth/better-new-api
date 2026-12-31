package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestModelPresentationMetadataPersistsAndCanBeCleared(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	previous := DB
	DB = db
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { DB = previous; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&Model{}))
	var entry Model
	require.NoError(t, common.Unmarshal([]byte(`{"model_name":"catalog-model","status":1,"artificial_analysis_disabled":true,"input_modalities":["text","image"],"output_modalities":["audio"],"official_status_provider":"claude","official_status_component":"api"}`), &entry))
	require.NoError(t, entry.Insert())
	stored, err := GetModelMetaExact("catalog-model")
	require.NoError(t, err)
	raw, err := common.Marshal(stored)
	require.NoError(t, err)
	var response map[string]any
	require.NoError(t, common.Unmarshal(raw, &response))
	assert.Equal(t, true, response["artificial_analysis_disabled"])
	assert.Equal(t, []any{"text", "image"}, response["input_modalities"])
	assert.Equal(t, []any{"audio"}, response["output_modalities"])
	assert.Equal(t, "claude", response["official_status_provider"])
	assert.Equal(t, "api", response["official_status_component"])

	require.NoError(t, common.Unmarshal([]byte(`{"artificial_analysis_disabled":false,"input_modalities":[],"output_modalities":[],"official_status_provider":"","official_status_component":""}`), stored))
	require.NoError(t, stored.Update())
	cleared, err := GetModelMetaExact("catalog-model")
	require.NoError(t, err)
	raw, err = common.Marshal(cleared)
	require.NoError(t, err)
	require.NoError(t, common.Unmarshal(raw, &response))
	assert.Equal(t, false, response["artificial_analysis_disabled"])
	assert.Empty(t, response["input_modalities"])
	assert.Empty(t, response["output_modalities"])
	assert.Empty(t, response["official_status_provider"])
	assert.Empty(t, response["official_status_component"])
}

func TestModelPresentationRejectsUnsupportedModalities(t *testing.T) {
	meta := Model{ModelName: "bad-modality", InputModalities: []string{"executable"}}
	assert.Error(t, meta.NormalizePresentation())
	meta.InputModalities = []string{" Text ", "image", "text"}
	meta.OutputModalities = []string{"AUDIO"}
	require.NoError(t, meta.NormalizePresentation())
	assert.Equal(t, []string{"text", "image"}, meta.InputModalities)
	assert.Equal(t, []string{"audio"}, meta.OutputModalities)
}

func TestPricingPublishesModelPresentationMetadata(t *testing.T) {
	resetPricingEndpointTestTables(t)
	insertPricingEndpointChannel(t, 781, constant.ChannelTypeOpenAI, dto.ChannelOtherSettings{})
	insertPricingEndpointAbility(t, 781, "catalog-model")
	var entry Model
	require.NoError(t, common.Unmarshal([]byte(`{"model_name":"catalog-model","status":1,"artificial_analysis_disabled":true,"input_modalities":["image"],"output_modalities":["text"],"official_status_provider":"deepseek","official_status_component":"api"}`), &entry))
	require.NoError(t, entry.Insert())
	InitChannelCache()
	InvalidatePricingCache()
	var found bool
	for _, price := range GetPricing() {
		if price.ModelName != "catalog-model" {
			continue
		}
		found = true
		raw, err := common.Marshal(price)
		require.NoError(t, err)
		var response map[string]any
		require.NoError(t, common.Unmarshal(raw, &response))
		assert.Equal(t, true, response["artificial_analysis_disabled"])
		assert.Equal(t, []any{"image"}, response["input_modalities"])
		assert.Equal(t, []any{"text"}, response["output_modalities"])
		assert.Equal(t, "deepseek", response["official_status_provider"])
		assert.Equal(t, "api", response["official_status_component"])
	}
	require.True(t, found, "enabled model must be published")
}
