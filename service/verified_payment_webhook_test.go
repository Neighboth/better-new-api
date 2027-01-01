package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupVerifiedServiceDB(t *testing.T) *gorm.DB {
	t.Helper()
	t.Setenv("CRYPTO_SECRET", "local-payment-fixture-encryption-key-32-characters")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.PaymentOrder{}, &model.PaymentReceipt{}, &model.PaymentGatewayConfig{}, &model.ModelDonation{}, &model.Model{}, &model.User{}))
	previous, redis := model.DB, common.RedisEnabled
	model.DB, common.RedisEnabled = db, false
	t.Cleanup(func() { model.DB, common.RedisEnabled = previous, redis; _ = sqlDB.Close() })
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "payment-payer", AffCode: "payment-payer", Status: common.UserStatusEnabled, Quota: 100}).Error)
	return db
}

func seedVerifiedServiceOrder(t *testing.T, provider string) (*model.PaymentOrder, setting.PaymentGatewaySettings) {
	t.Helper()
	config := setting.DefaultPaymentGateway(provider)
	config.Enabled = true
	config.Production = setting.PaymentGatewayProfile{APIKey: "local-api-key", CallbackSecret: "local-webhook-secret-at-least-16", CallbackOrigin: "https://merchant.example", PayCurrency: "trx", OutcomeCurrency: "trx", Network: "base"}
	order := &model.PaymentOrder{ID: uuid.NewString(), CreatorKey: uuid.NewString(), UserID: 1, Purpose: model.PaymentPurposeWallet, Provider: provider, Environment: "production", AmountUSD: "10.00", QuotaPerUSD: "100", ProviderReference: "1234", PayCurrency: "trx", PayAmount: "15", PayAddress: "local-address"}
	if provider == setting.GatewayEPayVista {
		order.ProviderReference, order.PayCurrency = uuid.NewString(), "USDC"
		config.Production.PayCurrency = "USDC"
	}
	require.NoError(t, model.InsertPaymentOrder(order, config))
	require.NoError(t, model.CompletePaymentOrderCreation(order))
	return order, config
}

func nowWebhookPayload(order *model.PaymentOrder) map[string]string {
	return map[string]string{"order_id": order.ID, "payment_id": order.ProviderReference, "price_amount": order.AmountUSD, "price_currency": "usd", "pay_amount": order.PayAmount, "pay_currency": order.PayCurrency, "pay_address": order.PayAddress, "payin_extra_id": order.PayExtraID, "outcome_currency": "trx", "payment_status": "finished", "actually_paid": "15"}
}

func deliverVerifiedWebhook(t *testing.T, provider, environment, secret string, payload map[string]string) error {
	t.Helper()
	body, err := common.Marshal(payload)
	require.NoError(t, err)
	// This flat string-only fixture has no JS array/number differences. Sort
	// explicitly through the independent JSON map serializer, not the verifier.
	mac := hmac.New(sha512.New, []byte(secret))
	header := "x-nowpayments-sig"
	if provider == setting.GatewayEPayVista {
		mac, header = hmac.New(sha256.New, []byte(secret)), "X-EPV-Signature"
	}
	_, err = mac.Write(body)
	require.NoError(t, err)
	request := httptest.NewRequest("POST", "https://untrusted-host.example/api/payments/webhook/"+provider+"/"+environment, bytes.NewReader(body))
	request.Header.Set(header, hex.EncodeToString(mac.Sum(nil)))
	return HandleVerifiedPaymentWebhook(provider, environment, request)
}

func TestVerifiedPaymentSignedNOWWebhookBindsQuoteCurrencyOrderAndEnvironment(t *testing.T) {
	db := setupVerifiedServiceDB(t)
	order, config := seedVerifiedServiceOrder(t, setting.GatewayNOWPayments)
	for _, tc := range []struct{ field, value string }{{"price_amount", "10.004"}, {"price_currency", "eur"}, {"pay_amount", "16"}, {"pay_currency", "btc"}, {"pay_address", "other-address"}, {"payment_id", "5678"}, {"order_id", uuid.NewString()}, {"parent_payment_id", "9000"}, {"outcome_currency", "btc"}} {
		t.Run(tc.field, func(t *testing.T) {
			payload := nowWebhookPayload(order)
			payload[tc.field] = tc.value
			assert.Error(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
		})
	}
	assert.Error(t, deliverVerifiedWebhook(t, order.Provider, "sandbox", config.Profile().CallbackSecret, nowWebhookPayload(order)))
	assert.Error(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, "wrong-secret", nowWebhookPayload(order)))
	assert.Error(t, deliverVerifiedWebhook(t, setting.GatewayEPayVista, order.Environment, config.Profile().CallbackSecret, nowWebhookPayload(order)))
	var user model.User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota, "rejected signed bindings must not credit")
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, nowWebhookPayload(order)))
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, nowWebhookPayload(order)))
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 1100, user.Quota)
}

func TestVerifiedPaymentNOWReceiptRatioNeverRoundsUp(t *testing.T) {
	order := &model.PaymentOrder{ID: "local-order", Provider: "nowpayments", Environment: "production", AmountUSD: "10.00", PayAmount: "1", ProviderReference: "1234", PayCurrency: "trx", PayAddress: "local-address"}
	payload := nowWebhookPayload(order)
	payload["actually_paid"] = "0.99999999999996"
	body, err := common.Marshal(payload)
	require.NoError(t, err)
	var raw map[string]json.RawMessage
	require.NoError(t, common.Unmarshal(body, &raw))
	event, err := nowPaymentEvent(order, raw)
	require.NoError(t, err)
	assert.Equal(t, "9.99999999", event.ReceivedUSD)
}

func TestVerifiedPaymentEPVClosedAccountsReceivedNotNominalAndRecordsUnderpaidRelease(t *testing.T) {
	db := setupVerifiedServiceDB(t)
	order, config := seedVerifiedServiceOrder(t, setting.GatewayEPayVista)
	payload := map[string]string{"reference_id": order.ProviderReference, "amount_requested_usd": "10", "amount_in_usd": "10", "amount_received_usd": "9.80", "card_fee_absorbed_usd": "0.10", "status": "CLOSED", "network": "polygon", "token": "USDC", "blockchain_code": "polygon"}
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
	var user model.User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 1090, user.Quota, "documented tolerance must not invent missing USD")
	row, err := model.FindPaymentOrder(order.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "9.90", row.AccountedUSD)
	assert.True(t, row.ReviewRequired)
	payload["status"] = "UNDERPAID_RELEASED"
	require.NoError(t, deliverVerifiedWebhook(t, order.Provider, order.Environment, config.Profile().CallbackSecret, payload))
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 1090, user.Quota)
}
