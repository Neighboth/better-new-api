package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/checkout/session"
	"gorm.io/gorm"
)

const legacyDonationMaximumUSD = "5000.00"

func legacyMinimumUSD(slug string, configured int) string {
	return service.PaymentMinimumUSD(slug, decimal.NewFromInt(int64(configured))).StringFixed(2)
}

func legacyDonationProviders() []service.PaymentProviderInfo {
	result := []service.PaymentProviderInfo{}
	if operation_setting.IsPaymentComplianceConfirmed() {
		seen := make(map[string]bool)
		for _, method := range operation_setting.PayMethods {
			slug := strings.ToLower(strings.TrimSpace(method["type"]))
			if seen[slug] || !model.IsLegacyDonationProvider(model.LegacyEPayPrefix+slug) {
				continue
			}
			seen[slug] = true
			minimum := legacyMinimumUSD(slug, operation_setting.MinTopUp)
			name := strings.TrimSpace(method["name"])
			if name == "" {
				name = strings.ToUpper(slug) + " (EPay)"
			}
			id := model.LegacyEPayPrefix + slug
			result = append(result, service.PaymentProviderInfo{
				ID: id, Name: name, Environment: "production", Currency: "USD",
				Network: "EPay", MinimumUSD: minimum,
				MaximumUSD: legacyDonationMaximumUSD, Available: model.LegacyDonationProviderAvailable(id),
			})
		}
	}
	stripeID := model.DonationProviderStripe
	stripeMin := legacyMinimumUSD(stripeID, setting.StripeMinTopUp)
	result = append(result, service.PaymentProviderInfo{
		ID: stripeID, Name: "Stripe", Environment: legacyStripeEnvironment(), Currency: "USD",
		PayCurrency: "USD", Network: "Stripe", MinimumUSD: stripeMin,
		MaximumUSD: legacyDonationMaximumUSD, Available: model.LegacyDonationProviderAvailable(stripeID),
	})
	cryptoID := model.DonationProviderCrypto
	result = append(result, service.PaymentProviderInfo{
		ID: cryptoID, Name: "Crypto", Environment: "production", Currency: "USD",
		PayCurrency: "USD", Network: "Crypto", MinimumUSD: legacyMinimumUSD(cryptoID, getCryptoMinTopup()),
		MaximumUSD: legacyDonationMaximumUSD, Available: model.LegacyDonationProviderAvailable(cryptoID),
	})
	return append(result, hostedDonationProviders()...)
}

func legacyStripeEnvironment() string {
	if strings.HasPrefix(strings.TrimSpace(setting.StripeApiSecret), "sk_test") || strings.HasPrefix(strings.TrimSpace(setting.StripeApiSecret), "rk_test") {
		return "sandbox"
	}
	return "production"
}

func findLegacyDonationProvider(id string) (service.PaymentProviderInfo, bool) {
	for _, provider := range legacyDonationProviders() {
		if provider.ID == id {
			return provider, true
		}
	}
	return service.PaymentProviderInfo{}, false
}

func legacyDonationCreatorKey(userID int, requestID string) (string, error) {
	parsed, err := uuid.Parse(requestID)
	if err != nil || userID <= 0 {
		return "", service.ErrPaymentInvalid
	}
	sum := sha256.Sum256([]byte(strconv.Itoa(userID) + ":" + parsed.String()))
	return hex.EncodeToString(sum[:]), nil
}

func findLegacyDonationIdempotentOrder(userID int, input service.PaymentOrderRequest, key string) (*model.PaymentOrder, bool, error) {
	var existing model.PaymentOrder
	err := model.DB.Where("creator_key = ?", key).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, service.ErrPaymentUnavailable
	}
	amount, _ := model.ParsePaymentDecimal(input.AmountUSD)
	if existing.UserID != userID ||
		existing.Purpose != model.PaymentPurposeDonation ||
		existing.ModelID != input.ModelID ||
		existing.Provider != input.Provider ||
		existing.AmountUSD != amount.StringFixed(2) {
		return nil, false, service.ErrPaymentInvalid
	}
	existing.HydrateCheckoutParams()
	return &existing, true, nil
}

func validateLegacyDonationRequest(userID int, input service.PaymentOrderRequest) (decimal.Decimal, service.PaymentProviderInfo, string, error) {
	if input.Purpose != model.PaymentPurposeDonation || input.ModelID <= 0 {
		return decimal.Zero, service.PaymentProviderInfo{}, "", service.ErrPaymentInvalid
	}
	amount, err := setting.ParsePaymentUSD(input.AmountUSD)
	if err != nil {
		return decimal.Zero, service.PaymentProviderInfo{}, "", service.ErrPaymentInvalid
	}
	provider, ok := findLegacyDonationProvider(input.Provider)
	if !ok || !provider.Available {
		return decimal.Zero, provider, "", service.ErrPaymentUnavailable
	}
	minimum, err := model.ParsePaymentDecimal(provider.MinimumUSD)
	if err != nil {
		return decimal.Zero, provider, "", service.ErrPaymentUnavailable
	}
	maximum, err := model.ParsePaymentDecimal(provider.MaximumUSD)
	if err != nil {
		return decimal.Zero, provider, "", service.ErrPaymentUnavailable
	}
	if amount.LessThan(minimum) || amount.GreaterThan(maximum) {
		return decimal.Zero, provider, "", service.ErrPaymentInvalid
	}
	if err := model.ValidateDonationModel(input.ModelID, input.Provider); err != nil {
		return decimal.Zero, provider, "", service.ErrPaymentInvalid
	}
	var key string
	if userID > 0 {
		user, err := model.GetUserById(userID, false)
		if err != nil || user == nil || user.Status != common.UserStatusEnabled {
			return decimal.Zero, provider, "", service.ErrPaymentInvalid
		}
		key, err = legacyDonationCreatorKey(userID, input.RequestID)
		if err != nil {
			return decimal.Zero, provider, "", err
		}
	} else {
		parsed, parseErr := uuid.Parse(input.RequestID)
		if userID != 0 || len(input.GuestKey) != 64 || parseErr != nil {
			return decimal.Zero, provider, "", service.ErrPaymentInvalid
		}
		key = common.Sha256([]byte("guest:" + input.GuestKey + ":" + parsed.String()))
	}

	return amount, provider, key, nil
}

func createLegacyDonationOrder(c *gin.Context, input service.PaymentOrderRequest) (*model.PaymentOrder, error) {
	userID := c.GetInt("id")
	input.GuestKey = c.GetString("donation_guest_key")
	amount, provider, key, err := validateLegacyDonationRequest(userID, input)
	if err != nil {
		return nil, err
	}
	if existing, found, err := findLegacyDonationIdempotentOrder(userID, input, key); found || err != nil {
		return existing, err
	}
	switch {
	case strings.HasPrefix(input.Provider, model.LegacyEPayPrefix):
		return createEPayDonationOrder(userID, input, amount, provider, key)
	case input.Provider == model.DonationProviderStripe:
		return createStripeDonationOrder(c, userID, input, amount, provider, key)
	case input.Provider == model.DonationProviderCrypto:
		// Crypto donations use the existing address/TxID popup and its dedicated
		// /crypto/deposit route. They are not created through /payments/orders.
		return nil, service.ErrPaymentInvalid
	default:
		return createHostedDonation(c, input, amount, provider, key)
	}
}

func donationEPayClient(method string) *epay.Client {
	if !model.IsLegacyDonationProvider(model.LegacyEPayPrefix + method) {
		return nil
	}
	addr, id, key := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey
	for _, p := range GetEpayProviders() {
		if strings.EqualFold(strings.TrimSpace(p.Id), method) {
			addr, id, key = p.PayAddress, p.PartnerId, p.Key
			break
		}
	}
	if !model.DonationCheckoutURL(addr, false) || strings.TrimSpace(id) == "" || strings.TrimSpace(key) == "" {
		return nil
	}
	client, err := epay.NewClient(&epay.Config{PartnerID: id, Key: key}, addr)
	if err != nil {
		return nil
	}
	return client
}

func createEPayDonationOrder(userID int, input service.PaymentOrderRequest, amount decimal.Decimal, provider service.PaymentProviderInfo, key string) (*model.PaymentOrder, error) {
	method := strings.TrimPrefix(input.Provider, model.LegacyEPayPrefix)
	client := donationEPayClient(method)
	if client == nil || !model.DonationCheckoutURL(client.BaseUrl.String(), false) || !(operation_setting.Price > 0) || math.IsInf(operation_setting.Price, 0) || operation_setting.Price > 1e6 {
		return nil, service.ErrPaymentUnavailable
	}
	charge := amount.Mul(decimal.NewFromFloat(operation_setting.Price)).Round(2)
	if charge.LessThanOrEqual(decimal.Zero) {
		return nil, service.ErrPaymentInvalid
	}
	tradeNo := fmt.Sprintf("DONUSR%dNO%s%d", userID, common.GetRandomString(6), time.Now().Unix())
	notifyURL, err := url.Parse(service.GetCallbackAddress() + "/api/user/epay/notify")
	if err != nil || !notifyURL.IsAbs() {
		return nil, service.ErrPaymentUnavailable
	}
	returnURL, err := url.Parse(paymentReturnPath("/"))
	if err != nil {
		return nil, service.ErrPaymentUnavailable
	}
	actionURL, params, err := client.Purchase(&epay.PurchaseArgs{
		Type: method, ServiceTradeNo: tradeNo, Name: "Model donation",
		Money: charge.StringFixed(2), Device: epay.PC, NotifyUrl: notifyURL, ReturnUrl: returnURL,
	})
	if err != nil {
		return nil, service.ErrPaymentUnavailable
	}
	order := &model.PaymentOrder{
		ID: uuid.NewString(), CreatorKey: key, UserID: userID, GuestKey: input.GuestKey, Purpose: model.PaymentPurposeDonation,
		ModelID: input.ModelID, Provider: input.Provider, Environment: provider.Environment,
		AmountUSD: amount.StringFixed(2), QuotaPerUSD: decimal.NewFromFloat(common.QuotaPerUnit).String(),
		// The EPay contract signs money but specifies no currency code.
		Network: "EPay", PayAmount: charge.StringFixed(2),
	}
	if err := model.InsertLegacyPaymentOrder(order, map[string]any{"trade_no": tradeNo, "method": method}); err != nil {
		if existing, found, lookupErr := findLegacyDonationIdempotentOrder(userID, input, key); lookupErr == nil && found {
			return existing, nil
		}
		return nil, service.ErrPaymentUnavailable
	}
	topUp := &model.TopUp{
		UserId: userID, Amount: 0, Money: charge.InexactFloat64(), TradeNo: tradeNo,
		PaymentMethod: method, PaymentProvider: model.PaymentProviderEpay,
		Purpose: model.PaymentPurposeDonation, ModelID: input.ModelID,
		CreateTime: time.Now().Unix(), Status: common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		_ = model.DB.Model(&model.PaymentOrder{}).Where("id = ?", order.ID).Update("status", "failed").Error
		return nil, service.ErrPaymentUnavailable
	}
	order.ProviderReference = tradeNo
	order.CheckoutURL = actionURL
	order.GatewayBinding = epayDonationBinding(client)
	paramsJSON, err := common.Marshal(params)
	if err != nil {
		return order, service.ErrPaymentUnavailable
	}
	order.CheckoutParamsJSON = string(paramsJSON)
	order.CheckoutParams = params
	if err := model.CompletePaymentOrderCreation(order); err != nil {
		order.Status = "creation_unknown"
		order.ReviewRequired = true
		_ = model.DB.Model(order).Updates(map[string]any{"status": order.Status, "review_required": true}).Error
		return order, service.ErrPaymentUnavailable
	}
	return order, nil
}

func createStripeDonationOrder(c *gin.Context, userID int, input service.PaymentOrderRequest, amount decimal.Decimal, provider service.PaymentProviderInfo, key string) (*model.PaymentOrder, error) {
	user := &model.User{}
	if userID > 0 {
		var err error
		user, err = model.GetUserById(userID, false)
		if err != nil || user == nil {
			return nil, service.ErrPaymentInvalid
		}
	}

	tradeNo := "don_ref_" + common.Sha1([]byte(fmt.Sprintf("%d-%d-%s", userID, time.Now().UnixNano(), uuid.NewString())))
	amountCents := amount.Mul(decimal.NewFromInt(100)).IntPart()
	client := session.Client{B: stripe.GetBackend(stripe.APIBackend), Key: setting.StripeApiSecret}
	params := &stripe.CheckoutSessionParams{
		ClientReferenceID: stripe.String(tradeNo),
		SuccessURL:        stripe.String(paymentReturnPath("/")),
		CancelURL:         stripe.String(paymentReturnPath("/")),
		Mode:              stripe.String(string(stripe.CheckoutSessionModePayment)),
		LineItems: []*stripe.CheckoutSessionLineItemParams{{
			PriceData: &stripe.CheckoutSessionLineItemPriceDataParams{
				Currency: stripe.String("usd"),
				ProductData: &stripe.CheckoutSessionLineItemPriceDataProductDataParams{
					Name: stripe.String("Model donation"),
				},
				UnitAmount: stripe.Int64(amountCents),
			},
			Quantity: stripe.Int64(1),
		}},
	}
	if user.StripeCustomer != "" && provider.Environment == "production" {
		params.Customer = stripe.String(user.StripeCustomer)
	} else if user.Email != "" {
		params.CustomerEmail = stripe.String(user.Email)
	}
	order := &model.PaymentOrder{
		ID: uuid.NewString(), CreatorKey: key, UserID: userID, GuestKey: input.GuestKey, Purpose: model.PaymentPurposeDonation,
		ModelID: input.ModelID, Provider: input.Provider, Environment: provider.Environment,
		AmountUSD: amount.StringFixed(2), QuotaPerUSD: decimal.NewFromFloat(common.QuotaPerUnit).String(),
		PayCurrency: "USD", Network: "Stripe", PayAmount: amount.StringFixed(2),
	}
	if err := model.InsertLegacyPaymentOrder(order, map[string]any{"trade_no": tradeNo}); err != nil {
		if existing, found, lookupErr := findLegacyDonationIdempotentOrder(userID, input, key); lookupErr == nil && found {
			return existing, nil
		}
		return nil, service.ErrPaymentUnavailable
	}
	params.Context = c.Request.Context()
	params.SetIdempotencyKey(key)
	sessionResult, err := client.New(params)
	if err != nil || sessionResult == nil || sessionResult.ID == "" || !model.DonationCheckoutURL(sessionResult.URL, false) || sessionResult.Livemode != (provider.Environment == "production") {
		order.Status, order.ReviewRequired = "creation_unknown", true
		_ = model.DB.Model(order).Updates(map[string]any{"status": order.Status, "review_required": true}).Error
		return order, service.ErrPaymentUnavailable
	}
	topUp := &model.TopUp{
		UserId: userID, Amount: 0, Money: amount.InexactFloat64(), TradeNo: tradeNo,
		PaymentMethod: model.PaymentMethodStripe, PaymentProvider: model.PaymentProviderStripe,
		Purpose: model.PaymentPurposeDonation, ModelID: input.ModelID,
		CreateTime: time.Now().Unix(), Status: common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		_ = model.DB.Model(&model.PaymentOrder{}).Where("id = ?", order.ID).Updates(map[string]any{"status": "creation_unknown", "review_required": true}).Error
		return order, service.ErrPaymentUnavailable
	}
	order.ProviderReference = tradeNo
	order.CheckoutURL = sessionResult.URL
	order.GatewayBinding = common.Sha256([]byte(sessionResult.ID))
	if err := model.CompletePaymentOrderCreation(order); err != nil {
		order.Status, order.ReviewRequired = "creation_unknown", true
		_ = model.DB.Model(order).Updates(map[string]any{"status": order.Status, "review_required": true}).Error
		return order, service.ErrPaymentUnavailable
	}
	return order, nil
}
