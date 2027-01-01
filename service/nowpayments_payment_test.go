package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// NOWPayments requires the per-payment memo/tag for XRP and other memo currencies.
// In particular, a valid explicit zero tag must survive creation and callback binding.
func TestNOWPaymentsCreationPreservesZeroDestinationTag(t *testing.T) {
	config := setting.DefaultPaymentGateway(setting.GatewayNOWPayments)
	config.Production = setting.PaymentGatewayProfile{APIKey: "local-api-key", PayCurrency: "xrp", CallbackOrigin: "https://merchant.example"}
	order := &model.PaymentOrder{ID: "local-order", AmountUSD: "10.00", Purpose: model.PaymentPurposeWallet, Provider: config.Provider, Environment: "production", PayCurrency: "xrp"}
	mockVerifiedPaymentHTTP(t, func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "https://api.nowpayments.io/v1/payment", r.URL.String())
		assert.Equal(t, "local-api-key", r.Header.Get("x-api-key"))
		var body map[string]json.RawMessage
		require.NoError(t, common.DecodeJson(r.Body, &body))
		assert.Equal(t, "10.00", string(body["price_amount"]))
		assert.Equal(t, `"usd"`, string(body["price_currency"]))
		assert.Equal(t, `"xrp"`, string(body["pay_currency"]))
		assert.Equal(t, `"local-order"`, string(body["order_id"]))
		assert.Equal(t, `"https://merchant.example/api/payments/webhook/nowpayments/production"`, string(body["ipn_callback_url"]))
		assert.Equal(t, "true", string(body["is_fixed_rate"]))
		assert.Equal(t, "false", string(body["is_fee_paid_by_user"]))
		_, hasCase := body["case"]
		assert.False(t, hasCase, "the sandbox simulation parameter cannot leak into production")
		response := `{"payment_id":1234,"pay_address":"rLocalDestinationAddress","price_amount":10,"price_currency":"usd","order_id":"local-order","pay_currency":"xrp","pay_amount":20,"payin_extra_id":0,"network":"xrp"}`
		return &http.Response{StatusCode: http.StatusCreated, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	require.NoError(t, createProviderPayment(context.Background(), config, order, ""))
	assert.Equal(t, "0", order.PayExtraID)
	payload := map[string]string{
		"order_id": order.ID, "payment_id": order.ProviderReference, "price_amount": "10",
		"price_currency": "usd", "pay_amount": "20", "pay_currency": "xrp",
		"pay_address": order.PayAddress, "payin_extra_id": "0", "actually_paid": "20", "payment_status": "finished",
	}
	body, err := common.Marshal(payload)
	require.NoError(t, err)
	var raw map[string]json.RawMessage
	require.NoError(t, common.Unmarshal(body, &raw))
	event, err := nowPaymentEvent(order, raw)
	require.NoError(t, err)
	assert.True(t, event.Final)
	assert.Equal(t, "10", event.ReceivedUSD)
	delete(raw, "payin_extra_id")
	_, err = nowPaymentEvent(order, raw)
	assert.ErrorIs(t, err, ErrPaymentInvalid, "a callback without the bound tag cannot fulfill a memo payment")
}

func TestNOWPaymentsBlockchainConfirmationDoesNotCreditBeforeFinished(t *testing.T) {
	db := setupVerifiedServiceDB(t)
	order, config := seedVerifiedServiceOrder(t, setting.GatewayNOWPayments)
	payload := nowWebhookPayload(order)
	for _, status := range []string{"waiting", "partially_paid", "confirming", "confirmed", "sending"} {
		payload["payment_status"] = status
		payload["actually_paid"] = "15"
		if status == "waiting" {
			payload["actually_paid"] = "0"
		} else if status == "partially_paid" {
			payload["actually_paid"] = "7.5"
		}
		require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
		var user model.User
		require.NoError(t, db.First(&user, 1).Error)
		assert.Equal(t, 100, user.Quota, "%s has not completed the transfer to the merchant", status)
	}
	payload["payment_status"] = "finished"
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
	var user model.User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 1100, user.Quota)
}
