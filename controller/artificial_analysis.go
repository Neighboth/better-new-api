package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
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
	entry, ok := model.FindArtificialAnalysisModel(name, explicitID)
	if !ok || entry == nil {
		common.ApiSuccess(c, nil)
		return
	}
	common.ApiSuccess(c, gin.H{
		"external_id": entry.ExternalId,
		"name":        entry.Name,
		"creator":     entry.Creator,
		"updated_at":  entry.UpdatedAt,
		"data":        model.MarshalArtificialAnalysisPayload(entry.Payload),
	})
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
