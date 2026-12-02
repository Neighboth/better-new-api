package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/gin-gonic/gin"
)

func PublicTrackUTMCampaign(c *gin.Context) {
	var req struct {
		UtmSource   string `json:"utm_source"`
		UtmMedium   string `json:"utm_medium"`
		UtmCampaign string `json:"utm_campaign"`
		UtmTerm     string `json:"utm_term"`
		UtmContent  string `json:"utm_content"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid payload"})
		return
	}
	row, err := model.TrackUTMCampaign(req.UtmSource, req.UtmMedium, req.UtmCampaign, req.UtmTerm, req.UtmContent)
	if err != nil {
		if errors.Is(err, model.ErrInvalidUTMParam) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

func AdminListUTMCampaigns(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	items, total, totalClicks, err := model.ListUTMCampaigns(c.Query("search"), pageInfo.GetPage(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"items":        items,
			"total":        total,
			"total_clicks": totalClicks,
			"page":         pageInfo.GetPage(),
			"page_size":    pageInfo.GetPageSize(),
		},
	})
}

func AdminDeleteUTMCampaign(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid campaign id")
		return
	}
	if err := model.DeleteUTMCampaign(id); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"id": id})
}

func AdminClearUTMCampaigns(c *gin.Context) {
	if err := model.ClearAllUTMCampaigns(); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"cleared": true})
}

// GetPublicSubscriptionPlans exposes active enabled subscription plans and pricing page
// customization publicly so both guests and signed-in users can view /plans.
func GetPublicSubscriptionPlans(c *gin.Context) {
	var plans []model.SubscriptionPlan
	if err := model.DB.Where("enabled = ?", true).Order("sort_order desc, id desc").Find(&plans).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	result := make([]SubscriptionPlanDTO, 0, len(plans))
	for _, p := range plans {
		p.NormalizeDefaults()
		result = append(result, SubscriptionPlanDTO{Plan: p})
	}
	cs := console_setting.GetConsoleSetting()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"plans":               result,
			"pricing_page_config": cs.PricingPageConfig,
		},
	})
}
