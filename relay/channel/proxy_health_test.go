package channel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestProxyHealthStopsUnreadyAndBusyRoutesUntilBodyCloses(t *testing.T) {
	service.InitHttpClient()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	before := model.DB
	model.DB = db
	common.OptionMapRWMutex.Lock()
	opts := common.OptionMap
	common.OptionMap = map[string]string{"ProxyPoolEnabled": "true"}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = opts
		common.OptionMapRWMutex.Unlock()
		model.DB = before
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolProxy{}, &model.ProxyPoolAssignment{}, &model.ProxyPoolChannelPsiphon{}))
	var direct, proxied atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { direct.Add(1) }))
	defer up.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { proxied.Add(1); _, _ = w.Write([]byte("body")) }))
	defer proxy.Close()
	p := model.ProxyPoolProxy{URL: proxy.URL, Enabled: true, LastTestStatus: "fail"}
	require.NoError(t, db.Create(&p).Error)
	require.NoError(t, model.ReplaceProxyPoolAssignments(555, map[int]int{0: p.Id}))
	send := func(want int) *http.Response {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/relay", strings.NewReader("{}"))
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 555, ChannelType: constant.ChannelTypeKiloCodeAnon}}
		req, err := http.NewRequest(http.MethodPost, up.URL, strings.NewReader("{}"))
		require.NoError(t, err)
		resp, err := doRequest(ctx, req, info)
		require.NoError(t, err)
		require.NotNil(t, resp)
		t.Cleanup(func() { _ = resp.Body.Close() })
		assert.Equal(t, want, resp.StatusCode)
		return resp
	}
	send(503)
	require.NoError(t, db.Model(&p).Update("enabled", false).Error)
	send(503)
	assert.Zero(t, direct.Load())
	assert.Zero(t, proxied.Load())
	require.NoError(t, db.Model(&p).Updates(map[string]any{"enabled": true, "last_test_status": "ok", "last_tested_at": time.Now().Unix(), "egress_ip": "192.0.2.5"}).Error)
	first := send(200)
	for i := 0; i < 3; i++ {
		send(200)
	}
	send(503)
	require.NoError(t, first.Body.Close())
	require.NoError(t, first.Body.Close())
	send(200)
	send(503)
	assert.EqualValues(t, 5, proxied.Load())
	assert.Zero(t, direct.Load())
}
