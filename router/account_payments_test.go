package router

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func dashboardRouterFixture(t *testing.T) (*gin.Engine, *bytes.Buffer) {
	t.Helper()
	t.Setenv("FRONTEND_BASE_URL", "")
	require.NoError(t, i18n.Init())
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	oldDB, oldRedis, oldOptions := model.DB, common.RedisEnabled, common.OptionMap
	oldAPI, oldWeb, oldCritical := common.GlobalApiRateLimitEnable, common.GlobalWebRateLimitEnable, common.CriticalRateLimitEnable
	writer, mode := gin.DefaultWriter, gin.Mode()
	t.Cleanup(func() {
		gin.DefaultWriter = writer
		gin.SetMode(mode)
		model.DB, common.RedisEnabled, common.OptionMap = oldDB, oldRedis, oldOptions
		common.GlobalApiRateLimitEnable, common.GlobalWebRateLimitEnable, common.CriticalRateLimitEnable = oldAPI, oldWeb, oldCritical
		require.NoError(t, conn.Close())
	})
	model.DB, common.RedisEnabled = db, false
	common.OptionMap = map[string]string{"BlogEnabled": "true"}
	common.GlobalApiRateLimitEnable, common.GlobalWebRateLimitEnable, common.CriticalRateLimitEnable = false, false, false
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Model{}, &model.PaymentOrder{}, &model.ModelDonation{}, &model.BlogPost{}, &model.PaymentGatewayConfig{}))
	log := new(bytes.Buffer)
	gin.DefaultWriter = log
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(nil))
	middleware.SetUpLogger(engine)
	SetRouter(engine, WebAssets{})
	return engine, log
}

func TestDashboardPaymentAndReferralRoutes(t *testing.T) {
	engine, log := dashboardRouterFixture(t)
	owner, other := strings.Repeat("a", 32), strings.Repeat("b", 32)
	users := []model.User{
		{Id: 1, Username: "first", AffCode: "first", AccessToken: &owner},
		{Id: 2, Username: "second", AffCode: "second", AccessToken: &other},
		{Id: 3, Username: "first-invitee", AffCode: "third", InviterId: 1},
		{Id: 4, Username: "other-invitee", AffCode: "fourth", InviterId: 2},
	}
	require.NoError(t, model.DB.Create(&users).Error)
	require.NoError(t, model.DB.Create(&model.Model{Id: 42, ModelName: "public-model"}).Error)
	const orderID = "11111111-1111-4111-8111-111111111111"
	const requestID = "22222222-2222-4222-8222-222222222222"
	order := model.PaymentOrder{ID: orderID, CreatorKey: fmt.Sprintf("%x", sha256.Sum256([]byte("1:"+requestID))), UserID: 1, Purpose: model.PaymentPurposeDonation, ModelID: 42, VerificationEnvelope: "private-settings"}
	require.NoError(t, model.DB.Create(&order).Error)
	call := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(`{}`))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}
	for _, route := range []struct{ method, path string }{
		{"GET", "payments/config"}, {"PUT", "payments/config/nowpayments"},
		{"GET", "payments/models/42/settings"}, {"PUT", "payments/models/42/settings"},
	} {
		assert.Equal(t, http.StatusUnauthorized, call(route.method, route.path, "").Code, route.path)
		assert.Equal(t, http.StatusForbidden, call(route.method, route.path, owner).Code, route.path)
	}
	assert.Equal(t, http.StatusUnauthorized, call("GET", "payments/providers", "").Code)
	assert.Equal(t, http.StatusUnauthorized, call("POST", "payments/orders", "").Code)
	for _, path := range []string{"user/self/referrals", "user/self/referrals/invitees"} {
		assert.Equal(t, http.StatusUnauthorized, call("GET", path, "").Code)
		res := call("GET", path+"?user_id=2", owner)
		require.Equal(t, http.StatusOK, res.Code)
		assert.Contains(t, res.Header().Get("Cache-Control"), "no-store")
		assert.Contains(t, res.Body.String(), "first-invitee")
		assert.NotContains(t, res.Body.String(), "other-invitee")
	}
	for _, path := range []string{"payments/orders/" + orderID, "payments/requests/" + requestID} {
		assert.Equal(t, http.StatusUnauthorized, call("GET", path, "").Code)
		assert.Equal(t, http.StatusNotFound, call("GET", path+"?user_id=1", other).Code)
		res := call("GET", path, owner)
		require.Equal(t, http.StatusOK, res.Code)
		assert.Contains(t, res.Body.String(), orderID)
		assert.NotContains(t, res.Body.String(), "private-settings")
		assert.Contains(t, res.Header().Get("Cache-Control"), "no-store")
	}
	assert.Equal(t, http.StatusOK, call("GET", "payments/models/42", "").Code)
	require.NoError(t, model.DB.Model(&model.Model{}).Where("id = ?", 42).Update("status", 0).Error)
	assert.Equal(t, http.StatusNotFound, call("GET", "payments/models/42", "").Code)
	assert.Equal(t, http.StatusBadRequest, call("GET", "payments/webhook/paygate/production?signature=fixture-signature", "").Code)
	assert.Equal(t, http.StatusBadRequest, call("POST", "payments/webhook/nowpayments/sandbox?reference=fixture-reference", "").Code)
	assert.Contains(t, log.String(), "/api/payments/webhook/paygate/production")
	assert.NotContains(t, log.String(), "fixture-signature")
	assert.NotContains(t, log.String(), "fixture-reference")
}

func TestBlogReaderGrantPreflightAndEarlyRejection(t *testing.T) {
	engine, log := dashboardRouterFixture(t)
	oldLimit := constant.AnonymousRequestBodyLimitKB
	constant.AnonymousRequestBodyLimitKB = 1
	t.Cleanup(func() { constant.AnonymousRequestBodyLimitKB = oldLimit })
	post := model.BlogPost{Id: 21, Published: true, Content: "```interactive-html https://upstream.example server methods=GET\n<p>Read</p>\n```"}
	require.NoError(t, model.DB.Create(&post).Error)
	const path = "/api/blog/proxy"
	res := publicAuthRequest(engine, "POST", path, "192.0.2.1", strings.Repeat("x", 1025))
	assert.Equal(t, http.StatusRequestEntityTooLarge, res.Code)
	assert.Empty(t, res.Header().Get("Access-Control-Allow-Origin"))
	body := `{"post_id":21,"locale":"en","html":"<p>Read</p>","origin":"https://upstream.example"}`
	req := httptest.NewRequest("POST", path+"?grant=1", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://example.com")
	req.Header.Set("X-Blog-Reader", "1")
	res = httptest.NewRecorder()
	engine.ServeHTTP(res, req)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Empty(t, res.Header().Get("Access-Control-Allow-Origin"))
	var grant struct{ Data struct{ Token string } }
	require.NoError(t, common.Unmarshal(res.Body.Bytes(), &grant))
	require.NotEmpty(t, grant.Data.Token)
	for _, tc := range []struct {
		method, token, allow string
		status               int
	}{
		{"GET", "", "", http.StatusForbidden},
		{"DELETE", grant.Data.Token, "", http.StatusForbidden},
		{"GET", grant.Data.Token, "null", http.StatusNoContent},
	} {
		query := url.Values{"cap": {tc.token}, "url": {"https://upstream.example/data?key=private-query"}}
		req := httptest.NewRequest("OPTIONS", path+"?"+query.Encode(), nil)
		req.Header.Set("Origin", "null")
		req.Header.Set("Access-Control-Request-Method", tc.method)
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		assert.Equal(t, tc.status, res.Code)
		assert.Equal(t, tc.allow, res.Header().Get("Access-Control-Allow-Origin"))
	}
	assert.Contains(t, log.String(), path)
	assert.NotContains(t, log.String(), grant.Data.Token)
	assert.NotContains(t, log.String(), "private-query")
}
