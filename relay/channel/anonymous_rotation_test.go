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
	"gorm.io/gorm/logger"
)

func TestAnonymousPool429RotatesToNextAssignedProxy(t *testing.T) {
	service.InitHttpClient()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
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
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolProxy{}, &model.ProxyPoolAssignment{}, &model.ProxyPoolChannelPsiphon{}, &model.ProxyPoolEvent{}))

	var firstCalls, secondCalls atomic.Int32
	firstProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		firstCalls.Add(1)
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer firstProxy.Close()
	secondProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer secondProxy.Close()
	now := time.Now().Unix()
	proxies := []model.ProxyPoolProxy{
		{Enabled: true, URL: firstProxy.URL, LastTestStatus: "ok", LastTestedAt: now, EgressIP: "203.0.113.61"},
		{Enabled: true, URL: secondProxy.URL, LastTestStatus: "ok", LastTestedAt: now, EgressIP: "203.0.113.62"},
	}
	require.NoError(t, db.Create(&proxies).Error)
	const channelID = 88001
	require.NoError(t, model.ReplaceProxyPoolAssignments(channelID, map[int]int{0: proxies[0].Id, 1: proxies[1].Id}))

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID, ChannelType: constant.ChannelTypeKiloCodeAnon}}
	upstream, err := http.NewRequest(http.MethodPost, "http://provider.invalid/v1/chat/completions", strings.NewReader(`{"model":"kilo-auto/free"}`))
	require.NoError(t, err)
	upstream.Header.Set("Content-Type", "application/json")

	resp, err := doRequest(ctx, upstream, info)
	require.NoError(t, err)
	require.NotNil(t, resp)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode, "a 429 on one exit must retry through the next assigned proxy")
	assert.EqualValues(t, 1, firstCalls.Load())
	assert.EqualValues(t, 1, secondCalls.Load())
	assert.Positive(t, service.ProxyCooldownSeconds(firstProxy.URL), "the 429 exit stays in cooldown")

	// The event log records the rotation for the channel detail popup.
	require.NoError(t, db.AutoMigrate(&model.ProxyPoolEvent{}))
	events, err := model.ListProxyPoolEvents(channelID, 10)
	require.NoError(t, err)
	found := false
	for _, event := range events {
		if event.Kind == "rotate_429" {
			found = true
		}
	}
	assert.True(t, found, "rotation must be visible in the channel event log")
}
