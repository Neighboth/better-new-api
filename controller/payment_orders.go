package controller

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting/operation_setting"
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

func GetPaymentProviders(c *gin.Context) {
	if c.GetInt("id") <= 0 {
		paymentAPIError(c, http.StatusUnauthorized)
		return
	}
	providers := []service.PaymentProviderInfo{}
	if c.Query("purpose") == model.PaymentPurposeDonation {
		providers = legacyDonationProviders()
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": providers})
}

func CreatePaymentOrder(c *gin.Context) {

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
	paymentAPIError(c, http.StatusBadRequest)
}

func GetPaymentOrder(c *gin.Context) {
	if c.GetInt("id") <= 0 && len(c.GetString("donation_guest_key")) != 64 {
		paymentAPIError(c, http.StatusUnauthorized)
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		paymentAPIError(c, http.StatusNotFound)
		return
	}
	var order model.PaymentOrder
	query := model.DB.Where("id = ? AND user_id = ?", id.String(), c.GetInt("id"))
	if c.GetInt("id") == 0 {
		query = query.Where("guest_key = ?", c.GetString("donation_guest_key"))
	}
	err = query.First(&order).Error
	order.HydrateCheckoutParams()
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
	if c.GetInt("id") <= 0 && len(c.GetString("donation_guest_key")) != 64 {
		paymentAPIError(c, http.StatusUnauthorized)
		return
	}
	var order *model.PaymentOrder
	var err error
	if c.GetInt("id") > 0 {
		order, err = service.FindVerifiedPaymentByRequest(c.GetInt("id"), c.Param("id"))
	} else {
		parsed, parseErr := uuid.Parse(c.Param("id"))
		if parseErr != nil {
			paymentAPIError(c, http.StatusNotFound)
			return
		}
		key := common.Sha256([]byte("guest:" + c.GetString("donation_guest_key") + ":" + parsed.String()))
		order = &model.PaymentOrder{}
		err = model.DB.Where("creator_key = ? AND user_id = ? AND guest_key = ?", key, 0, c.GetString("donation_guest_key")).First(order).Error
	}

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
		all := legacyDonationProviders()
		for _, provider := range all {
			for _, selected := range allowed {
				if provider.ID == selected {
					for _, method := range operation_setting.PayMethods {
						slug := strings.TrimPrefix(strings.TrimPrefix(provider.ID, "epay:"), "direct:")
						if strings.EqualFold(method["type"], slug) {
							provider.Icon = method["icon"]
							provider.Description = method["description"]
							break
						}
					}
					providers = append(providers, provider)
					break
				}
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"model_id": id, "enabled": row.Enabled, "providers": providers, "amount_options": operation_setting.GetPaymentSetting().AmountOptions, "minimum_usd": operation_setting.MinTopUp, "crypto_wallets": GetCryptoWallets()}})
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

// GuestDonationAccess binds public donation operations to a random HttpOnly
// cookie. No guest request can read another guest's order or credit a wallet.
func GuestDonationAccess() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetInt("id") > 0 {
			c.Next()
			return
		}
		if c.Request.Method != "GET" {
			origin, err := url.Parse(c.GetHeader("Origin"))
			base, _ := url.Parse(service.GetCallbackAddress())
			if err != nil || origin.Host == "" || (origin.Host != c.Request.Host && (base == nil || origin.Host != base.Host)) {
				paymentAPIError(c, http.StatusForbidden)
				c.Abort()
				return
			}
		}
		cookie, err := c.Cookie("donation_guest")
		if err != nil || len(cookie) != 64 || strings.ContainsAny(cookie, " \t\r\n") {
			if c.Request.Method != "GET" {
				paymentAPIError(c, http.StatusForbidden)
				c.Abort()
				return
			}
			cookie = common.Sha256([]byte(uuid.NewString() + uuid.NewString()))
			c.SetSameSite(http.SameSiteLaxMode)
			c.SetCookie("donation_guest", cookie, 30*86400, "/api/payments", "", strings.HasPrefix(service.GetCallbackAddress(), "https://"), true)
		}
		c.Set("donation_guest_key", common.Sha256([]byte(cookie)))
		c.Header("Cache-Control", "private, no-store")
		c.Next()
	}
}
