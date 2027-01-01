package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCryptoNowSignaturePreservesArraysAndSortsNestedObjects(t *testing.T) {
	body := []byte(`{"z":null,"allowed_assets":[{"token":"USDC","network":"base"},{"token":"USDT","network":"bsc"}],"nested":{"b":[3,{"z":2,"a":1}],"a":[]}}`)
	canonical := `{"allowed_assets":[{"network":"base","token":"USDC"},{"network":"bsc","token":"USDT"}],"nested":{"a":[],"b":[3,{"a":1,"z":2}]},"z":null}`
	mac := hmac.New(sha256.New, []byte("fixture-project-private-key"))
	_, err := mac.Write([]byte(canonical))
	require.NoError(t, err)
	expected := hex.EncodeToString(mac.Sum(nil))
	signature, err := cryptoNowSignature(body, "fixture-project-private-key")
	require.NoError(t, err)
	assert.Equal(t, expected, signature)
	assert.NoError(t, verifyCryptoNowSignature(body, "fixture-project-private-key", expected))
	changed := bytes.Replace(body, []byte(`"network":"base"`), []byte(`"network":"solana"`), 1)
	assert.ErrorIs(t, verifyCryptoNowSignature(changed, "fixture-project-private-key", expected), ErrPaymentSignature)
}

func TestCryptoNowInvoiceAndSignedWebhookCreditExactlyOnce(t *testing.T) {
	db := setupVerifiedServiceDB(t)
	config := setting.DefaultPaymentGateway(setting.GatewayCryptoNow)
	config.Enabled = true
	config.Production = setting.PaymentGatewayProfile{APIKey: "fixture-project-public", CallbackSecret: "fixture-project-private-key", CallbackOrigin: "https://merchant.example", PayCurrency: "USDC", Network: "base"}
	require.NoError(t, config.Validate())
	sign := func(data []byte) string {
		mac := hmac.New(sha256.New, []byte(config.Production.CallbackSecret))
		_, err := mac.Write(data)
		require.NoError(t, err)
		return hex.EncodeToString(mac.Sum(nil))
	}
	invoiceID := uuid.NewString()
	order := &model.PaymentOrder{ID: uuid.NewString(), CreatorKey: uuid.NewString(), UserID: 1, Purpose: model.PaymentPurposeWallet, Provider: config.Provider, Environment: "production", AmountUSD: "10.00", QuotaPerUSD: "100"}
	mockVerifiedPaymentHTTP(t, func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://cryptnow.io/api/v2/invoice/create", r.URL.String())
		assert.Equal(t, config.Production.APIKey, r.Header.Get("X-Public-Key"))
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		assert.Equal(t, sign(body), r.Header.Get("X-Signature"))
		var input map[string]any
		require.NoError(t, common.Unmarshal(body, &input))
		assert.Equal(t, "10.00", input["amount"])
		assert.Equal(t, []any{map[string]any{"network": "base", "token": "USDC"}}, input["allowed_assets"])
		data := map[string]any{"invoice_id": invoiceID, "order_id": order.ID, "amount": "10.00", "final_amount": "10.000001", "currency": "USD", "status": "created", "url": "https://cryptnow.io/payment/" + invoiceID}
		signed, err := common.Marshal(map[string]any{"data": data, "success": true})
		require.NoError(t, err)
		envelope, err := common.Marshal(map[string]any{"data": data, "success": true, "signature": sign(signed)})
		require.NoError(t, err)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(envelope))}, nil
	})
	require.NoError(t, createCryptoNowInvoice(context.Background(), config, order))
	assert.Equal(t, invoiceID, order.ProviderReference)
	assert.Equal(t, "USD", order.PayCurrency)
	require.NoError(t, model.InsertPaymentOrder(order, config))
	require.NoError(t, model.CompletePaymentOrderCreation(order))
	data := map[string]any{"invoice_id": invoiceID, "order_id": order.ID, "status": "paid", "amount": "10.00", "final_amount": "10.000001", "currency": "USD", "token": "USDC", "network": "base", "recipient_wallet": "fixture-wallet", "txid": "fixture-transaction"}
	deliver := func(signatureOK bool) error {
		body, err := common.Marshal(map[string]any{"data": data, "event": "invoice.paid"})
		require.NoError(t, err)
		request := httptest.NewRequest("POST", "https://merchant.example/callback", bytes.NewReader(body))
		signature := sign(body)
		if !signatureOK {
			signature = strings.Repeat("0", 64)
		}
		request.Header.Set("X-Signature", signature)
		return HandleVerifiedPaymentWebhook(config.Provider, "production", request)
	}
	require.ErrorIs(t, deliver(false), ErrPaymentSignature)
	data["amount"] = "9.00"
	require.Error(t, deliver(true))
	data["amount"] = "10.00"
	require.NoError(t, deliver(true))
	require.NoError(t, deliver(true))
	var user model.User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 1100, user.Quota)
	var receipts int64
	require.NoError(t, db.Model(&model.PaymentReceipt{}).Count(&receipts).Error)
	assert.EqualValues(t, 1, receipts)
	config.Sandbox = true
	assert.Error(t, config.Validate())
}
