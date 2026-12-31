package controller

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// All errors are deliberately redacted: upstream response bodies, credentials,
// encrypted snapshots and database exceptions must not reach the browser.
func paymentAPIError(c *gin.Context, status int) {
	c.JSON(status, gin.H{"success": false, "message": "Payment request could not be completed", "code": "PAYMENT_REQUEST_FAILED"})
}

func paymentPermission(c *gin.Context, permission authz.Permission) bool {
	if c.GetInt("id") <= 0 || !authz.Can(c.GetInt("id"), c.GetInt("role"), permission) {
		paymentAPIError(c, http.StatusForbidden)
		return false
	}
	return true
}

func readPaymentRequest(c *gin.Context, output any) bool {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, (32<<10)+1))
	if err != nil || len(body) > 32<<10 || common.Unmarshal(body, output) != nil {
		paymentAPIError(c, http.StatusBadRequest)
		return false
	}
	return true
}

func GetPaymentGatewayConfigs(c *gin.Context) {
	if !paymentPermission(c, authz.SystemSettingRead) {
		return
	}
	c.Header("Cache-Control", "no-store")
	configs := []setting.PaymentGatewaySettings{}
	for _, provider := range []string{setting.GatewayPayGate, setting.GatewayNOWPayments, setting.GatewayEPayVista, setting.GatewayCryptoNow} {
		config, err := model.GetPaymentGatewaySettings(provider)
		if err != nil {
			paymentAPIError(c, http.StatusServiceUnavailable)
			return
		}
		configs = append(configs, config.Redacted())
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": configs})
}

func SavePaymentGatewayConfig(c *gin.Context) {
	if !paymentPermission(c, authz.SystemSettingWrite) {
		return
	}
	var input setting.PaymentGatewaySettings
	if !readPaymentRequest(c, &input) {
		return
	}
	if input.Provider != c.Param("provider") {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	if err := model.SavePaymentGatewaySettings(input); err != nil {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func GetPaymentProviders(c *gin.Context) {
	if c.GetInt("id") <= 0 {
		paymentAPIError(c, http.StatusUnauthorized)
		return
	}
	providers, err := service.ListPaymentProviders(c.Request.Context())
	if err != nil {
		paymentAPIError(c, http.StatusServiceUnavailable)
		return
	}
	if c.Query("purpose") == model.PaymentPurposeDonation {
		providers = append(providers, legacyDonationProviders()...)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": providers})
}

func CreatePaymentOrder(c *gin.Context) {
	if c.GetInt("id") <= 0 {
		paymentAPIError(c, http.StatusUnauthorized)
		return
	}
	var input service.PaymentOrderRequest
	if !readPaymentRequest(c, &input) {
		return
	}
	if input.Purpose == model.PaymentPurposeDonation && model.IsLegacyDonationProvider(input.Provider) {
		order, err := createLegacyDonationOrder(c, input)
		c.Header("Cache-Control", "no-store")
		if order != nil && err != nil {
			c.JSON(http.StatusAccepted, gin.H{"success": true, "data": order})
			return
		}
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, service.ErrPaymentUnavailable) {
				status = http.StatusServiceUnavailable
			}
			paymentAPIError(c, status)
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": order})
		return
	}
	order, err := service.CreateVerifiedPayment(c.Request.Context(), c.GetInt("id"), input)
	c.Header("Cache-Control", "no-store")
	if order != nil && err != nil {
		// An upstream timeout is ambiguous, not permission to mint another invoice.
		// Return the durable ID so the UI can recover using owner-scoped GET only.
		c.JSON(http.StatusAccepted, gin.H{"success": true, "data": order})
		return
	}
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, service.ErrPaymentUnavailable) {
			status = http.StatusServiceUnavailable
		}
		paymentAPIError(c, status)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": order})
}

func GetPaymentOrder(c *gin.Context) {
	if c.GetInt("id") <= 0 {
		paymentAPIError(c, http.StatusUnauthorized)
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		paymentAPIError(c, http.StatusNotFound)
		return
	}
	order, err := model.FindPaymentOrder(id.String(), c.GetInt("id"))
	if err != nil {
		paymentAPIError(c, http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": order})
}

// Recovery accepts only an opaque request ID and the authenticated owner. It
// never calls the provider or replays creation, even when the order is missing.
func GetPaymentOrderByRequest(c *gin.Context) {
	if c.GetInt("id") <= 0 {
		paymentAPIError(c, http.StatusUnauthorized)
		return
	}
	order, err := service.FindVerifiedPaymentByRequest(c.GetInt("id"), c.Param("id"))
	if err != nil {
		paymentAPIError(c, http.StatusNotFound)
		return
	}
	order.HydrateCheckoutParams()
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": order})
}

// Public model details expose only metadata and active safe provider quotes.
// Historical inactive selections are returned only to authorized model editors.
func GetModelDonationInfo(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		paymentAPIError(c, http.StatusNotFound)
		return
	}
	var meta model.Model
	if err := model.DB.Where("id = ? AND status = ?", id, 1).First(&meta).Error; err != nil {
		paymentAPIError(c, http.StatusNotFound)
		return
	}
	row, allowed, err := model.GetModelDonation(id)
	if err != nil {
		paymentAPIError(c, http.StatusServiceUnavailable)
		return
	}
	providers := []service.PaymentProviderInfo{}
	if row.Enabled {
		all, err := service.ListPaymentProviders(c.Request.Context())
		if err != nil {
			paymentAPIError(c, http.StatusServiceUnavailable)
			return
		}
		all = append(all, legacyDonationProviders()...)
		for _, provider := range all {
			for _, selected := range allowed {
				if provider.ID == selected {
					providers = append(providers, provider)
					break
				}
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"model_id": id, "enabled": row.Enabled, "providers": providers}})
}

func GetModelDonationSettings(c *gin.Context) {
	if !paymentPermission(c, authz.ModelRead) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	var meta model.Model
	if err := model.DB.Where("id = ?", id).First(&meta).Error; err != nil {
		paymentAPIError(c, http.StatusNotFound)
		return
	}
	row, providers, err := model.GetModelDonation(id)
	if err != nil {
		paymentAPIError(c, http.StatusServiceUnavailable)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"enabled": row.Enabled, "providers": providers}})
}

func SaveModelDonationSettings(c *gin.Context) {
	if !paymentPermission(c, authz.ModelWrite) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	var input struct {
		Enabled   bool     `json:"enabled"`
		Providers []string `json:"providers"`
	}
	if !readPaymentRequest(c, &input) {
		return
	}
	if err := model.SaveModelDonation(id, input.Enabled, input.Providers); err != nil {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func PaymentGatewayWebhook(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if err := service.HandleVerifiedPaymentWebhook(c.Param("provider"), c.Param("environment"), c.Request); err != nil {
		// No 2xx acknowledgement until the accounting transaction commits. Retried
		// deliveries are safe even when the original response was lost.
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	c.Status(http.StatusOK)
}
