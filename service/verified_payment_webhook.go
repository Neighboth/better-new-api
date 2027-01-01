package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/shopspring/decimal"
)

func HandleVerifiedPaymentWebhook(provider, environment string, request *http.Request) error {
	if environment != "production" && environment != "sandbox" {
		return ErrPaymentInvalid
	}
	if provider == setting.GatewayCryptoNow {
		return handleCryptoNowWebhook(environment, request)
	}
	if provider == setting.GatewayPayGate {
		return handlePayGateWebhook(environment, request)
	}
	if (provider != setting.GatewayNOWPayments && provider != setting.GatewayEPayVista) || request.Method != "POST" {
		return ErrPaymentInvalid
	}
	body, err := io.ReadAll(io.LimitReader(request.Body, (64<<10)+1))
	if err != nil || len(body) > 64<<10 {
		return ErrPaymentInvalid
	}
	var payload map[string]json.RawMessage
	if common.Unmarshal(body, &payload) != nil {
		return ErrPaymentInvalid
	}
	var order *model.PaymentOrder
	if provider == setting.GatewayNOWPayments {
		order, err = model.FindPaymentOrder(paymentScalar(payload["order_id"]), 0)
	} else {
		order, err = model.FindPaymentOrderByReference(provider, environment, paymentScalar(payload["reference_id"]))
	}
	if err != nil {
		return ErrPaymentUnavailable
	}
	if order.Provider != provider || order.Environment != environment {
		return ErrPaymentInvalid
	}
	config, err := model.PaymentOrderConfig(order)
	if err != nil {
		return err
	}
	header := "x-nowpayments-sig"
	if provider == setting.GatewayEPayVista {
		header = "X-EPV-Signature"
	}
	if err := verifyPaymentHMAC(provider, body, config.Profile().CallbackSecret, request.Header.Get(header)); err != nil {
		return err
	}
	var event model.PaymentEvent
	if provider == setting.GatewayNOWPayments {
		outcome := paymentScalar(payload["outcome_currency"])
		if outcome != config.Profile().OutcomeCurrency && (outcome != "" || paymentScalar(payload["payment_status"]) == "finished") {
			return ErrPaymentInvalid
		}
		event, err = nowPaymentEvent(order, payload)
	} else {
		event, err = epayVistaPaymentEvent(order, payload)
	}
	if err != nil {
		return err
	}
	return model.ApplyPaymentEvent(event)
}

func nowPaymentEvent(order *model.PaymentOrder, p map[string]json.RawMessage) (model.PaymentEvent, error) {
	event := model.PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: order.Environment, Reference: order.ProviderReference, ReceivedUSD: "0"}
	quote, err := providerDecimal(p["price_amount"])
	if err != nil {
		return event, err
	}
	expected, _ := decimal.NewFromString(order.AmountUSD)
	payAmount, err := providerDecimal(p["pay_amount"])
	if err != nil {
		return event, err
	}
	expectedPay, _ := decimal.NewFromString(order.PayAmount)
	if !quote.Equal(expected) || !payAmount.Equal(expectedPay) || paymentScalar(p["order_id"]) != order.ID || paymentScalar(p["payment_id"]) != order.ProviderReference || paymentScalar(p["pay_currency"]) != order.PayCurrency || paymentScalar(p["price_currency"]) != "usd" || paymentScalar(p["pay_address"]) != order.PayAddress || paymentScalar(p["payin_extra_id"]) != order.PayExtraID {
		return event, ErrPaymentInvalid
	}
	// Repeated / wrong-asset child deposits need explicit reconciliation, not
	// inherited fulfillment of the parent quote.
	if parent := paymentScalar(p["parent_payment_id"]); parent != "" && parent != "0" {
		return event, ErrPaymentInvalid
	}
	status := paymentScalar(p["payment_status"])
	event.Status = status
	switch status {
	case "waiting", "confirming", "confirmed", "sending", "partially_paid", "finished", "failed", "expired", "refunded":
	default:
		return event, ErrPaymentInvalid
	}
	if value := paymentScalar(p["actually_paid"]); value != "" {
		paid, err := providerDecimal(p["actually_paid"])
		if err != nil || !expectedPay.IsPositive() {
			return event, ErrPaymentInvalid
		}
		received, _ := expected.Mul(paid).QuoRem(expectedPay, 8)
		event.ReceivedUSD = received.String()
	}
	event.Final, event.Refund = status == "finished", status == "refunded"
	if event.Final && event.ReceivedUSD == "0" {
		return event, ErrPaymentInvalid
	}
	return event, nil
}

func epayVistaPaymentEvent(order *model.PaymentOrder, p map[string]json.RawMessage) (model.PaymentEvent, error) {
	event := model.PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: order.Environment, Reference: order.ProviderReference, ReceivedUSD: "0"}
	if paymentScalar(p["reference_id"]) != order.ProviderReference {
		return event, ErrPaymentInvalid
	}
	quote, err := providerDecimal(p["amount_requested_usd"])
	if err != nil {
		return event, err
	}
	expected, _ := decimal.NewFromString(order.AmountUSD)
	if !quote.Equal(expected) {
		return event, ErrPaymentInvalid
	}
	status := paymentScalar(p["status"])
	if status != "CLOSED" && status != "UNDERPAID" && status != "UNDERPAID_RELEASED" && status != "EXPIRED" {
		return event, ErrPaymentInvalid
	}
	if status == "CLOSED" {
		amount, err := providerDecimal(p["amount_in_usd"])
		if err != nil || !amount.Equal(expected) {
			return event, ErrPaymentInvalid
		}
	}
	received, err := providerDecimal(p["amount_received_usd"])
	if err != nil {
		return event, err
	}
	if fee := paymentScalar(p["card_fee_absorbed_usd"]); fee != "" {
		absorbed, err := providerDecimal(p["card_fee_absorbed_usd"])
		if err != nil || absorbed.GreaterThan(expected) {
			return event, ErrPaymentInvalid
		}
		received = received.Add(absorbed)
	}
	// ePayVista intentionally permits the buyer to change settlement rail.
	// Bind the stable reference and USD quote, validate the reported rail rather
	// than incorrectly requiring the rail used at creation.
	network, token := strings.ToLower(paymentScalar(p["network"])), strings.ToUpper(paymentScalar(p["token"]))
	allowed := (network == "base" && token == "USDC") || (network == "polygon" && (token == "USDC" || token == "USDT")) || (network == "ethereum" && (token == "USDC" || token == "PYUSD"))
	if order.Environment == "sandbox" {
		allowed = (network == "base" || network == "polygon" || network == "ethereum") && token == "USDC" || ((network == "base" || network == "ethereum") && token == "TUSDC")
	}
	if !allowed || !strings.EqualFold(paymentScalar(p["blockchain_code"]), network) {
		return event, ErrPaymentInvalid
	}
	// UNDERPAID_RELEASED reports that a short deposit was paid out, while the
	// order is still incomplete. Only CLOSED can advance accounted credit.
	event.Status, event.Final, event.ReceivedUSD = status, status == "CLOSED", received.String()
	return event, nil
}

func handlePayGateWebhook(environment string, request *http.Request) error {
	if environment != "production" || request.Method != "GET" || len(request.URL.RawQuery) > 8192 {
		return ErrPaymentInvalid
	}
	query, err := url.ParseQuery(request.URL.RawQuery)
	if err != nil {
		return ErrPaymentInvalid
	}
	for _, values := range query {
		if len(values) != 1 {
			return ErrPaymentInvalid
		}
	}
	order, err := model.FindPaymentOrder(query.Get("order_id"), 0)
	if err != nil {
		return ErrPaymentUnavailable
	}
	if order.Provider != setting.GatewayPayGate || order.Environment != environment {
		return ErrPaymentInvalid
	}
	config, err := model.PaymentOrderConfig(order)
	if err != nil {
		return err
	}
	if request.Header.Get("X-PayGate-Key-Id") != "v1" {
		return ErrPaymentSignature
	}
	key, err := payGatePublicKey()
	if err != nil {
		return err
	}
	if err := verifyPayGateSignature(PaymentCallbackURL(config)+"?"+request.URL.RawQuery, request.Header.Get("X-PayGate-Signature"), key); err != nil {
		return err
	}
	if query.Get("coin") != "polygon_usdc" || !strings.EqualFold(query.Get("address_in"), order.PayAddress) || !regexp.MustCompile(`^0x[0-9a-fA-F]{64}$`).MatchString(query.Get("txid_in")) {
		return ErrPaymentInvalid
	}
	value, err := model.ParsePaymentDecimal(query.Get("value_coin"))
	if err != nil || !value.IsPositive() {
		return ErrPaymentInvalid
	}
	digest := sha256.Sum256([]byte("paygate:production:" + strings.ToLower(query.Get("txid_in"))))
	event := model.PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: environment, Reference: order.ProviderReference, Status: "confirmed", ReceivedUSD: value.String(), ReceiptID: hex.EncodeToString(digest[:]), Final: true}
	return model.ApplyPaymentEvent(event)
}
