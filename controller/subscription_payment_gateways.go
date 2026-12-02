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
	"github.com/thanhpk/randstr"
	"github.com/waffo-com/waffo-go/types/order"
)

type SubscriptionGatewayPayRequest struct {
	PlanId         int    `json:"plan_id"`
	PaymentMethod  string `json:"payment_method"`
	PayMethodIndex *int   `json:"pay_method_index"`
	PayMethodType  string `json:"pay_method_type"`
	PayMethodName  string `json:"pay_method_name"`
}

var dedicatedSubscriptionGateways = map[string]string{
	model.PaymentMethodShopier: model.PaymentProviderShopier,
	model.PaymentMethodPayTR:   model.PaymentProviderPayTR,
	model.PaymentMethodPayPal:  model.PaymentProviderPayPal,
	model.PaymentMethodIyzico:  model.PaymentProviderIyzico,
	model.PaymentMethodShopify: model.PaymentProviderShopify,
}

func isDedicatedSubscriptionGatewayEnabled(method string) bool {
	switch method {
	case model.PaymentMethodShopier:
		return isShopierTopUpEnabled()
	case model.PaymentMethodPayTR:
		return isPayTRTopUpEnabled()
	case model.PaymentMethodPayPal:
		return isPayPalTopUpEnabled()
	case model.PaymentMethodIyzico:
		return isIyzicoTopUpEnabled()
	case model.PaymentMethodShopify:
		return isShopifyTopUpEnabled()
	default:
		return false
	}
}

func loadPurchasableSubscriptionPlan(c *gin.Context, planId int) (*model.SubscriptionPlan, int, bool) {
	if !requirePaymentCompliance(c) {
		return nil, 0, false
	}
	if planId <= 0 {
		common.ApiErrorMsg(c, "Invalid request parameters")
		return nil, 0, false
	}
	plan, err := model.GetSubscriptionPlanById(planId)
	if err != nil {
		common.ApiError(c, err)
		return nil, 0, false
	}
	if !plan.Enabled {
		common.ApiErrorMsg(c, "Subscription plan is disabled")
		return nil, 0, false
	}
	if plan.PriceAmount < 0.01 {
		common.ApiErrorMsg(c, "Subscription plan amount is too low")
		return nil, 0, false
	}
	userId := c.GetInt("id")
	if plan.MaxPurchasePerUser > 0 {
		count, err := model.CountUserSubscriptionsByPlan(userId, plan.Id)
		if err != nil {
			common.ApiError(c, err)
			return nil, 0, false
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			common.ApiErrorMsg(c, "Purchase limit reached for this plan")
			return nil, 0, false
		}
	}
	return plan, userId, true
}

func isSubscriptionTradeNo(tradeNo string) bool {
	return strings.HasPrefix(tradeNo, "SUB")
}

// SubscriptionRequestGateway starts a subscription checkout on one of the
// dedicated gateways (Shopier, PayTR, PayPal, iyzico, Shopify).
func SubscriptionRequestGateway(c *gin.Context) {
	var req SubscriptionGatewayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PlanId <= 0 {
		common.ApiErrorMsg(c, "Invalid request parameters")
		return
	}
	method := strings.ToLower(strings.TrimSpace(req.PaymentMethod))
	provider, ok := dedicatedSubscriptionGateways[method]
	if !ok {
		common.ApiErrorMsg(c, "This payment method is not available for subscriptions")
		return
	}
	if !isDedicatedSubscriptionGatewayEnabled(method) {
		common.ApiErrorMsg(c, "Payment gateway is not configured by the administrator")
		return
	}
	plan, userId, ok := loadPurchasableSubscriptionPlan(c, req.PlanId)
	if !ok {
		return
	}

	tradeNo := fmt.Sprintf("SUBUSR%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	subOrder := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           plan.PriceAmount,
		TradeNo:         tradeNo,
		PaymentMethod:   method,
		PaymentProvider: provider,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := subOrder.Insert(); err != nil {
		common.ApiErrorMsg(c, "Failed to create payment order")
		return
	}

	callBackAddress := serviceGetCallbackUrl(c)
	productName := fmt.Sprintf("Subscription: %s", plan.Title)
	email := c.GetString("email")
	if email == "" {
		email = fmt.Sprintf("user_%d@platform.local", userId)
	}
	failOrder := func(message string) {
		_ = model.ExpireSubscriptionOrder(tradeNo, provider)
		common.ApiErrorMsg(c, message)
	}

	switch method {
	case model.PaymentMethodShopier:
		action, params := buildShopierPayment(tradeNo, plan.PriceAmount, productName, userId, email)
		c.JSON(http.StatusOK, gin.H{"message": "success", "url": action, "data": params})
	case model.PaymentMethodPayTR:
		token, err := requestPayTRToken(
			tradeNo, plan.PriceAmount, productName, userId, email, c.ClientIP(),
			callBackAddress+"/wallet?payment=success", callBackAddress+"/wallet?payment=fail",
		)
		if err != nil {
			failOrder(err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"message": "success",
			"url":     fmt.Sprintf("https://www.paytr.com/odeme/guvenli/%s", token),
			"token":   token,
		})
	case model.PaymentMethodPayPal:
		returnUrl := fmt.Sprintf("%s/wallet?trade_no=%s&payment=paypal", callBackAddress, tradeNo)
		approvalUrl, orderId, err := createPayPalOrder(tradeNo, plan.PriceAmount, returnUrl, callBackAddress+"/wallet")
		if err != nil {
			failOrder(err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"message":  "success",
			"url":      approvalUrl,
			"order_id": orderId,
			"trade_no": tradeNo,
		})
	case model.PaymentMethodIyzico:
		callbackUrl := fmt.Sprintf("%s/api/user/iyzico/callback?trade_no=%s", callBackAddress, tradeNo)
		pageUrl, token, err := initializeIyzicoCheckout(tradeNo, plan.PriceAmount, productName, userId, email, c.ClientIP(), callbackUrl)
		if err != nil {
			failOrder(err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "success", "url": pageUrl, "token": token})
	case model.PaymentMethodShopify:
		invoiceUrl, err := createShopifyDraftOrder(tradeNo, plan.PriceAmount, productName, userId)
		if err != nil {
			failOrder(err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "success", "url": invoiceUrl, "trade_no": tradeNo})
	}
}

// ---------------------------------------------------------------------------
// Shopier Subscription
// ---------------------------------------------------------------------------

func SubscriptionRequestShopier(c *gin.Context) {
	var req SubscriptionGatewayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "Invalid request parameters")
		return
	}
	plan, userId, ok := loadPurchasableSubscriptionPlan(c, req.PlanId)
	if !ok {
		return
	}
	if !isShopierTopUpEnabled() {
		common.ApiErrorMsg(c, "Shopier is not configured")
		return
	}

	tradeNo := fmt.Sprintf("SUBSHP%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	subOrder := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           plan.PriceAmount,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodShopier,
		PaymentProvider: model.PaymentProviderShopier,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := subOrder.Insert(); err != nil {
		common.ApiErrorMsg(c, "Failed to create payment order")
		return
	}

	randomNr := common.GetRandomString(8)
	currency := "1" // 0: TRY, 1: USD, 2: EUR (subscription plan prices are USD)
	priceStr := fmt.Sprintf("%.2f", plan.PriceAmount)
	macData := setting.ShopierApiKey + randomNr + tradeNo + currency + priceStr
	h := hmac.New(sha256.New, []byte(setting.ShopierApiSecret))
	h.Write([]byte(macData))
	signature := base64.StdEncoding.EncodeToString(h.Sum(nil))

	callbackUrl := serviceGetCallbackUrl(c) + "/api/user/shopier/notify"
	params := gin.H{
		"API_key":           setting.ShopierApiKey,
		"website_index":     setting.ShopierWebsiteIndex,
		"platform_order_id": tradeNo,
		"product_name":      fmt.Sprintf("Subscription: %s", plan.Title),
		"product_type":      "0",
		"buyer_name":        "Customer",
		"buyer_surname":     "Account",
		"buyer_email":       c.GetString("email"),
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

	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"url":     "https://www.shopier.com/ShowProduct/api_pay4.php",
		"data":    params,
	})
}

// ---------------------------------------------------------------------------
// PayTR Subscription
// ---------------------------------------------------------------------------

func SubscriptionRequestPayTR(c *gin.Context) {
	var req SubscriptionGatewayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "Invalid request parameters")
		return
	}
	plan, userId, ok := loadPurchasableSubscriptionPlan(c, req.PlanId)
	if !ok {
		return
	}
	if !isPayTRTopUpEnabled() {
		common.ApiErrorMsg(c, "PayTR is not configured")
		return
	}

	tradeNo := fmt.Sprintf("SUBPTR%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	subOrder := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           plan.PriceAmount,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodPayTR,
		PaymentProvider: model.PaymentProviderPayTR,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := subOrder.Insert(); err != nil {
		common.ApiErrorMsg(c, "Failed to create payment order")
		return
	}

	email := c.GetString("email")
	if email == "" {
		email = fmt.Sprintf("user_%d@platform.local", userId)
	}
	paymentAmount := int(math.Round(plan.PriceAmount * 100))
	basketJson, _ := common.Marshal([][]interface{}{
		{fmt.Sprintf("Subscription: %s", plan.Title), fmt.Sprintf("%.2f", plan.PriceAmount), 1},
	})
	userBasket := base64.StdEncoding.EncodeToString(basketJson)
	userIp := c.ClientIP()
	timeoutLimit := "30"
	debugOn := "0"
	testModeStr := "0"
	if setting.PayTRTestMode {
		testModeStr = "1"
	}
	noInstallment := "1"
	maxInstallment := "0"
	currency := "USD"

	hashStr := fmt.Sprintf("%s%s%s%s%d%s%s%s%s%s%s",
		setting.PayTRMerchantId, userIp, tradeNo, email, paymentAmount, userBasket, noInstallment, maxInstallment, currency, testModeStr, setting.PayTRMerchantSalt)
	h := hmac.New(sha256.New, []byte(setting.PayTRMerchantKey))
	h.Write([]byte(hashStr))
	paytrToken := base64.StdEncoding.EncodeToString(h.Sum(nil))

	callBackAddress := serviceGetCallbackUrl(c)
	merchantOkUrl := callBackAddress + "/wallet?pay=success"
	merchantFailUrl := callBackAddress + "/wallet?pay=fail"

	formParams := url.Values{
		"merchant_id":       {setting.PayTRMerchantId},
		"user_ip":           {userIp},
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

	httpClient := &http.Client{Timeout: 15 * time.Second}
	resp, err := httpClient.PostForm("https://www.paytr.com/odeme/api/get-token", formParams)
	if err != nil {
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderPayTR)
		common.ApiErrorMsg(c, "Failed to connect to PayTR")
		return
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var paytrRes struct {
		Status string `json:"status"`
		Token  string `json:"token"`
		Reason string `json:"reason"`
	}
	if err := common.Unmarshal(bodyBytes, &paytrRes); err != nil || paytrRes.Status != "success" {
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderPayTR)
		msg := paytrRes.Reason
		if msg == "" {
			msg = "Failed to initiate PayTR payment"
		}
		common.ApiErrorMsg(c, msg)
		return
	}

	iframeUrl := fmt.Sprintf("https://www.paytr.com/odeme/guvenli/%s", paytrRes.Token)
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"url":     iframeUrl,
		"data":    gin.H{"checkout_url": iframeUrl, "token": paytrRes.Token},
	})
}

// ---------------------------------------------------------------------------
// PayPal Subscription
// ---------------------------------------------------------------------------

func SubscriptionRequestPayPal(c *gin.Context) {
	var req SubscriptionGatewayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "Invalid request parameters")
		return
	}
	plan, userId, ok := loadPurchasableSubscriptionPlan(c, req.PlanId)
	if !ok {
		return
	}
	if !isPayPalTopUpEnabled() {
		common.ApiErrorMsg(c, "PayPal is not configured")
		return
	}

	baseUrl := getPayPalBaseUrl(setting.PayPalMode)
	accessToken, err := getPayPalAccessToken(setting.PayPalClientId, setting.PayPalClientSecret, baseUrl)
	if err != nil || accessToken == "" {
		common.ApiErrorMsg(c, "Failed to authenticate with PayPal")
		return
	}

	tradeNo := fmt.Sprintf("SUBPPL%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	subOrder := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           plan.PriceAmount,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodPayPal,
		PaymentProvider: model.PaymentProviderPayPal,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := subOrder.Insert(); err != nil {
		common.ApiErrorMsg(c, "Failed to create payment order")
		return
	}

	callBackAddress := serviceGetCallbackUrl(c)
	returnUrl := fmt.Sprintf("%s/api/user/paypal/capture?trade_no=%s", callBackAddress, tradeNo)
	cancelUrl := callBackAddress + "/wallet?pay=cancel"

	orderBody := map[string]interface{}{
		"intent": "CAPTURE",
		"purchase_units": []map[string]interface{}{
			{
				"reference_id": tradeNo,
				"description":  fmt.Sprintf("Subscription: %s", plan.Title),
				"amount": map[string]string{
					"currency_code": "USD",
					"value":         fmt.Sprintf("%.2f", plan.PriceAmount),
				},
			},
		},
		"application_context": map[string]string{
			"return_url": returnUrl,
			"cancel_url": cancelUrl,
		},
	}

	jsonBytes, _ := common.Marshal(orderBody)
	createReq, _ := http.NewRequest(http.MethodPost, baseUrl+"/v2/checkout/orders", strings.NewReader(string(jsonBytes)))
	createReq.Header.Set("Authorization", "Bearer "+accessToken)
	createReq.Header.Set("Content-Type", "application/json")

	httpClient := &http.Client{Timeout: 15 * time.Second}
	orderResp, err := httpClient.Do(createReq)
	if err != nil {
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderPayPal)
		common.ApiErrorMsg(c, "Failed to create PayPal order")
		return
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
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderPayPal)
		common.ApiErrorMsg(c, "Failed to parse PayPal response")
		return
	}

	approvalUrl := ""
	for _, l := range orderData.Links {
		if l.Rel == "approve" {
			approvalUrl = l.Href
			break
		}
	}
	if approvalUrl == "" {
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderPayPal)
		common.ApiErrorMsg(c, "Failed to obtain PayPal approval link")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"url":     approvalUrl,
		"data":    gin.H{"checkout_url": approvalUrl, "order_id": orderData.Id, "trade_no": tradeNo},
	})
}

// ---------------------------------------------------------------------------
// iyzico Subscription
// ---------------------------------------------------------------------------

func verifyIyzicoSubscriptionToken(tradeNo, token string) (bool, string) {
	apiKey := setting.IyzicoApiKey
	secretKey := setting.IyzicoSecretKey
	if apiKey == "" || secretKey == "" || token == "" {
		return false, ""
	}
	baseUrl := normalizeIyzicoBaseUrl(setting.IyzicoBaseUrl)
	reqBody := map[string]string{
		"locale":         "tr",
		"conversationId": tradeNo,
		"token":          token,
	}
	bodyJson, _ := common.Marshal(reqBody)
	endpoint := "/payment/iyzipay/checkoutform/auth/ecom/detail"
	randomKey := common.GetRandomString(10)
	pkiString := fmt.Sprintf("apiKey=%s&randomKey=%s&signature=%s", apiKey, randomKey, secretKey)
	h := sha256.New()
	h.Write([]byte(pkiString + string(bodyJson)))
	hashString := hex.EncodeToString(h.Sum(nil))

	httpReq, err := http.NewRequest(http.MethodPost, baseUrl+endpoint, strings.NewReader(string(bodyJson)))
	if err != nil {
		return false, ""
	}
	httpReq.Header.Set("Authorization", fmt.Sprintf("IYZWS %s:%s", apiKey, hashString))
	httpReq.Header.Set("Content-Type", "application/json")

	httpClient := &http.Client{Timeout: 15 * time.Second}
	res, err := httpClient.Do(httpReq)
	if err != nil {
		return false, ""
	}
	defer res.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var parsed struct {
		Status        string `json:"status"`
		PaymentStatus string `json:"paymentStatus"`
		BasketId      string `json:"basketId"`
	}
	if err := common.Unmarshal(raw, &parsed); err != nil {
		return false, string(raw)
	}
	ok := strings.EqualFold(parsed.Status, "success") &&
		strings.EqualFold(parsed.PaymentStatus, "SUCCESS") &&
		(parsed.BasketId == "" || parsed.BasketId == tradeNo)
	return ok, string(raw)
}

func SubscriptionRequestIyzico(c *gin.Context) {
	var req SubscriptionGatewayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "Invalid request parameters")
		return
	}
	plan, userId, ok := loadPurchasableSubscriptionPlan(c, req.PlanId)
	if !ok {
		return
	}
	if !isIyzicoTopUpEnabled() {
		common.ApiErrorMsg(c, "iyzico is not configured")
		return
	}

	tradeNo := fmt.Sprintf("SUBIYZ%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	subOrder := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           plan.PriceAmount,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodIyzico,
		PaymentProvider: model.PaymentProviderIyzico,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := subOrder.Insert(); err != nil {
		common.ApiErrorMsg(c, "Failed to create payment order")
		return
	}

	baseUrl := normalizeIyzicoBaseUrl(setting.IyzicoBaseUrl)
	callbackUrl := fmt.Sprintf("%s/api/user/iyzico/callback?trade_no=%s", serviceGetCallbackUrl(c), tradeNo)
	priceStr := fmt.Sprintf("%.2f", plan.PriceAmount)

	initPayload := map[string]interface{}{
		"locale":         "tr",
		"conversationId": tradeNo,
		"price":          priceStr,
		"paidPrice":      priceStr,
		"currency":       "USD",
		"basketId":       tradeNo,
		"paymentGroup":   "SUBSCRIPTION",
		"callbackUrl":    callbackUrl,
		"buyer": map[string]string{
			"id":                  strconv.Itoa(userId),
			"name":                "Customer",
			"surname":             "Account",
			"email":               c.GetString("email"),
			"identityNumber":      "11111111110",
			"registrationAddress": "Online Delivery",
			"ip":                  c.ClientIP(),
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
				"name":      fmt.Sprintf("Subscription: %s", plan.Title),
				"category1": "Software",
				"itemType":  "VIRTUAL",
				"price":     priceStr,
			},
		},
	}

	bodyJson, _ := common.Marshal(initPayload)
	endpoint := "/payment/iyzipay/checkoutform/initialize/auth/ecom"
	pkiString := fmt.Sprintf("apiKey=%s&randomKey=123456789&signature=%s", setting.IyzicoApiKey, setting.IyzicoSecretKey)
	h := sha256.New()
	h.Write([]byte(pkiString + string(bodyJson)))
	hashString := hex.EncodeToString(h.Sum(nil))

	httpReq, _ := http.NewRequest(http.MethodPost, baseUrl+endpoint, strings.NewReader(string(bodyJson)))
	httpReq.Header.Set("Authorization", fmt.Sprintf("IYZWS %s:%s", setting.IyzicoApiKey, hashString))
	httpReq.Header.Set("Content-Type", "application/json")

	httpClient := &http.Client{Timeout: 15 * time.Second}
	res, err := httpClient.Do(httpReq)
	if err != nil {
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderIyzico)
		common.ApiErrorMsg(c, "Failed to connect to iyzico")
		return
	}
	defer res.Body.Close()

	var iyzicoRes struct {
		Status         string `json:"status"`
		PaymentPageUrl string `json:"paymentPageUrl"`
		Token          string `json:"token"`
		ErrorMessage   string `json:"errorMessage"`
	}
	_ = common.DecodeJson(res.Body, &iyzicoRes)

	if iyzicoRes.Status != "success" && iyzicoRes.PaymentPageUrl == "" {
		_ = model.ExpireSubscriptionOrder(tradeNo, model.PaymentProviderIyzico)
		msg := iyzicoRes.ErrorMessage
		if msg == "" {
			msg = "Failed to initiate iyzico payment"
		}
		common.ApiErrorMsg(c, msg)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"url":     iyzicoRes.PaymentPageUrl,
		"data":    gin.H{"checkout_url": iyzicoRes.PaymentPageUrl, "token": iyzicoRes.Token},
	})
}

// ---------------------------------------------------------------------------
// Waffo (Direct) Subscription
// ---------------------------------------------------------------------------

func SubscriptionRequestWaffo(c *gin.Context) {
	if !isWaffoTopUpEnabled() {
		common.ApiErrorMsg(c, "Waffo payment is not enabled")
		return
	}
	var req SubscriptionGatewayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "Invalid request parameters")
		return
	}
	plan, userId, ok := loadPurchasableSubscriptionPlan(c, req.PlanId)
	if !ok {
		return
	}
	user, err := model.GetUserById(userId, false)
	if err != nil || user == nil {
		common.ApiErrorMsg(c, "User not found")
		return
	}

	var resolvedPayMethodType, resolvedPayMethodName string
	methods := setting.GetWaffoPayMethods()
	if req.PayMethodIndex != nil {
		idx := *req.PayMethodIndex
		if idx < 0 || idx >= len(methods) {
			common.ApiErrorMsg(c, "Unsupported payment method")
			return
		}
		resolvedPayMethodType = methods[idx].PayMethodType
		resolvedPayMethodName = methods[idx].PayMethodName
	} else if req.PayMethodType != "" {
		for _, m := range methods {
			if m.PayMethodType == req.PayMethodType && m.PayMethodName == req.PayMethodName {
				resolvedPayMethodType = m.PayMethodType
				resolvedPayMethodName = m.PayMethodName
				break
			}
		}
	}

	merchantOrderId := fmt.Sprintf("SUBWAFFO-%d-%d-%s", userId, time.Now().UnixMilli(), randstr.String(6))
	subOrder := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           plan.PriceAmount,
		TradeNo:         merchantOrderId,
		PaymentMethod:   model.PaymentMethodWaffo,
		PaymentProvider: model.PaymentProviderWaffo,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := subOrder.Insert(); err != nil {
		common.ApiErrorMsg(c, "Failed to create payment order")
		return
	}

	sdk, err := getWaffoSDK()
	if err != nil {
		_ = model.ExpireSubscriptionOrder(merchantOrderId, model.PaymentProviderWaffo)
		common.ApiErrorMsg(c, "Payment gateway configuration error")
		return
	}

	callbackAddr := service.GetCallbackAddress()
	notifyUrl := callbackAddr + "/api/waffo/webhook"
	if setting.WaffoNotifyUrl != "" {
		notifyUrl = setting.WaffoNotifyUrl
	}
	returnUrl := paymentReturnPath("/wallet?pay=success")
	if setting.WaffoReturnUrl != "" {
		returnUrl = setting.WaffoReturnUrl
	}

	appName := strings.TrimSpace(common.SystemName)
	if appName == "" {
		appName = "New API"
	}
	currency := "USD"
	goodsInfo := &order.GoodsInfo{
		GoodsName: fmt.Sprintf("Subscription: %s", plan.Title),
		AppName:   appName,
	}
	createParams := &order.CreateOrderParams{
		PaymentRequestID: merchantOrderId,
		MerchantOrderID:  merchantOrderId,
		OrderAmount:      formatWaffoAmount(plan.PriceAmount, currency),
		OrderCurrency:    currency,
		OrderDescription: goodsInfo.GoodsName,
		OrderRequestedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		NotifyURL:        notifyUrl,
		MerchantInfo: &order.MerchantInfo{
			MerchantID: setting.WaffoMerchantId,
		},
		UserInfo: &order.UserInfo{
			UserID:       strconv.Itoa(user.Id),
			UserEmail:    getWaffoUserEmail(user),
			UserTerminal: "WEB",
		},
		PaymentInfo: &order.PaymentInfo{
			ProductName:   "ONE_TIME_PAYMENT",
			PayMethodType: resolvedPayMethodType,
			PayMethodName: resolvedPayMethodName,
		},
		GoodsInfo:          goodsInfo,
		SuccessRedirectURL: returnUrl,
		FailedRedirectURL:  paymentReturnPath("/wallet?pay=fail"),
	}
	resp, err := sdk.Order().Create(c.Request.Context(), createParams, nil)
	if err != nil || !resp.IsSuccess() {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("Waffo subscription order create failed user_id=%d trade_no=%s err=%v", userId, merchantOrderId, err))
		_ = model.ExpireSubscriptionOrder(merchantOrderId, model.PaymentProviderWaffo)
		common.ApiErrorMsg(c, "Failed to initiate Waffo payment")
		return
	}

	orderData := resp.GetData()
	paymentUrl := orderData.FetchRedirectURL()
	if paymentUrl == "" {
		paymentUrl = orderData.OrderAction
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"checkout_url": paymentUrl,
			"payment_url":  paymentUrl,
			"order_id":     merchantOrderId,
		},
	})
}
