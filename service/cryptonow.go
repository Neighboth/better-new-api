package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// cryptnow.io v2: recursively sorted JSON, JSON.stringify, HMAC-SHA256.
// The same project private key authenticates requests, responses and webhooks.
func cryptoNowSignature(body []byte, secret string) (string, error) {
	if secret == "" {
		return "", ErrPaymentSignature
	}
	canonical, err := canonicalNOWJSON(body, 0)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(canonical)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func verifyCryptoNowSignature(body []byte, secret, signature string) error {
	expected, err := cryptoNowSignature(body, secret)
	if err != nil || len(signature) != 64 || !hmac.Equal([]byte(expected), []byte(signature)) {
		return ErrPaymentSignature
	}
	return nil
}

func createCryptoNowInvoice(ctx context.Context, config setting.PaymentGatewaySettings, order *model.PaymentOrder) error {
	p := config.Profile()
	payload := map[string]any{"amount": order.AmountUSD, "currency": "USD", "order_id": order.ID,
		"return_url":  strings.TrimRight(p.CallbackOrigin, "/") + "/console/topup",
		"success_url": strings.TrimRight(p.CallbackOrigin, "/") + "/console/topup"}
	if p.PayCurrency != "" {
		payload["allowed_assets"] = []map[string]string{{"token": p.PayCurrency, "network": p.Network}}
	}
	var result map[string]json.RawMessage
	if err := paymentAPI(ctx, config, http.MethodPost, "/invoice/create", payload, &result); err != nil {
		return err
	}
	id := paymentScalar(result["invoice_id"])
	parsedID, err := uuid.Parse(id)
	if err != nil || parsedID.String() != id {
		return ErrPaymentInvalid
	}
	amount, err := providerDecimal(result["amount"])
	expected, _ := decimal.NewFromString(order.AmountUSD)
	u, urlErr := url.Parse(paymentScalar(result["url"]))
	if err != nil || !amount.Equal(expected) || paymentScalar(result["currency"]) != "USD" || paymentScalar(result["order_id"]) != order.ID || paymentScalar(result["status"]) != "created" ||
		urlErr != nil || u.Scheme != "https" || u.Host != "cryptnow.io" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/payment/"+id {
		return ErrPaymentInvalid
	}
	order.ProviderReference, order.CheckoutURL = id, u.String()
	// The hosted invoice selects the asset. Its USD final_amount is not a coin amount.
	order.PayCurrency, order.Network, order.PayAmount = "USD", "", order.AmountUSD
	return nil
}

func handleCryptoNowWebhook(environment string, request *http.Request) error {
	if environment != "production" || request.Method != http.MethodPost {
		return ErrPaymentInvalid
	}
	body, err := io.ReadAll(io.LimitReader(request.Body, (64<<10)+1))
	if err != nil || len(body) > 64<<10 {
		return ErrPaymentInvalid
	}
	var envelope struct {
		Event string                     `json:"event"`
		Data  map[string]json.RawMessage `json:"data"`
	}
	if common.Unmarshal(body, &envelope) != nil {
		return ErrPaymentInvalid
	}
	p := envelope.Data
	order, err := model.FindPaymentOrder(paymentScalar(p["order_id"]), 0)
	if err != nil {
		return ErrPaymentUnavailable
	}
	if order.Provider != setting.GatewayCryptoNow || order.Environment != environment || order.ProviderReference != paymentScalar(p["invoice_id"]) {
		return ErrPaymentInvalid
	}
	config, err := model.PaymentOrderConfig(order)
	if err != nil {
		return err
	}
	// Sign only the documented root fields, rejecting extra unauthenticated roots.
	var roots map[string]json.RawMessage
	if common.Unmarshal(body, &roots) != nil || len(roots) != 2 {
		return ErrPaymentInvalid
	}
	if err := verifyCryptoNowSignature(body, config.Profile().CallbackSecret, request.Header.Get("X-Signature")); err != nil {
		return err
	}
	amount, err := providerDecimal(p["amount"])
	expected, _ := decimal.NewFromString(order.AmountUSD)
	if err != nil || !amount.Equal(expected) || paymentScalar(p["currency"]) != "USD" {
		return ErrPaymentInvalid
	}
	event := model.PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: environment, Reference: order.ProviderReference, ReceivedUSD: "0"}
	switch envelope.Event {
	case "invoice.created":
		if paymentScalar(p["status"]) != "created" {
			return ErrPaymentInvalid
		}
		event.Status = "pending"
	case "invoice.expired":
		if paymentScalar(p["status"]) != "expired" {
			return ErrPaymentInvalid
		}
		event.Status = "expired"
	case "invoice.paid_manually", "invoice.paid":
		status := strings.TrimPrefix(envelope.Event, "invoice.")
		if paymentScalar(p["status"]) != status || paymentScalar(p["txid"]) == "" || paymentScalar(p["network"]) == "" || paymentScalar(p["token"]) == "" || paymentScalar(p["recipient_wallet"]) == "" {
			return ErrPaymentInvalid
		}
		profile := config.Profile()
		if profile.PayCurrency != "" && (paymentScalar(p["token"]) != profile.PayCurrency || paymentScalar(p["network"]) != profile.Network) {
			return ErrPaymentInvalid
		}
		digest := sha256.Sum256([]byte("cryptnow:production:" + paymentScalar(p["network"]) + ":" + paymentScalar(p["txid"])))
		event.ReceiptID, event.Status = hex.EncodeToString(digest[:]), "paid"
		event.Final, event.ReceivedUSD = true, order.AmountUSD
	default:
		return ErrPaymentInvalid
	}
	return model.ApplyPaymentEvent(event)
}
