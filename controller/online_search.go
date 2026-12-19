package controller

import (
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

type testOnlineSearchRequest struct {
	Engine         string `json:"engine"`
	SearXNGURL     string `json:"searxng_url"`
	SearXNGEngines string `json:"searxng_engines"`
	MaxResults     int    `json:"max_results"`
	Query          string `json:"query"`
}

func TestOnlineSearch(c *gin.Context) {
	var request testOnlineSearchRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request"})
		return
	}
	if request.Engine != "searxng" && request.Engine != "duckduckgo" && request.Engine != "wikipedia" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Select a search engine to test"})
		return
	}
	query := strings.TrimSpace(request.Query)
	if query == "" {
		query = "New API"
	}
	if len(query) > 256 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Search query is too long"})
		return
	}
	maxResults := request.MaxResults
	if maxResults < 1 || maxResults > 10 {
		maxResults = 3
	}
	setting := operation_setting.OnlineSearchSetting{
		Engine:         request.Engine,
		SearXNGURL:     strings.TrimSpace(request.SearXNGURL),
		SearXNGEngines: strings.TrimSpace(request.SearXNGEngines),
		MaxSearches:    maxResults,
	}
	if setting.Engine == "searxng" && setting.SearXNGEngines == "" {
		setting.SearXNGEngines = operation_setting.GetOnlineSearchSetting().SearXNGEngines
	}
	if setting.Engine != "searxng" {
		setting.SearXNGEngines = ""
	}
	started := time.Now()
	results, err := service.SearchOnlineWithSetting(query, maxResults, setting)
	latency := time.Since(started).Milliseconds()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error(), "latency_ms": latency})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Search completed",
		"data":    gin.H{"query": query, "count": len(results), "latency_ms": latency, "results": results},
	})
}
