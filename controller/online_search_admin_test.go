package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminSearchTestsDraftWithoutChangingSavedSearchEngine(t *testing.T) {
	setting := operation_setting.GetOnlineSearchSetting()
	previous, previousTransport := *setting, http.DefaultTransport
	t.Cleanup(func() { *setting = previous; http.DefaultTransport = previousTransport })
	*setting = operation_setting.OnlineSearchSetting{Engine: "disabled"}
	fixture := &wikiSearchTransport{}
	http.DefaultTransport = fixture
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/option/test-search-engine", strings.NewReader(`{"engine":"wikipedia","query":"fixture","max_results":3}`))
	TestOnlineSearch(c)
	require.Equal(t, http.StatusOK, w.Code)
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Count     int   `json:"count"`
			LatencyMS int64 `json:"latency_ms"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.Equal(t, 1, response.Data.Count)
	assert.GreaterOrEqual(t, response.Data.LatencyMS, int64(0))
	assert.Equal(t, "disabled", setting.Engine)
	assert.Equal(t, 1, fixture.calls)
}
