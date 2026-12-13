package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupWave6TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.UTMCampaign{},
		&model.SubscriptionPlan{},
		&model.UserModelAlias{},
	))
	prevDB := model.DB
	model.DB = db
	t.Cleanup(func() {
		model.DB = prevDB
	})
	return db
}

func TestWave6UTMCampaignTrackListDeleteClear(t *testing.T) {
	setupWave6TestDB(t)
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.POST("/api/public/utm/track", PublicTrackUTMCampaign)
	r.GET("/api/admin/utm/campaigns", AdminListUTMCampaigns)
	r.DELETE("/api/admin/utm/campaigns/:id", AdminDeleteUTMCampaign)
	r.DELETE("/api/admin/utm/campaigns", AdminClearUTMCampaigns)

	postTrack := func(payload string) {
		req := httptest.NewRequest(http.MethodPost, "/api/public/utm/track", bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
	}

	// Track same tuple twice -> clicks should increment to 2
	postTrack(`{"utm_source":"chatgpt.com"}`)
	postTrack(`{"utm_source":"chatgpt.com"}`)
	// Track second tuple
	postTrack(`{"utm_source":"reddit","utm_medium":"social","utm_campaign":"launch_q4"}`)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/utm/campaigns?p=1&page_size=10", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var listResp struct {
		Success bool `json:"success"`
		Data    struct {
			Items       []model.UTMCampaign `json:"items"`
			Total       int64               `json:"total"`
			TotalClicks int64               `json:"total_clicks"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &listResp))
	require.True(t, listResp.Success)
	assert.Equal(t, int64(2), listResp.Data.Total)
	assert.Equal(t, int64(3), listResp.Data.TotalClicks)
	require.Len(t, listResp.Data.Items, 2)
	assert.Equal(t, "chatgpt.com", listResp.Data.Items[0].UtmSource)
	assert.Equal(t, int64(2), listResp.Data.Items[0].Clicks)

	// Search filter
	reqSearch := httptest.NewRequest(http.MethodGet, "/api/admin/utm/campaigns?search=reddit", nil)
	wSearch := httptest.NewRecorder()
	r.ServeHTTP(wSearch, reqSearch)
	var searchResp struct {
		Data struct {
			Items []model.UTMCampaign `json:"items"`
			Total int64               `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(wSearch.Body.Bytes(), &searchResp))
	assert.Equal(t, int64(1), searchResp.Data.Total)
	require.Len(t, searchResp.Data.Items, 1)

	// Delete one
	delReq := httptest.NewRequest(http.MethodDelete, "/api/admin/utm/campaigns/1", nil)
	wDel := httptest.NewRecorder()
	r.ServeHTTP(wDel, delReq)
	require.Equal(t, http.StatusOK, wDel.Code)

	// Clear remaining
	clearReq := httptest.NewRequest(http.MethodDelete, "/api/admin/utm/campaigns", nil)
	wClear := httptest.NewRecorder()
	r.ServeHTTP(wClear, clearReq)
	require.Equal(t, http.StatusOK, wClear.Code)

	items, total, _, err := model.ListUTMCampaigns("", 1, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(0), total)
	assert.Empty(t, items)
}

func TestWave6PublicSubscriptionPlansAndStatusFlag(t *testing.T) {
	db := setupWave6TestDB(t)
	gin.SetMode(gin.TestMode)

	assert.False(t, hasEnabledSubscriptionPlans(t.Context()))

	disabledPlan := &model.SubscriptionPlan{
		Title:        "Disabled Tier",
		PriceAmount:  10,
		Currency:     "USD",
		TotalAmount:  1000000,
		Enabled:      false,
		DurationUnit: "month",
	}
	require.NoError(t, db.Create(disabledPlan).Error)
	require.NoError(t, db.Model(disabledPlan).Update("enabled", false).Error)
	assert.False(t, hasEnabledSubscriptionPlans(t.Context()))

	require.NoError(t, db.Create(&model.SubscriptionPlan{
		Title:        "Pro Plan",
		Subtitle:     "Best for builders",
		PriceAmount:  29,
		Currency:     "USD",
		TotalAmount:  5000000,
		Enabled:      true,
		DurationUnit: "month",
	}).Error)
	assert.True(t, hasEnabledSubscriptionPlans(t.Context()))

	prevCfg := console_setting.GetConsoleSetting().PricingPageConfig
	console_setting.GetConsoleSetting().PricingPageConfig = `{"headline":"Simple Pricing"}`
	t.Cleanup(func() {
		console_setting.GetConsoleSetting().PricingPageConfig = prevCfg
	})

	r := gin.New()
	r.GET("/api/public/subscription/plans", GetPublicSubscriptionPlans)
	req := httptest.NewRequest(http.MethodGet, "/api/public/subscription/plans", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Plans             []SubscriptionPlanDTO `json:"plans"`
			PricingPageConfig string                `json:"pricing_page_config"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	require.Len(t, resp.Data.Plans, 1)
	assert.Equal(t, "Pro Plan", resp.Data.Plans[0].Plan.Title)
	assert.Contains(t, resp.Data.PricingPageConfig, "Simple Pricing")
}

func TestWave6UserAutoModelsIsolation(t *testing.T) {
	setupWave6TestDB(t)

	created, err := model.CreateUserModelAlias(101, "auto-secret-bot", "gpt-4o", "My personal router")
	require.NoError(t, err)
	require.Equal(t, "auto-secret-bot", created.Alias)

	ownerAliases, err := model.ListUserModelAliases(101)
	require.NoError(t, err)
	require.Len(t, ownerAliases, 1)
	assert.Equal(t, "auto-secret-bot", ownerAliases[0].Alias)

	otherAliases, err := model.ListUserModelAliases(202)
	require.NoError(t, err)
	assert.Empty(t, otherAliases)
}
