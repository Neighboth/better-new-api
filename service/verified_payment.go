package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

var ErrPaymentUnavailable = errors.New("payment provider unavailable")
var ErrPaymentInvalid = errors.New("invalid payment request")
var ErrPaymentSignature = errors.New("invalid payment signature")
var paymentSlots = make(chan struct{}, 8)
var verifiedPaymentHTTP = newVerifiedPaymentHTTPClient()
var providerNumberPattern = regexp.MustCompile(`^[0-9]{1,13}(\.[0-9]{1,24})?([eE][+-]?[0-9]{1,2})?$`)

func newVerifiedPaymentHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	protected := &protectedFetchDialer{resolver: net.DefaultResolver, dialContext: dialer.DialContext,
		getProtection: func() (*common.SSRFProtection, bool, error) {
			return &common.SSRFProtection{AllowedPorts: []int{443}, ApplyIPFilterForDomain: true}, true, nil
		}}
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
		DialContext: protected.DialContext, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 12 * time.Second,
		MaxIdleConns: 8, MaxIdleConnsPerHost: 4, IdleConnTimeout: 60 * time.Second,
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func paymentAPI(ctx context.Context, config setting.PaymentGatewaySettings, method, path string, payload any, output any) error {
	select {
	case paymentSlots <- struct{}{}:
		defer func() { <-paymentSlots }()
	default:
		return ErrPaymentUnavailable
	}
	var body []byte
	var err error
	if payload != nil {
		body, err = common.Marshal(payload)
		if err != nil {
			return err
		}
	}
	profile := config.Profile()
	request, err := http.NewRequestWithContext(ctx, method, setting.PaymentGatewayBase(config.Provider, config.Environment(), profile)+path, bytes.NewReader(body))
	if err != nil {
		return ErrPaymentUnavailable
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "new-api-payments/1.0")
	if config.Provider == setting.GatewayCryptoNow {
		signature, signErr := cryptoNowSignature(body, profile.CallbackSecret)
		if signErr != nil {
			return signErr
		}
		request.Header.Set("X-Public-Key", profile.APIKey)
		request.Header.Set("X-Signature", signature)
	}
	if config.Provider == setting.GatewayNOWPayments {
		request.Header.Set("x-api-key", profile.APIKey)
	}
	if config.Provider == setting.GatewayEPayVista {
		request.Header.Set("API-Key", profile.APIKey)
		if p, ok := payload.(map[string]interface{}); ok && p["customerID"] != nil {
			request.Header.Set("Idempotency-Key", p["customerID"].(string))
		}
	}
	response, err := DoProviderRequest(verifiedPaymentHTTP, request)
	if err != nil {
		return ErrPaymentUnavailable
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (512<<10)+1))
	if err != nil || len(data) > 512<<10 || response.StatusCode < 200 || response.StatusCode > 299 {
		return ErrPaymentUnavailable
	}
	if config.Provider == setting.GatewayCryptoNow {
		var envelope struct {
			Success   bool            `json:"success"`
			Data      json.RawMessage `json:"data"`
			Signature string          `json:"signature"`
		}
		if common.Unmarshal(data, &envelope) != nil || !envelope.Success {
			return ErrPaymentUnavailable
		}
		signed, marshalErr := common.Marshal(map[string]any{"success": envelope.Success, "data": envelope.Data})
		if marshalErr != nil || verifyCryptoNowSignature(signed, profile.CallbackSecret, envelope.Signature) != nil {
			return ErrPaymentSignature
		}
		data = envelope.Data
	}
	if err := common.Unmarshal(data, output); err != nil {
		return ErrPaymentUnavailable
	}
	return nil
}

func paymentScalar(value json.RawMessage) string {
	if len(value) == 0 || string(value) == "null" {
		return ""
	}
	return common.JsonRawMessageToString(value)
}

func providerDecimal(value json.RawMessage) (decimal.Decimal, error) {
	text := paymentScalar(value)
	if !providerNumberPattern.MatchString(text) {
		return decimal.Zero, ErrPaymentInvalid
	}
	n, err := decimal.NewFromString(text)
	if err != nil || n.IsNegative() || n.GreaterThan(decimal.NewFromInt(1000000000000)) {
		return decimal.Zero, ErrPaymentInvalid
	}
	return n, nil
}

type PaymentProviderInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Environment string `json:"environment"`
	Currency    string `json:"currency"`
	PayCurrency string `json:"pay_currency"`
	Network     string `json:"network"`
	MinimumUSD  string `json:"minimum_usd"`
	MaximumUSD  string `json:"maximum_usd"`
	Available   bool   `json:"available"`
	CheckoutURL string `json:"checkout_url,omitempty"`
}

// PaymentMinimumUSD applies site and method floors to both the catalog and
// order creation, including providers with their own dynamically quoted floor.
func PaymentMinimumUSD(slug string, configured decimal.Decimal) decimal.Decimal {
	minimum := decimal.Max(configured, decimal.NewFromInt(int64(operation_setting.MinTopUp)), decimal.New(1, -2))
	for _, method := range operation_setting.PayMethods {
		if !strings.EqualFold(strings.TrimSpace(method["type"]), slug) {
			continue
		}
		if value, err := model.ParsePaymentDecimal(strings.TrimSpace(method["min_topup"])); err == nil {
			minimum = decimal.Max(minimum, value)
		}
	}
	return minimum.RoundCeil(2)
}

func PaymentProviderQuote(ctx context.Context, config setting.PaymentGatewaySettings) (PaymentProviderInfo, error) {
	info := PaymentProviderInfo{ID: config.Provider, Name: setting.PaymentGatewayNames[config.Provider], Environment: config.Environment(), Currency: "USD", PayCurrency: config.Profile().PayCurrency, Network: config.Profile().Network, MinimumUSD: config.MinimumUSD, MaximumUSD: config.MaximumUSD}
	if !operation_setting.IsPaymentComplianceConfirmed() || !config.Enabled || config.Validate() != nil {
		return info, ErrPaymentUnavailable
	}
	floor, err := setting.ParsePaymentUSD(config.MinimumUSD)
	if err != nil {
		return info, err
	}
	profile := config.Profile()
	switch config.Provider {
	case setting.GatewayPayGate:
		var result struct {
			Providers []struct {
				ID, Status      string
				MinimumCurrency string          `json:"minimum_currency"`
				Minimum         json.RawMessage `json:"minimum_amount"`
			} `json:"providers"`
		}
		if err := paymentAPI(ctx, config, "GET", "/control/provider-status/", nil, &result); err != nil {
			return info, err
		}
		found := false
		for _, p := range result.Providers {
			if p.ID != profile.PayGateProvider || p.Status != "active" || p.MinimumCurrency != "USD" {
				continue
			}
			minimum, err := providerDecimal(p.Minimum)
			if err != nil {
				return info, err
			}
			floor, found = decimal.Max(floor, minimum), true
		}
		if !found {
			return info, ErrPaymentUnavailable
		}
	case setting.GatewayEPayVista:
		// The hosted checkout supports buyer-selected rails. An omitted initial
		// rail uses the provider's documented Base/USDC defaults.
		network, currency := profile.Network, profile.PayCurrency
		if network == "" {
			network = "base"
		}
		if currency == "" {
			currency = "USDC"
		}
		var result struct {
			Rails []struct {
				Chain, Currency string
				Minimum         json.RawMessage `json:"minOrderUsd"`
			} `json:"rails"`
		}
		if err := paymentAPI(ctx, config, "GET", "/api/rails", nil, &result); err != nil {
			return info, err
		}
		found := false
		for _, rail := range result.Rails {
			if !strings.EqualFold(rail.Chain, network) || !strings.EqualFold(rail.Currency, currency) {
				continue
			}
			minimum, err := providerDecimal(rail.Minimum)
			if err != nil {
				return info, err
			}
			floor, found = decimal.Max(floor, minimum), true
		}
		if !found {
			return info, ErrPaymentUnavailable
		}
	case setting.GatewayNOWPayments:
		for _, path := range []string{"/currencies", "/merchant/coins"} {
			var result struct {
				Currencies []string `json:"currencies"`
			}
			if err := paymentAPI(ctx, config, "GET", path, nil, &result); err != nil {
				return info, err
			}
			if !slices.Contains(result.Currencies, profile.PayCurrency) {
				return info, ErrPaymentUnavailable
			}
		}
		params := url.Values{"currency_from": {profile.PayCurrency}, "currency_to": {profile.OutcomeCurrency}, "fiat_equivalent": {"usd"}, "is_fixed_rate": {"true"}, "is_fee_paid_by_user": {"false"}}
		var result struct {
			Minimum json.RawMessage `json:"fiat_equivalent"`
		}
		if err := paymentAPI(ctx, config, "GET", "/min-amount?"+params.Encode(), nil, &result); err != nil {
			return info, err
		}
		minimum, err := providerDecimal(result.Minimum)
		if err != nil || !minimum.IsPositive() {
			return info, ErrPaymentUnavailable
		}
		floor = decimal.Max(floor, minimum)
	case setting.GatewayCryptoNow:
		floor = decimal.Max(floor, decimal.New(1, -1))
	default:
		return info, ErrPaymentUnavailable
	}
	floor = PaymentMinimumUSD(config.Provider, floor)
	info.MinimumUSD = floor.StringFixed(2)
	maximum, _ := setting.ParsePaymentUSD(info.MaximumUSD)
	if floor.GreaterThan(maximum) {
		return info, ErrPaymentUnavailable
	}
	info.Available = true
	return info, nil
}

func ListPaymentProviders(ctx context.Context) ([]PaymentProviderInfo, error) {
	result := []PaymentProviderInfo{}
	for _, provider := range []string{setting.GatewayPayGate, setting.GatewayNOWPayments, setting.GatewayEPayVista, setting.GatewayCryptoNow} {
		config, err := model.GetPaymentGatewaySettings(provider)
		if err != nil {
			return nil, ErrPaymentUnavailable
		}
		if !config.Enabled {
			continue
		}
		info, err := PaymentProviderQuote(ctx, config)
		if err != nil {
			info.Available = false
		}
		result = append(result, info)
	}
	return result, nil
}

type PaymentOrderRequest struct {
	Provider  string `json:"provider"`
	Purpose   string `json:"purpose"`
	ModelID   int    `json:"model_id"`
	AmountUSD string `json:"amount_usd"`
	RequestID string `json:"request_id"`
}

func CreateVerifiedPayment(ctx context.Context, userID int, input PaymentOrderRequest) (*model.PaymentOrder, error) {
	requestID, err := uuid.Parse(input.RequestID)
	if err != nil || userID <= 0 {
		return nil, ErrPaymentInvalid
	}
	amount, err := setting.ParsePaymentUSD(input.AmountUSD)
	if err != nil {
		return nil, ErrPaymentInvalid
	}
	if input.Purpose != model.PaymentPurposeWallet && input.Purpose != model.PaymentPurposeDonation {
		return nil, ErrPaymentInvalid
	}
	if input.Purpose == model.PaymentPurposeDonation {
		if err := model.ValidateDonationModel(input.ModelID, input.Provider); err != nil {
			return nil, ErrPaymentInvalid
		}
	} else if input.ModelID != 0 {
		return nil, ErrPaymentInvalid
	}
	digest := sha256.Sum256([]byte(strconv.Itoa(userID) + ":" + requestID.String()))
	creatorKey := hex.EncodeToString(digest[:])
	var existing model.PaymentOrder
	lookup := model.DB.Where("creator_key = ?", creatorKey).First(&existing)
	if lookup.Error == nil {
		if existing.UserID != userID || existing.Purpose != input.Purpose || existing.ModelID != input.ModelID || existing.Provider != input.Provider || existing.AmountUSD != amount.StringFixed(2) {
			return nil, ErrPaymentInvalid
		}
		return &existing, nil
	}
	if !errors.Is(lookup.Error, gorm.ErrRecordNotFound) {
		return nil, ErrPaymentUnavailable
	}
	config, err := model.GetPaymentGatewaySettings(input.Provider)
	if err != nil {
		return nil, ErrPaymentUnavailable
	}
	info, err := PaymentProviderQuote(ctx, config)
	if err != nil {
		return nil, err
	}
	minimum, _ := setting.ParsePaymentUSD(info.MinimumUSD)
	maximum, _ := setting.ParsePaymentUSD(info.MaximumUSD)
	if amount.LessThan(minimum) || amount.GreaterThan(maximum) {
		return nil, ErrPaymentInvalid
	}
	user, err := model.GetUserById(userID, false)
	if err != nil || user.Status != common.UserStatusEnabled {
		return nil, ErrPaymentInvalid
	}
	rate := decimal.NewFromFloat(common.QuotaPerUnit)
	if !rate.IsPositive() {
		return nil, ErrPaymentUnavailable
	}
	if input.Purpose == model.PaymentPurposeWallet {
		quota, err := common.QuotaFromDecimalStrict(amount.Mul(rate))
		if err != nil {
			return nil, err
		}
		if err := model.ValidateTopUpQuotaCapacity(userID, quota); err != nil {
			return nil, err
		}
	}
	order := &model.PaymentOrder{ID: uuid.NewString(), CreatorKey: creatorKey, UserID: userID, Purpose: input.Purpose, ModelID: input.ModelID, Provider: input.Provider, Environment: config.Environment(), AmountUSD: amount.StringFixed(2), QuotaPerUSD: rate.String(), PayCurrency: config.Profile().PayCurrency, Network: config.Profile().Network}
	if err := model.InsertPaymentOrder(order, config); err != nil {
		// The unique creator key is the cross-process claim. A competing request
		// may already be creating the invoice; return that durable order instead
		// of presenting a definite failure that could invite a new payment.
		existing, lookupErr := FindVerifiedPaymentByRequest(userID, input.RequestID)
		if lookupErr == nil {
			if existing.Purpose != input.Purpose || existing.ModelID != input.ModelID || existing.Provider != input.Provider || existing.AmountUSD != amount.StringFixed(2) {
				return nil, ErrPaymentInvalid
			}
			return existing, nil
		}
		return nil, ErrPaymentUnavailable
	}
	// No automatic create retry: timeouts may already have minted an invoice.
	if err := createProviderPayment(ctx, config, order, user.Email); err != nil {
		_ = model.DB.Model(&model.PaymentOrder{}).Where("id = ? AND status = ?", order.ID, "creating").Updates(map[string]interface{}{"status": "creation_unknown", "review_required": true}).Error
		order.Status, order.ReviewRequired = "creation_unknown", true
		return order, ErrPaymentUnavailable
	}
	if err := model.CompletePaymentOrderCreation(order); err != nil {
		// Do not send payable instructions before durable callback binding exists.
		order.CheckoutURL, order.PayAddress, order.PayExtraID, order.PayAmount = "", "", "", ""
		order.Status, order.ReviewRequired = "creation_unknown", true
		return order, err
	}
	return order, nil
}

func FindVerifiedPaymentByRequest(userID int, requestID string) (*model.PaymentOrder, error) {
	parsed, err := uuid.Parse(requestID)
	if err != nil || userID <= 0 {
		return nil, ErrPaymentInvalid
	}
	digest := sha256.Sum256([]byte(strconv.Itoa(userID) + ":" + parsed.String()))
	var order model.PaymentOrder
	err = model.DB.Where("creator_key = ? AND user_id = ?", hex.EncodeToString(digest[:]), userID).First(&order).Error
	return &order, err
}

func PaymentCallbackURL(config setting.PaymentGatewaySettings) string {
	return strings.TrimRight(config.Profile().CallbackOrigin, "/") + "/api/payments/webhook/" + config.Provider + "/" + config.Environment()
}

func createProviderPayment(ctx context.Context, config setting.PaymentGatewaySettings, order *model.PaymentOrder, email string) error {
	p := config.Profile()
	switch config.Provider {
	case setting.GatewayCryptoNow:
		return createCryptoNowInvoice(ctx, config, order)
	case setting.GatewayPayGate:
		callback := PaymentCallbackURL(config) + "?order_id=" + order.ID
		params := url.Values{"address": {p.PayoutAddress}, "callback": {callback}}
		var result struct {
			Address      string `json:"address_in"`
			PlainAddress string `json:"polygon_address_in"`
			Callback     string `json:"callback_url"`
		}
		if err := paymentAPI(ctx, config, "GET", "/control/wallet.php?"+params.Encode(), nil, &result); err != nil {
			return err
		}
		if len(result.Address) < 16 || result.Callback != callback || !regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`).MatchString(result.PlainAddress) {
			return ErrPaymentUnavailable
		}
		// PayGate returns address_in already URL-encoded. Decode that transport
		// encoding once before url.Values adds the checkout query encoding.
		address, err := url.QueryUnescape(result.Address)
		if err != nil {
			return ErrPaymentUnavailable
		}
		checkout := url.Values{"address": {address}, "amount": {order.AmountUSD}, "provider": {p.PayGateProvider}, "email": {email}, "currency": {"USD"}}
		order.ProviderReference, order.PayAddress, order.PayAmount = order.ID, result.PlainAddress, order.AmountUSD
		order.CheckoutURL = strings.TrimRight(p.CheckoutOrigin, "/") + "/process-payment.php?" + checkout.Encode()
	case setting.GatewayEPayVista:
		payload := map[string]interface{}{"customerID": order.ID, "amountInUSD": order.AmountUSD, "customerEmail": email, "returnUrl": strings.TrimRight(p.CallbackOrigin, "/") + "/console/topup", "cancelUrl": strings.TrimRight(p.CallbackOrigin, "/") + "/console/topup"}
		if p.Network != "" {
			payload["blockchainCode"] = p.Network
		}
		if p.PayCurrency != "" {
			payload["currencyCode"] = p.PayCurrency
		}
		var result struct {
			URL       string `json:"url"`
			Reference string `json:"reference_id"`
		}
		if err := paymentAPI(ctx, config, "POST", "/api/v1/payment", payload, &result); err != nil {
			return err
		}
		id, err := uuid.Parse(result.Reference)
		if err != nil || id.Version() != 4 {
			return ErrPaymentUnavailable
		}
		u, err := url.Parse(result.URL)
		if err != nil || u.Scheme != "https" || u.Host != "pay.epayvista.com" || u.User != nil || u.Fragment != "" {
			return ErrPaymentUnavailable
		}
		if config.Sandbox != strings.HasPrefix(u.Path, "/sandbox/") {
			return ErrPaymentUnavailable
		}
		if !strings.Contains(result.URL, result.Reference) {
			return ErrPaymentUnavailable
		}
		order.ProviderReference, order.CheckoutURL, order.PayAmount = result.Reference, result.URL, order.AmountUSD
	case setting.GatewayNOWPayments:
		payload := map[string]interface{}{"price_amount": json.Number(order.AmountUSD), "price_currency": "usd", "pay_currency": p.PayCurrency, "order_id": order.ID, "order_description": order.Purpose, "ipn_callback_url": PaymentCallbackURL(config), "is_fixed_rate": true, "is_fee_paid_by_user": false}
		if config.Sandbox {
			payload["case"] = p.TestCase
		}
		var result map[string]json.RawMessage
		if err := paymentAPI(ctx, config, "POST", "/payment", payload, &result); err != nil {
			return err
		}
		quote, err := providerDecimal(result["price_amount"])
		expected, parseErr := setting.ParsePaymentUSD(order.AmountUSD)
		if err != nil || parseErr != nil || !quote.Equal(expected) || paymentScalar(result["price_currency"]) != "usd" || paymentScalar(result["order_id"]) != order.ID || paymentScalar(result["pay_currency"]) != p.PayCurrency {
			return ErrPaymentUnavailable
		}
		amount, err := providerDecimal(result["pay_amount"])
		if err != nil || !amount.IsPositive() {
			return ErrPaymentUnavailable
		}
		order.ProviderReference, order.PayAddress = paymentScalar(result["payment_id"]), paymentScalar(result["pay_address"])
		if !regexp.MustCompile(`^[0-9]{1,30}$`).MatchString(order.ProviderReference) || len(order.PayAddress) < 8 || len(order.PayAddress) > 256 {
			return ErrPaymentUnavailable
		}
		order.PayAmount, order.PayExtraID, order.Network = amount.String(), paymentScalar(result["payin_extra_id"]), paymentScalar(result["network"])
	default:
		return ErrPaymentUnavailable
	}
	return nil
}
