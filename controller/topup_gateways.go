/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package controller

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"

	"github.com/gin-gonic/gin"
)

type GatewayTopUpRequest struct {
	Amount int64 `json:"amount"`
}

// ---------------------------------------------------------------------------
// Shopier
// ---------------------------------------------------------------------------

func isShopierTopUpEnabled() bool {
	return setting.ShopierApiKey != "" && setting.ShopierApiSecret != ""
}

func buildShopierPayment(tradeNo string, payMoney float64, productName string, userId int, email string) (string, gin.H) {
	apiKey := setting.ShopierApiKey
	apiSecret := setting.ShopierApiSecret
	websiteIndex := setting.ShopierWebsiteIndex

	randomNr := common.GetRandomString(8)
	currency := "0" // 0: TRY, 1: USD, 2: EUR
	priceStr := fmt.Sprintf("%.2f", payMoney)
	macData := apiKey + randomNr + tradeNo + currency + priceStr
	h := hmac.New(sha256.New, []byte(apiSecret))
	h.Write([]byte(macData))
	signature := base64.StdEncoding.EncodeToString(h.Sum(nil))

	callbackUrl := service.GetCallbackAddress() + "/api/user/shopier/notify"

	params := gin.H{
		"API_key":           apiKey,
		"website_index":     websiteIndex,
		"platform_order_id": tradeNo,
		"product_name":      productName,
		"product_type":      "0",
		"buyer_name":        "Customer",
		"buyer_surname":     "Account",
		"buyer_email":       email,
		"buyer_account_age": "0",
		"buyer_id_nr":       strconv.Itoa(userId),
		"buyer_phone":       "5555555555",
		"billing_address":   "Online Delivery",
		"billing_city":      "Istanbul",
		"billing_country":   "Turkey",
		"billing_postcode":  "34000",
		"shipping_address":  "Online Delivery",
		"shipping_city":     "Istanbul",
		"shipping_country":  "Turkey",
		"shipping_postcode": "34000",
		"total_order_value": priceStr,
		"currency":          currency,
		"platform":          "0",
		"is_in_frame":       "0",
		"current_language":  "0",
		"modul_version":     "1.0.4",
		"random_nr":         randomNr,
		"signature":         signature,
		"callback_url":      callbackUrl,
	}

	return "https://www.shopier.com/ShowProduct/api_pay4.php", params
}

func RequestShopier(c *gin.Context) {
	var req GatewayTopUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Invalid request payload"})
		return
	}
	if req.Amount < getMinTopup() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("Amount must be at least %d", getMinTopup())})
		return
	}
	userId := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, userId, req.Amount) {
		return
	}

	group, _ := model.GetUserGroup(userId, true)
	payMoney := getPayMoney(req.Amount, group)
	if payMoney < 0.01 {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Amount too small"})
		return
	}

	if setting.ShopierApiKey == "" || setting.ShopierApiSecret == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Shopier is not configured"})
		return
	}

	tradeNo := fmt.Sprintf("USR%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	topUp := &model.TopUp{
		UserId:          userId,
		Amount:          req.Amount,
		Money:           payMoney,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodShopier,
		PaymentProvider: model.PaymentProviderShopier,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Failed to create order"})
		return
	}

	action, params := buildShopierPayment(tradeNo, payMoney, fmt.Sprintf("Balance Top-up %d", req.Amount), userId, c.GetString("email"))
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"url":     action,
		"data":    params,
	})
}

func ShopierNotify(c *gin.Context) {
	status := c.PostForm("status")
	platformOrderId := c.PostForm("platform_order_id")
	randomNr := c.PostForm("random_nr")
	signature := c.PostForm("signature")

	if platformOrderId == "" || signature == "" {
		c.String(http.StatusBadRequest, "Invalid params")
		return
	}

	// Verify signature
	apiSecret := setting.ShopierApiSecret

	expectedMac := randomNr + platformOrderId
	h := hmac.New(sha256.New, []byte(apiSecret))
	h.Write([]byte(expectedMac))
	expectedSig := base64.StdEncoding.EncodeToString(h.Sum(nil))

	if apiSecret == "" || !hmac.Equal([]byte(signature), []byte(expectedSig)) {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Shopier signature mismatch: order=%s", platformOrderId))
		c.String(http.StatusUnauthorized, "Invalid signature")
		return
	}

	if strings.ToLower(status) == "success" {
		if strings.HasPrefix(platformOrderId, "D6") {
			order, err := model.HostedDonation(platformOrderId)
			if err != nil || order.Provider != "shopier" || !order.ReviewRequired || order.CheckoutParamsJSON == "" {
				c.Status(http.StatusBadRequest)
				return
			}
			order.HydrateCheckoutParams()
			if randomNr == "" || order.CheckoutParams["random_nr"] != randomNr {
				c.Status(http.StatusBadRequest)
				return
			}
			// The merchant must verify the amount independently. Never run a
			// wallet handler for this callback or assume the browser paid.
			if err := model.DB.Model(order).Where("status = ?", "pending").Update("provider_status", "review_required").Error; err != nil {
				c.Status(http.StatusServiceUnavailable)
				return
			}
			c.Redirect(http.StatusFound, "/")
			return
		}
		if totalOrderValStr := strings.TrimSpace(c.PostForm("total_order_value")); totalOrderValStr != "" {
			if paidVal, parseErr := strconv.ParseFloat(totalOrderValStr, 64); parseErr == nil {
				if existing := model.GetTopUpByTradeNo(platformOrderId); existing != nil && existing.Money > 0 && math.Abs(paidVal-existing.Money) > 0.05 {
					logger.LogError(c.Request.Context(), fmt.Sprintf("Shopier amount mismatch: order=%s expected=%.2f got=%.2f", platformOrderId, existing.Money, paidVal))
					c.String(http.StatusBadRequest, "Amount mismatch")
					return
				}
			}
		}
		LockOrder(platformOrderId)
		payload, _ := common.Marshal(c.Request.PostForm)
		_, err := model.CompleteProviderPayment(platformOrderId, model.PaymentProviderShopier, string(payload), model.PaymentMethodShopier, c.ClientIP())
		UnlockOrder(platformOrderId)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("Shopier payment completion error: %v", err))
		}
	}

	c.Redirect(http.StatusFound, "/wallet")
}

// ---------------------------------------------------------------------------
// PayTR
// ---------------------------------------------------------------------------

func isPayTRTopUpEnabled() bool {
	return setting.PayTRMerchantId != "" && setting.PayTRMerchantKey != "" && setting.PayTRMerchantSalt != ""
}

func requestPayTRToken(tradeNo string, payMoney float64, productName string, userId int, email, userIP, merchantOkUrl, merchantFailUrl string) (string, error) {
	merchantId := setting.PayTRMerchantId
	merchantKey := setting.PayTRMerchantKey
	merchantSalt := setting.PayTRMerchantSalt
	testMode := setting.PayTRTestMode

	if merchantId == "" || merchantKey == "" || merchantSalt == "" {
		return "", fmt.Errorf("PayTR is not configured")
	}
	if email == "" {
		email = fmt.Sprintf("user_%d@platform.local", userId)
	}

	paymentAmount := int(math.Round(payMoney * 100)) // PayTR expects amount in kuruş (cents)
	basketJson, _ := common.Marshal([][]interface{}{
		{productName, fmt.Sprintf("%.2f", payMoney), 1},
	})
	userBasket := base64.StdEncoding.EncodeToString(basketJson)
	timeoutLimit := "30"
	debugOn := "0"
	testModeStr := "0"
	if testMode {
		testModeStr = "1"
	}
	noInstallment := "1"
	maxInstallment := "0"
	currency := "TL"

	// Hash calculation: merchant_id + user_ip + merchant_oid + email + payment_amount + user_basket + no_installment + max_installment + currency + test_mode + merchant_salt
	hashStr := fmt.Sprintf("%s%s%s%s%d%s%s%s%s%s%s",
		merchantId, userIP, tradeNo, email, paymentAmount, userBasket, noInstallment, maxInstallment, currency, testModeStr, merchantSalt)
	h := hmac.New(sha256.New, []byte(merchantKey))
	h.Write([]byte(hashStr))
	paytrToken := base64.StdEncoding.EncodeToString(h.Sum(nil))

	formParams := url.Values{
		"merchant_id":       {merchantId},
		"user_ip":           {userIP},
		"merchant_oid":      {tradeNo},
		"email":             {email},
		"payment_amount":    {strconv.Itoa(paymentAmount)},
		"paytr_token":       {paytrToken},
		"user_basket":       {userBasket},
		"debug_on":          {debugOn},
		"no_installment":    {noInstallment},
		"max_installment":   {maxInstallment},
		"user_name":         {"Customer"},
		"user_address":      {"Online Delivery"},
		"user_phone":        {"5555555555"},
		"merchant_ok_url":   {merchantOkUrl},
		"merchant_fail_url": {merchantFailUrl},
		"timeout_limit":     {timeoutLimit},
		"currency":          {currency},
		"test_mode":         {testModeStr},
	}

	paytrClient := &http.Client{Timeout: 15 * time.Second}
	resp, err := paytrClient.PostForm("https://www.paytr.com/odeme/api/get-token", formParams)
	if err != nil {
		return "", fmt.Errorf("Failed to connect to PayTR")
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	var paytrRes struct {
		Status string `json:"status"`
		Token  string `json:"token"`
		Reason string `json:"reason"`
	}
	if err := common.Unmarshal(bodyBytes, &paytrRes); err != nil || paytrRes.Status != "success" {
		if paytrRes.Reason != "" {
			return "", fmt.Errorf("%s", paytrRes.Reason)
		}
		return "", fmt.Errorf("Failed to initialize PayTR")
	}
	return paytrRes.Token, nil
}

func RequestPayTR(c *gin.Context) {
	var req GatewayTopUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Invalid request payload"})
		return
	}
	if req.Amount < getMinTopup() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("Amount must be at least %d", getMinTopup())})
		return
	}
	userId := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, userId, req.Amount) {
		return
	}

	group, _ := model.GetUserGroup(userId, true)
	payMoney := getPayMoney(req.Amount, group)
	if payMoney < 0.01 {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Amount too small"})
		return
	}

	if setting.PayTRMerchantId == "" || setting.PayTRMerchantKey == "" || setting.PayTRMerchantSalt == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "PayTR is not configured"})
		return
	}

	tradeNo := fmt.Sprintf("USR%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	topUp := &model.TopUp{
		UserId:          userId,
		Amount:          req.Amount,
		Money:           payMoney,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodPayTR,
		PaymentProvider: model.PaymentProviderPayTR,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Failed to create order"})
		return
	}

	callBackAddress := serviceGetCallbackUrl(c)
	token, err := requestPayTRToken(
		tradeNo, payMoney, fmt.Sprintf("Balance Top-up %d", req.Amount), userId,
		c.GetString("email"), c.ClientIP(),
		callBackAddress+"/wallet?payment=success", callBackAddress+"/wallet?payment=fail",
	)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"url":     fmt.Sprintf("https://www.paytr.com/odeme/guvenli/%s", token),
		"token":   token,
	})
}

func PayTRNotify(c *gin.Context) {
	merchantOid := c.PostForm("merchant_oid")
	status := c.PostForm("status")
	totalAmount := c.PostForm("total_amount")
	hash := c.PostForm("hash")

	merchantKey := setting.PayTRMerchantKey
	merchantSalt := setting.PayTRMerchantSalt

	expectedHashStr := fmt.Sprintf("%s%s%s%s", merchantOid, merchantSalt, status, totalAmount)
	h := hmac.New(sha256.New, []byte(merchantKey))
	h.Write([]byte(expectedHashStr))
	expectedHash := base64.StdEncoding.EncodeToString(h.Sum(nil))

	if merchantKey == "" || merchantSalt == "" || !hmac.Equal([]byte(hash), []byte(expectedHash)) {
		logger.LogError(c.Request.Context(), fmt.Sprintf("PayTR hash mismatch: oid=%s", merchantOid))
		c.String(http.StatusBadRequest, "PAYTR notification failed: bad hash")
		return
	}

	if status == "success" {
		if strings.HasPrefix(merchantOid, "D6") {
			cents, err := strconv.ParseUint(totalAmount, 10, 42)
			if err != nil || cents == 0 || model.ConfirmHostedDonation(model.DonationProof{Reference: merchantOid, Provider: "paytr", Environment: donationEnvironment(setting.PayTRTestMode), Currency: "TRY", Amount: fmt.Sprintf("%d.%02d", cents/100, cents%100), Receipt: merchantOid, Binding: common.Sha256([]byte(setting.PayTRMerchantId))}) != nil {
				c.String(http.StatusBadRequest, "Payment mismatch")
				return
			}
			c.String(http.StatusOK, "OK")
			return
		}
		payload, _ := common.Marshal(c.Request.PostForm)
		_, err := model.CompleteProviderPayment(merchantOid, model.PaymentProviderPayTR, string(payload), model.PaymentMethodPayTR, c.ClientIP())
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("PayTR payment completion error: %v", err))
		}
	}

	// PayTR strictly requires the response body to be "OK"
	c.String(http.StatusOK, "OK")
}

// ---------------------------------------------------------------------------
// PayPal
// ---------------------------------------------------------------------------

func isPayPalTopUpEnabled() bool {
	return setting.PayPalClientId != "" && setting.PayPalClientSecret != ""
}

func getPayPalBaseUrl(mode string) string {
	if mode == "live" {
		return "https://api-m.paypal.com"
	}
	return "https://api-m.sandbox.paypal.com"
}

func getPayPalAccessToken(clientId string, clientSecret string, baseUrl string) (string, error) {
	authUrl := baseUrl + "/v1/oauth2/token"
	req, err := http.NewRequest("POST", authUrl, strings.NewReader("grant_type=client_credentials"))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(clientId, clientSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var tokenRes struct {
		AccessToken string `json:"access_token"`
	}
	if err := common.DecodeJson(resp.Body, &tokenRes); err != nil {
		return "", err
	}
	return tokenRes.AccessToken, nil
}

func createPayPalOrder(tradeNo string, payMoney float64, returnUrl, cancelUrl string) (string, string, error) {
	clientId := setting.PayPalClientId
	clientSecret := setting.PayPalClientSecret
	mode := setting.PayPalMode

	if clientId == "" || clientSecret == "" {
		return "", "", fmt.Errorf("PayPal is not configured")
	}

	baseUrl := getPayPalBaseUrl(mode)
	accessToken, err := getPayPalAccessToken(clientId, clientSecret, baseUrl)
	if err != nil || accessToken == "" {
		return "", "", fmt.Errorf("Failed to authenticate with PayPal")
	}

	orderBody := map[string]interface{}{
		"intent": "CAPTURE",
		"purchase_units": []map[string]interface{}{
			{
				"reference_id": tradeNo,
				"amount": map[string]string{
					"currency_code": "USD",
					"value":         fmt.Sprintf("%.2f", payMoney),
				},
			},
		},
		"application_context": map[string]string{
			"return_url": returnUrl,
			"cancel_url": cancelUrl,
		},
	}

	jsonBytes, _ := common.Marshal(orderBody)
	createReq, _ := http.NewRequest("POST", baseUrl+"/v2/checkout/orders", strings.NewReader(string(jsonBytes)))
	createReq.Header.Set("Authorization", "Bearer "+accessToken)
	createReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	orderResp, err := client.Do(createReq)
	if err != nil {
		return "", "", fmt.Errorf("Failed to create PayPal order")
	}
	defer orderResp.Body.Close()

	var orderData struct {
		Id    string `json:"id"`
		Links []struct {
			Href string `json:"href"`
			Rel  string `json:"rel"`
		} `json:"links"`
	}
	if err := common.DecodeJson(orderResp.Body, &orderData); err != nil {
		return "", "", fmt.Errorf("Failed to parse PayPal response")
	}

	approvalUrl := ""
	for _, l := range orderData.Links {
		if l.Rel == "approve" {
			approvalUrl = l.Href
			break
		}
	}
	if approvalUrl == "" {
		return "", "", fmt.Errorf("PayPal did not return an approval URL")
	}
	return approvalUrl, orderData.Id, nil
}

func RequestPayPal(c *gin.Context) {
	var req GatewayTopUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Invalid request payload"})
		return
	}
	if req.Amount < getMinTopup() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("Amount must be at least %d", getMinTopup())})
		return
	}
	userId := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, userId, req.Amount) {
		return
	}

	group, _ := model.GetUserGroup(userId, true)
	payMoney := getPayMoney(req.Amount, group)
	if payMoney < 0.01 {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Amount too small"})
		return
	}

	if setting.PayPalClientId == "" || setting.PayPalClientSecret == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "PayPal is not configured"})
		return
	}

	tradeNo := fmt.Sprintf("USR%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	topUp := &model.TopUp{
		UserId:          userId,
		Amount:          req.Amount,
		Money:           payMoney,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodPayPal,
		PaymentProvider: model.PaymentProviderPayPal,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Failed to create order"})
		return
	}

	callBackAddress := serviceGetCallbackUrl(c)
	returnUrl := fmt.Sprintf("%s/wallet?trade_no=%s&payment=paypal", callBackAddress, tradeNo)
	approvalUrl, orderId, err := createPayPalOrder(tradeNo, payMoney, returnUrl, callBackAddress+"/wallet")
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":  "success",
		"url":      approvalUrl,
		"order_id": orderId,
		"trade_no": tradeNo,
	})
}

func PayPalCapture(c *gin.Context) {
	orderId := c.Query("token")
	tradeNo := c.Query("trade_no")
	donation := strings.HasPrefix(tradeNo, "D6")
	if donation {
		o, err := model.HostedDonation(tradeNo)
		if err != nil || orderId == "" || o.Provider != "paypal" || o.GatewayBinding != common.Sha256([]byte(orderId)) || o.Environment != donationEnvironment(setting.PayPalMode != "live") {
			c.Status(http.StatusBadRequest)
			return
		}
		if o.Status == "paid" {
			c.Redirect(http.StatusFound, "/")
			return
		}
		if o.Status != "pending" {
			c.Status(http.StatusConflict)
			return
		}
	}
	if orderId == "" && tradeNo == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Missing token or trade_no"})
		return
	}

	clientId := setting.PayPalClientId
	clientSecret := setting.PayPalClientSecret
	mode := setting.PayPalMode

	baseUrl := getPayPalBaseUrl(mode)
	accessToken, err := getPayPalAccessToken(clientId, clientSecret, baseUrl)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "PayPal auth failed"})
		return
	}

	captureReq, err := http.NewRequest("POST", baseUrl+fmt.Sprintf("/v2/checkout/orders/%s/capture", url.PathEscape(orderId)), nil)
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	if donation {
		captureReq.Header.Set("PayPal-Request-Id", tradeNo)
	}
	captureReq.Header.Set("Authorization", "Bearer "+accessToken)
	captureReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(captureReq)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Capture request failed"})
		return
	}
	defer resp.Body.Close()

	var capData struct {
		ID            string `json:"id"`
		Status        string `json:"status"`
		PurchaseUnits []struct {
			ReferenceID string `json:"reference_id"`
			Payments    struct {
				Captures []struct {
					ID     string `json:"id"`
					Status string `json:"status"`
					Amount struct {
						CurrencyCode string `json:"currency_code"`
						Value        string `json:"value"`
					} `json:"amount"`
				} `json:"captures"`
			} `json:"payments"`
		} `json:"purchase_units"`
	}
	if err := common.DecodeJson(resp.Body, &capData); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Failed to parse PayPal capture response"})
		return
	}

	if donation && (resp.StatusCode/100 != 2 || capData.Status != "COMPLETED" || capData.ID != orderId || len(capData.PurchaseUnits) != 1) {
		c.Status(http.StatusBadRequest)
		return
	}
	if capData.Status == "COMPLETED" && tradeNo != "" {
		// Verify that PayPal's authoritative reference_id and captured amount
		// match the requested trade_no so an attacker cannot swap a $0.01 order
		// onto a high-value pending trade_no.
		if len(capData.PurchaseUnits) == 0 || capData.PurchaseUnits[0].ReferenceID != tradeNo {
			logger.LogError(c.Request.Context(), fmt.Sprintf("PayPal reference_id mismatch: query=%s", tradeNo))
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "PayPal order reference mismatch"})
			return
		}
		captures := capData.PurchaseUnits[0].Payments.Captures
		if len(captures) == 0 || captures[0].Status != "COMPLETED" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "PayPal capture not completed"})
			return
		}
		if donation {
			if len(captures) != 1 || model.ConfirmHostedDonation(model.DonationProof{Reference: tradeNo, Provider: "paypal", Environment: donationEnvironment(mode != "live"), Currency: captures[0].Amount.CurrencyCode, Amount: captures[0].Amount.Value, Receipt: captures[0].ID, Binding: common.Sha256([]byte(orderId))}) != nil {
				c.Status(http.StatusBadRequest)
				return
			}
			c.Redirect(http.StatusFound, "/")
			return
		}
		capturedVal, parseErr := strconv.ParseFloat(captures[0].Amount.Value, 64)
		if parseErr != nil || capturedVal <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid captured PayPal amount"})
			return
		}
		if existing := model.GetTopUpByTradeNo(tradeNo); existing != nil && existing.Money > 0 && math.Abs(capturedVal-existing.Money) > 0.02 {
			logger.LogError(c.Request.Context(), fmt.Sprintf("PayPal amount mismatch: order=%s expected=%.2f got=%.2f", tradeNo, existing.Money, capturedVal))
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "PayPal amount mismatch"})
			return
		}
		LockOrder(tradeNo)
		_, err := model.CompleteProviderPayment(tradeNo, model.PaymentProviderPayPal, fmt.Sprintf("paypal:%s", orderId), model.PaymentMethodPayPal, c.ClientIP())
		UnlockOrder(tradeNo)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
			return
		}
	}

	c.Redirect(http.StatusFound, "/wallet?payment=success")
}

// ---------------------------------------------------------------------------
// iyzico
// ---------------------------------------------------------------------------

func isIyzicoTopUpEnabled() bool {
	return setting.IyzicoApiKey != "" && setting.IyzicoSecretKey != ""
}

func normalizeIyzicoBaseUrl(raw string) string {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	if raw == "" || lower == "sandbox" || strings.Contains(lower, "sandbox") {
		return "https://sandbox-api.iyzipay.com"
	}
	if lower == "live" || lower == "production" || strings.Contains(lower, "api.iyzipay.com") {
		return "https://api.iyzipay.com"
	}
	return strings.TrimRight(raw, "/")
}

func initializeIyzicoCheckout(tradeNo string, payMoney float64, productName string, userId int, email, ip, callbackUrl string) (string, string, error) {
	apiKey := setting.IyzicoApiKey
	secretKey := setting.IyzicoSecretKey
	baseUrl := normalizeIyzicoBaseUrl(setting.IyzicoBaseUrl)

	if apiKey == "" || secretKey == "" {
		return "", "", fmt.Errorf("iyzico is not configured")
	}

	priceStr := fmt.Sprintf("%.2f", payMoney)
	initPayload := map[string]interface{}{
		"locale":         "tr",
		"conversationId": tradeNo,
		"price":          priceStr,
		"paidPrice":      priceStr,
		"currency":       "TRY",
		"basketId":       tradeNo,
		"paymentGroup":   "PRODUCT",
		"callbackUrl":    callbackUrl,
		"buyer": map[string]string{
			"id":                  strconv.Itoa(userId),
			"name":                "Customer",
			"surname":             "Account",
			"email":               email,
			"identityNumber":      "11111111110",
			"registrationAddress": "Online Delivery",
			"ip":                  ip,
			"city":                "Istanbul",
			"country":             "Turkey",
		},
		"billingAddress": map[string]string{
			"contactName": "Customer Account",
			"city":        "Istanbul",
			"country":     "Turkey",
			"address":     "Online Delivery",
		},
		"basketItems": []map[string]interface{}{
			{
				"id":        tradeNo,
				"name":      productName,
				"category1": "Software",
				"itemType":  "VIRTUAL",
				"price":     priceStr,
			},
		},
	}

	bodyJson, _ := common.Marshal(initPayload)
	endpoint := "/payment/iyzipay/checkoutform/initialize/auth/ecom"

	// iyzico IYZWSv2 HMAC-SHA256 authorization header
	randomKey := common.GetRandomString(16)
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(randomKey + endpoint + string(bodyJson)))
	signature := hex.EncodeToString(mac.Sum(nil))
	authParams := fmt.Sprintf("apiKey:%s&randomKey:%s&signature:%s", apiKey, randomKey, signature)
	authHeader := "IYZWSv2 " + base64.StdEncoding.EncodeToString([]byte(authParams))

	httpReq, _ := http.NewRequest("POST", baseUrl+endpoint, strings.NewReader(string(bodyJson)))
	httpReq.Header.Set("Authorization", authHeader)
	httpReq.Header.Set("x-iyzi-rnd", randomKey)
	httpReq.Header.Set("Content-Type", "application/json")

	httpClient := &http.Client{Timeout: 10 * time.Second}
	res, err := httpClient.Do(httpReq)
	if err != nil {
		return "", "", fmt.Errorf("Failed to connect to iyzico")
	}
	defer res.Body.Close()

	var iyzicoRes struct {
		Status         string `json:"status"`
		PaymentPageUrl string `json:"paymentPageUrl"`
		Token          string `json:"token"`
		ErrorMessage   string `json:"errorMessage"`
	}
	if err := common.DecodeJson(res.Body, &iyzicoRes); err != nil {
		return "", "", fmt.Errorf("Failed to parse iyzico response")
	}

	if iyzicoRes.Status != "success" || iyzicoRes.PaymentPageUrl == "" {
		if iyzicoRes.ErrorMessage != "" {
			return "", "", fmt.Errorf("%s", iyzicoRes.ErrorMessage)
		}
		return "", "", fmt.Errorf("Failed to initialize iyzico checkout")
	}
	return iyzicoRes.PaymentPageUrl, iyzicoRes.Token, nil
}

func RequestIyzico(c *gin.Context) {
	var req GatewayTopUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Invalid request payload"})
		return
	}
	if req.Amount < getMinTopup() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("Amount must be at least %d", getMinTopup())})
		return
	}
	userId := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, userId, req.Amount) {
		return
	}

	group, _ := model.GetUserGroup(userId, true)
	payMoney := getPayMoney(req.Amount, group)
	if payMoney < 0.01 {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Payment amount too low"})
		return
	}

	if setting.IyzicoApiKey == "" || setting.IyzicoSecretKey == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "iyzico is not configured"})
		return
	}

	tradeNo := fmt.Sprintf("USR%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	topUp := &model.TopUp{
		UserId:          userId,
		Amount:          req.Amount,
		Money:           payMoney,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodIyzico,
		PaymentProvider: model.PaymentProviderIyzico,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Failed to create order"})
		return
	}

	callbackUrl := fmt.Sprintf("%s/api/user/iyzico/callback?trade_no=%s", serviceGetCallbackUrl(c), tradeNo)
	pageUrl, token, err := initializeIyzicoCheckout(
		tradeNo, payMoney, fmt.Sprintf("Balance Top-up %d", req.Amount), userId,
		c.GetString("email"), c.ClientIP(), callbackUrl,
	)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"url":     pageUrl,
		"token":   token,
	})
}

func IyzicoCallback(c *gin.Context) {
	tradeNo := c.Query("trade_no")
	token := c.PostForm("token")
	if strings.HasPrefix(tradeNo, "D6") {
		if err := verifyIyzicoDonation(c, tradeNo, token); err != nil {
			c.Status(http.StatusBadRequest)
			return
		}
		c.Redirect(http.StatusFound, "/")
		return
	}

	if token != "" && tradeNo != "" {
		if isSubscriptionTradeNo(tradeNo) {
			verified, rawDetail := verifyIyzicoSubscriptionToken(tradeNo, token)
			if !verified {
				logger.LogError(c.Request.Context(), fmt.Sprintf("iyzico subscription verification failed: trade_no=%s", tradeNo))
				c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
				return
			}
			LockOrder(tradeNo)
			err := model.CompleteSubscriptionOrder(tradeNo, rawDetail, model.PaymentProviderIyzico, model.PaymentMethodIyzico)
			UnlockOrder(tradeNo)
			if err != nil {
				logger.LogError(c.Request.Context(), fmt.Sprintf("iyzico subscription error: %v", err))
				c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=fail"))
				return
			}
			c.Redirect(http.StatusFound, paymentReturnPath("/wallet?pay=success"))
			return
		}
		verified, rawDetail := verifyIyzicoSubscriptionToken(tradeNo, token)
		if !verified {
			logger.LogError(c.Request.Context(), fmt.Sprintf("iyzico wallet verification failed: trade_no=%s", tradeNo))
			c.Redirect(http.StatusFound, "/wallet?payment=fail")
			return
		}
		LockOrder(tradeNo)
		_, err := model.CompleteProviderPayment(tradeNo, model.PaymentProviderIyzico, rawDetail, model.PaymentMethodIyzico, c.ClientIP())
		UnlockOrder(tradeNo)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("iyzico payment completion error: %v", err))
		}
	}

	c.Redirect(http.StatusFound, "/wallet?payment=success")
}

// ---------------------------------------------------------------------------
// Shopify
// ---------------------------------------------------------------------------

func isShopifyTopUpEnabled() bool {
	return setting.ShopifyStoreDomain != "" && setting.ShopifyAccessToken != ""
}

func createShopifyDraftOrder(tradeNo string, payMoney float64, productName string, userId int) (string, error) {
	storeDomain := setting.ShopifyStoreDomain
	accessToken := setting.ShopifyAccessToken

	if storeDomain == "" || accessToken == "" {
		return "", fmt.Errorf("Shopify is not configured")
	}

	// Create Draft Order via Shopify REST API
	draftPayload := map[string]interface{}{
		"draft_order": map[string]interface{}{
			"line_items": []map[string]interface{}{
				{
					"title":    productName,
					"price":    fmt.Sprintf("%.2f", payMoney),
					"quantity": 1,
				},
			},
			"note_attributes": []map[string]string{
				{"name": "trade_no", "value": tradeNo},
				{"name": "user_id", "value": strconv.Itoa(userId)},
			},
		},
	}

	jsonBytes, _ := common.Marshal(draftPayload)
	if strings.HasPrefix(tradeNo, "D6") {
		draftPayload["draft_order"].(map[string]interface{})["currency"] = "USD"
		jsonBytes, _ = common.Marshal(draftPayload)
	}
	shopifyUrl := fmt.Sprintf("https://%s/admin/api/2024-01/draft_orders.json", storeDomain)
	shopReq, _ := http.NewRequest("POST", shopifyUrl, strings.NewReader(string(jsonBytes)))
	shopReq.Header.Set("X-Shopify-Access-Token", accessToken)
	shopReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(shopReq)
	if err != nil {
		return "", fmt.Errorf("Failed to contact Shopify store")
	}
	defer resp.Body.Close()

	var shopRes struct {
		DraftOrder struct {
			Currency   string `json:"currency"`
			TotalPrice string `json:"total_price"`
			Id         int64  `json:"id"`
			InvoiceUrl string `json:"invoice_url"`
		} `json:"draft_order"`
	}
	if err := common.DecodeJson(resp.Body, &shopRes); err != nil || shopRes.DraftOrder.InvoiceUrl == "" {
		return "", fmt.Errorf("Failed to generate Shopify checkout URL")
	}
	if strings.HasPrefix(tradeNo, "D6") && (shopRes.DraftOrder.Currency != "USD" || shopRes.DraftOrder.TotalPrice != fmt.Sprintf("%.2f", payMoney)) {
		return "", service.ErrPaymentUnavailable
	}
	return shopRes.DraftOrder.InvoiceUrl, nil
}

func RequestShopify(c *gin.Context) {
	var req GatewayTopUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Invalid request payload"})
		return
	}
	if req.Amount < getMinTopup() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("Amount must be at least %d", getMinTopup())})
		return
	}
	userId := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, userId, req.Amount) {
		return
	}

	group, _ := model.GetUserGroup(userId, true)
	payMoney := getPayMoney(req.Amount, group)
	if payMoney < 0.01 {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Amount too small"})
		return
	}

	if setting.ShopifyStoreDomain == "" || setting.ShopifyAccessToken == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Shopify is not configured"})
		return
	}

	tradeNo := fmt.Sprintf("USR%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	topUp := &model.TopUp{
		UserId:          userId,
		Amount:          req.Amount,
		Money:           payMoney,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodShopify,
		PaymentProvider: model.PaymentProviderShopify,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Failed to create order"})
		return
	}

	invoiceUrl, err := createShopifyDraftOrder(tradeNo, payMoney, fmt.Sprintf("API Credit Top-up (%d Quota)", req.Amount), userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":  "success",
		"url":      invoiceUrl,
		"trade_no": tradeNo,
	})
}

func ShopifyWebhook(c *gin.Context) {
	hmacHeader := c.GetHeader("X-Shopify-Hmac-Sha256")
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.String(http.StatusBadRequest, "Bad body")
		return
	}

	webhookSecret := setting.ShopifyWebhookSecret

	if webhookSecret == "" || hmacHeader == "" {
		c.String(http.StatusUnauthorized, "Missing webhook authentication")
		return
	}
	h := hmac.New(sha256.New, []byte(webhookSecret))
	h.Write(data)
	expectedHmac := base64.StdEncoding.EncodeToString(h.Sum(nil))
	if !hmac.Equal([]byte(hmacHeader), []byte(expectedHmac)) {
		logger.LogError(c.Request.Context(), "Shopify webhook HMAC mismatch")
		c.String(http.StatusUnauthorized, "HMAC mismatch")
		return
	}

	topic := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Shopify-Topic")))
	if topic != "" && topic != "orders/paid" && topic != "orders/fulfilled" {
		c.String(http.StatusOK, "Ignored topic")
		return
	}

	var orderEvent struct {
		ID              int64  `json:"id"`
		Total           string `json:"total_price"`
		Currency        string `json:"currency"`
		Test            bool   `json:"test"`
		FinancialStatus string `json:"financial_status"`
		NoteAttributes  []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"note_attributes"`
	}
	if err := common.Unmarshal(data, &orderEvent); err == nil {
		if strings.ToLower(strings.TrimSpace(orderEvent.FinancialStatus)) != "paid" {
			c.String(http.StatusOK, "Order not paid")
			return
		}
		for _, attr := range orderEvent.NoteAttributes {
			if attr.Name == "trade_no" && attr.Value != "" {
				if strings.HasPrefix(attr.Value, "D6") {
					if orderEvent.ID <= 0 || topic != "orders/paid" || model.ConfirmHostedDonation(model.DonationProof{Reference: attr.Value, Provider: "shopify", Environment: donationEnvironment(orderEvent.Test), Currency: orderEvent.Currency, Amount: orderEvent.Total, Receipt: strconv.FormatInt(orderEvent.ID, 10), Binding: common.Sha256([]byte(c.GetHeader("X-Shopify-Shop-Domain")))}) != nil {
						c.Status(http.StatusBadRequest)
						return
					}
					c.String(http.StatusOK, "OK")
					return
				}
				LockOrder(attr.Value)
				_, err := model.CompleteProviderPayment(attr.Value, model.PaymentProviderShopify, string(data), model.PaymentMethodShopify, c.ClientIP())
				UnlockOrder(attr.Value)
				if err != nil {
					logger.LogError(c.Request.Context(), fmt.Sprintf("Shopify payment completion error: %v", err))
				}
				break
			}
		}
	}

	c.String(http.StatusOK, "OK")
}

func serviceGetCallbackUrl(c *gin.Context) string {
	return service.GetCallbackAddress()
}
