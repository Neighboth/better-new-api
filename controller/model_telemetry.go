package controller

import (
	"net/http"
	"strconv"
	"strings"

	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

func GetModelTelemetry(c *gin.Context) {
	name := strings.TrimSpace(c.Query("model"))
	if name == "" || len(name) > 128 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "model is required"})
		return
	}
	hours := 24
	if value, err := strconv.Atoi(c.Query("hours")); err == nil {
		hours = min(max(value, 1), 720)
	}
	ratios := ratio_setting.GetGroupRatioCopy()
	groups := []string{"auto"}
	for group := range ratios {
		groups = append(groups, group)
	}
	if group := c.Query("group"); group != "" && group != "all" {
		groups = []string{}
		if _, ok := ratios[group]; ok || group == "auto" {
			groups = append(groups, group)
		}
	}
	result, err := perfmetrics.QueryTelemetry(name, groups, hours)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "Model telemetry is unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}
