package controller

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// GetArtificialAnalysisModel returns the cached Artificial Analysis entry of a
// model. The response data is null when the integration is not configured, the
// cache is empty or the model cannot be matched; the console hides the section
// in that case.
func GetArtificialAnalysisModel(c *gin.Context) {
	name := c.Query("name")
	explicitID := c.Query("id")
	if name == "" && explicitID == "" {
		common.ApiSuccess(c, nil)
		return
	}
	if name != "" {
		meta, err := model.GetModelMetaMatched(name)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			common.ApiError(c, err)
			return
		}
		if meta != nil && meta.ArtificialAnalysisDisabled {
			common.ApiSuccess(c, nil)
			return
		}
	}
	entry, ok := model.FindArtificialAnalysisModel(name, explicitID)
	if !ok || entry == nil {
		common.ApiSuccess(c, nil)
		return
	}
	payload := model.MarshalArtificialAnalysisPayload(entry.Payload)
	// AA website model links use the slug, while the V2 API's "id" can be a
	// UUID. Expose the slug when present so "View on Artificial Analysis"
	// opens the real model page even for older cache rows.
	externalID := entry.ExternalId
	if parsed, ok := payload.(map[string]any); ok {
		if slug, ok := parsed["slug"].(string); ok && strings.TrimSpace(slug) != "" {
			externalID = strings.TrimSpace(slug)
		}
	}
	comparison := model.BuildArtificialAnalysisComparison(entry, 12)
	response := gin.H{
		"external_id":   externalID,
		"slug":          externalID,
		"name":          entry.Name,
		"creator":       entry.Creator,
		"updated_at":    entry.UpdatedAt,
		"data":          payload,
		"comparisons":   comparison.Comparisons,
		"rank":          comparison.Rank,
		"ranked_models": comparison.RankedModels,
	}
	common.ApiSuccess(c, response)
}

// GetArtificialAnalysisStatus reports the schedule, daily budget and cache.
func GetArtificialAnalysisStatus(c *gin.Context) {
	common.ApiSuccess(c, service.GetArtificialAnalysisStatus())
}

// SyncArtificialAnalysis triggers one immediate sync within the daily budget.
func SyncArtificialAnalysis(c *gin.Context) {
	err := service.SyncArtificialAnalysisNow(c.Request.Context())
	status := service.GetArtificialAnalysisStatus()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
			"data":    status,
		})
		return
	}
	common.ApiSuccess(c, status)
}
