package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupVerifiedControllerDB(t *testing.T) *gorm.DB {
	t.Helper()
	t.Setenv("CRYPTO_SECRET", "local-payment-fixture-encryption-key-32-characters")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.PaymentGatewayConfig{}, &model.PaymentOrder{}, &model.ModelDonation{}, &model.Model{}))
	previous := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previous; _ = sqlDB.Close() })
	return db
}

func TestVerifiedPaymentControllerStatusIsOwnerScopedAndReadOnly(t *testing.T) {
	db := setupVerifiedControllerDB(t)
	order := model.PaymentOrder{ID: uuid.NewString(), CreatorKey: uuid.NewString(), UserID: 42, Status: "pending", VerificationEnvelope: "must-not-leak", ProviderReference: "private-reference"}
	require.NoError(t, db.Create(&order).Error)
	for _, tc := range []struct{ user, code int }{{0, http.StatusUnauthorized}, {41, http.StatusNotFound}, {42, http.StatusOK}} {
		response := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(response)
		ctx.Set("id", tc.user)
		ctx.Params = gin.Params{{Key: "id", Value: order.ID}}
		ctx.Request = httptest.NewRequest("GET", "/api/payments/orders/"+order.ID+"?success=true", nil)
		GetPaymentOrder(ctx)
		assert.Equal(t, tc.code, response.Code)
		assert.NotContains(t, response.Body.String(), "must-not-leak")
		assert.NotContains(t, response.Body.String(), "private-reference")
	}
	row, err := model.FindPaymentOrder(order.ID, 42)
	require.NoError(t, err)
	assert.Equal(t, "pending", row.Status, "redirect/query parameters cannot settle an order")
}

func TestVerifiedPaymentControllerRequestRecoveryIsOwnerScopedAndReadOnly(t *testing.T) {
	db := setupVerifiedControllerDB(t)
	requestID := uuid.NewString()
	digest := sha256.Sum256([]byte(strconv.Itoa(42) + ":" + requestID))
	order := model.PaymentOrder{ID: uuid.NewString(), CreatorKey: hex.EncodeToString(digest[:]), UserID: 42, Status: "creation_unknown", Purpose: model.PaymentPurposeDonation, ModelID: 17, VerificationEnvelope: "must-not-leak", ProviderReference: "private-reference"}
	require.NoError(t, db.Create(&order).Error)
	for _, tc := range []struct {
		name, request string
		user, code    int
	}{{"anonymous", requestID, 0, http.StatusUnauthorized}, {"other owner", requestID, 41, http.StatusNotFound}, {"invalid reference", "invalid", 42, http.StatusNotFound}, {"missing reference", uuid.NewString(), 42, http.StatusNotFound}, {"owner", requestID, 42, http.StatusOK}} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(response)
			ctx.Set("id", tc.user)
			ctx.Params = gin.Params{{Key: "id", Value: tc.request}}
			ctx.Request = httptest.NewRequest("GET", "/api/payments/requests/"+tc.request+"?success=true", nil)
			GetPaymentOrderByRequest(ctx)
			assert.Equal(t, tc.code, response.Code)
			assert.NotContains(t, response.Body.String(), "must-not-leak")
			assert.NotContains(t, response.Body.String(), "private-reference")
			if tc.code == http.StatusOK {
				assert.Contains(t, response.Body.String(), order.ID)
				assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			}
		})
	}
	row, err := model.FindPaymentOrder(order.ID, 42)
	require.NoError(t, err)
	assert.Equal(t, "creation_unknown", row.Status)
	var count int64
	require.NoError(t, db.Model(&model.PaymentOrder{}).Count(&count).Error)
	assert.EqualValues(t, 1, count, "recovery must not mint an invoice")
}

func TestVerifiedPaymentControllerConfigurationAndModelWritesRequirePermission(t *testing.T) {
	setupVerifiedControllerDB(t)
	for _, handler := range []gin.HandlerFunc{GetPaymentGatewayConfigs, SavePaymentGatewayConfig, GetModelDonationSettings, SaveModelDonationSettings} {
		response := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(response)
		ctx.Set("id", 42)
		ctx.Set("role", common.RoleCommonUser)
		ctx.Request = httptest.NewRequest("PUT", "/api/payments/config/nowpayments", strings.NewReader(`{}`))
		handler(ctx)
		assert.Equal(t, http.StatusForbidden, response.Code)
	}
}

func TestVerifiedPaymentControllerRedactsSeparateCredentialsAndKeepsInactiveEditorMetadata(t *testing.T) {
	db := setupVerifiedControllerDB(t)
	config := setting.DefaultPaymentGateway(setting.GatewayNOWPayments)
	config.Production.APIKey, config.Test.CallbackSecret = "local-production-key", "local-test-callback-secret"
	require.NoError(t, model.SavePaymentGatewaySettings(config))
	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	ctx.Set("id", 1)
	ctx.Set("role", common.RoleRootUser)
	ctx.Request = httptest.NewRequest("GET", "/api/payments/config", nil)
	GetPaymentGatewayConfigs(ctx)
	assert.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), "local-production-key")
	assert.NotContains(t, response.Body.String(), "local-test-callback-secret")
	assert.Contains(t, response.Body.String(), `"api_key_set":true`)
	require.NoError(t, db.Create(&model.Model{Id: 42, ModelName: "inactive-donation-model", Status: 0}).Error)
	// Model.Status has a legacy default:1 tag; explicitly persist the disabled
	// fixture instead of allowing GORM Create to substitute the active default.
	require.NoError(t, db.Model(&model.Model{}).Where("id = ?", 42).Update("status", 0).Error)
	require.NoError(t, db.Create(&model.ModelDonation{ModelID: 42, Enabled: true, Providers: `["nowpayments"]`}).Error)
	for _, tc := range []struct {
		handler gin.HandlerFunc
		code    int
	}{{GetModelDonationInfo, http.StatusNotFound}, {GetModelDonationSettings, http.StatusOK}} {
		response = httptest.NewRecorder()
		ctx, _ = gin.CreateTestContext(response)
		ctx.Set("id", 1)
		ctx.Set("role", common.RoleRootUser)
		ctx.Params = gin.Params{{Key: "id", Value: "42"}}
		ctx.Request = httptest.NewRequest("GET", "/api/payments/models/42", nil)
		tc.handler(ctx)
		assert.Equal(t, tc.code, response.Code)
	}
}
