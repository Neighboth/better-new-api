package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelListSiteModelsUsesConfiguredCatalogAndDisplayNames(t *testing.T) {
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedis := common.RedisEnabled
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled = previousRedis
		common.SetDatabaseTypes(previousMainType, previousLogType)
		model.InvalidatePricingCache()
	})
	db := setupModelListControllerTestDB(t)
	model.InvalidatePricingCache()
	require.NoError(t, db.Create(&model.Channel{Id: 1, Type: constant.ChannelTypeOpenAI, Status: 1, Name: "site-channel", Group: "default"}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "site-safety", ChannelId: 1, Enabled: true},
		{Group: "staff", Model: "site-safety", ChannelId: 1, Enabled: true},
		{Group: "staff", Model: "site-fallback", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "site-unnamed", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "site-prefix-v2", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "site-disabled", ChannelId: 1, Enabled: false},
		{Group: "default", Model: "site-hidden", ChannelId: 1, Enabled: true},
	}).Error)
	require.NoError(t, db.Create(&[]model.Model{
		{ModelName: "site-safety", DisplayName: " Site Safety ", Status: 1},
		{ModelName: "site-fallback", DisplayName: "  ", Status: 1},
		{ModelName: "site-prefix-", DisplayName: "Safety Family", NameRule: model.NameRulePrefix, Status: 1},
		{ModelName: "not-configured", DisplayName: "Unused model", Status: 1},
		{ModelName: "site-hidden", DisplayName: "Hidden model", Status: 1},
	}).Error)
	require.NoError(t, db.Model(&model.Model{}).Where("model_name = ?", "site-hidden").Update("status", 0).Error)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/channel/models?scope=site", nil)
	ChannelListModels(c)

	var payload struct {
		Success bool `json:"success"`
		Data    []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	require.Equal(t, http.StatusOK, recorder.Code)
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success)
	labels := make(map[string]string)
	for _, item := range payload.Data {
		labels[item.ID] = item.DisplayName
	}
	assert.Len(t, payload.Data, 4, "site models are unique across user groups and omit unconfigured/disabled entries")
	assert.Equal(t, map[string]string{
		"site-fallback":  "site-fallback",
		"site-prefix-v2": "Safety Family",
		"site-safety":    "Site Safety",
		"site-unnamed":   "site-unnamed",
	}, labels)

	// The channel editor still needs the full provider catalogue by default.
	providerRecorder := httptest.NewRecorder()
	providerContext, _ := gin.CreateTestContext(providerRecorder)
	providerContext.Request = httptest.NewRequest(http.MethodGet, "/api/channel/models", nil)
	ChannelListModels(providerContext)
	assert.Contains(t, providerRecorder.Body.String(), `"gpt-4"`)
	assert.NotContains(t, providerRecorder.Body.String(), `"site-safety"`)
}
