package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProxyChannelDetailPublicListsPaginateOnlyRecentEgressObservations(t *testing.T) {
	db := proxyTestDB(t)
	require.NoError(t, db.Create(&model.Channel{Id: 101, Type: constant.ChannelTypeKiloCodeAnon}).Error)
	rows := []model.ProxyPoolProxy{
		{URL: "socks5://192.0.2.10:1080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "203.0.113.10", LatencyMs: 17},
		{URL: "http://192.0.2.11:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "203.0.113.11", LatencyMs: 31},
		{URL: "http://192.0.2.12:8080", SourceName: "fixture", Enabled: true},
		{URL: "http://192.0.2.13:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "fail"},
		{URL: "http://192.0.2.14:8080", SourceName: "fixture", Enabled: true, LastTestStatus: "ok", LastTestedAt: time.Now().Add(-72 * time.Hour).Unix(), EgressIP: "203.0.113.14"},
		{URL: "http://192.0.2.15:8080", Enabled: true, LastTestStatus: "ok", LastTestedAt: time.Now().Unix(), EgressIP: "203.0.113.15"},
	}
	require.NoError(t, db.Create(&rows).Error)
	for page, wantIP := range []string{"203.0.113.10", "203.0.113.11"} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: "101"}}
		c.Request = httptest.NewRequest(http.MethodGet, "/detail?public_page="+[]string{"1", "2"}[page]+"&public_page_size=1", nil)
		GetProxyChannelDetail(c)
		var res struct {
			Success bool `json:"success"`
			Data    struct {
				PublicLists struct {
					Items []struct {
						EgressIP       string   `json:"egress_ip"`
						ThroughputMbps *float64 `json:"throughput_mbps"`
					} `json:"items"`
					Total      int    `json:"total"`
					CheckScope string `json:"check_scope"`
				} `json:"public_lists"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &res))
		require.True(t, res.Success, w.Body.String())
		assert.Equal(t, 2, res.Data.PublicLists.Total)
		require.Len(t, res.Data.PublicLists.Items, 1)
		assert.Equal(t, wantIP, res.Data.PublicLists.Items[0].EgressIP)
		assert.Nil(t, res.Data.PublicLists.Items[0].ThroughputMbps, "no invented speed for an unmeasured response")
		assert.Equal(t, "egress_only", res.Data.PublicLists.CheckScope)
	}
}
