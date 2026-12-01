package controller

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

type SubscriptionGatewayPayRequest struct {
	PlanId        int    `json:"plan_id"`
	PaymentMethod string `json:"payment_method"`
}

// dedicatedSubscriptionGateways maps the pay-method slug to the provider that
// owns its callback. These gateways top up wallets through their own APIs and
// previously could not buy subscriptions at all, so the purchase dialog had to
// hide every one of them and offer ePay only.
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

func loadPurchasablePlan(c *gin.Context, planId int) (*model.SubscriptionPlan, bool) {
	plan, err := model.GetSubscriptionPlanById(planId)
	if err != nil || plan == nil {
		common.ApiErrorMsg(c, "Subscription plan not found")
		return nil, false
	}
	if !plan.Enabled {
		common.ApiErrorMsg(c, "Subscription plan is disabled")
		return nil, false
	}
	if plan.PriceAmount < 0.01 {
		common.ApiErrorMsg(c, "Subscription plan amount is too low")
		return nil, false
	}
	if plan.MaxPurchasePerUser > 0 {
		count, err := model.CountUserSubscriptionsByPlan(c.GetInt("id"), plan.Id)
		if err != nil {
			common.ApiError(c, err)
			return nil, false
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			common.ApiErrorMsg(c, "Purchase limit reached for this plan")
			return nil, false
		}
	}
	return plan, true
}

// SubscriptionRequestGateway starts a subscription checkout on one of the
// dedicated gateways. The trade number is the only state the callback needs:
// CompleteProviderPayment inspects it and finishes either the subscription
// order or a wallet top-up.
func SubscriptionRequestGateway(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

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

	plan, ok := loadPurchasablePlan(c, req.PlanId)
	if !ok {
		return
	}

	userId := c.GetInt("id")
	tradeNo := fmt.Sprintf("SUBUSR%dNO%s%d", userId, common.GetRandomString(6), time.Now().Unix())
	order := &model.SubscriptionOrder{
		UserId:          userId,
		PlanId:          plan.Id,
		Money:           plan.PriceAmount,
		TradeNo:         tradeNo,
		PaymentMethod:   method,
		PaymentProvider: provider,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := order.Insert(); err != nil {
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
