package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetOfficialStatusProviders(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"success": true, "data": service.OfficialStatusCatalog()})
}

func GetOfficialStatusComponents(c *gin.Context) {
	provider := strings.TrimSpace(c.Query("provider"))
	components, err := service.GetOfficialStatusComponents(c.Request.Context(), provider)
	if err != nil {
		if err.Error() == "unknown status provider" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Unknown status provider"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "Official status components are unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": components})
}

func GetModelOfficialStatus(c *gin.Context) {
	provider := strings.TrimSpace(c.Query("provider"))
	component := strings.TrimSpace(c.Query("component"))
	hours := 24
	if value, err := strconv.Atoi(c.Query("hours")); err == nil {
		hours = value
	}
	result, err := service.GetOfficialStatus(c.Request.Context(), provider, component, hours)
	if err != nil {
		status := http.StatusBadGateway
		if strings.Contains(err.Error(), "unknown status provider") || strings.Contains(err.Error(), "invalid status") || strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "not published") {
			status = http.StatusBadRequest
		}
		c.JSON(status, gin.H{"success": false, "message": "Official status is unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}
