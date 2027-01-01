package service

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type verifiedPaymentTransport func(*http.Request) (*http.Response, error)

func (f verifiedPaymentTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestVerifiedPaymentConcurrentCreationReturnsOneDurableOrder(t *testing.T) {
	setupVerifiedServiceDB(t)
	compliance := operation_setting.GetPaymentSetting()
	previous := *compliance
	compliance.ComplianceConfirmed, compliance.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() { *compliance = previous })
	config := setting.DefaultPaymentGateway(setting.GatewayEPayVista)
	config.Enabled = true
	config.Production = setting.PaymentGatewayProfile{APIKey: "local-api", CallbackSecret: "local-callback-secret", CallbackOrigin: "https://merchant.example", PayCurrency: "USDC", Network: "base"}
	require.NoError(t, model.SavePaymentGatewaySettings(config))
	var quotes, creates atomic.Int32
	ready := make(chan struct{})
	mockVerifiedPaymentHTTP(t, func(r *http.Request) (*http.Response, error) {
		body := `{"rails":[{"chain":"base","currency":"USDC","minOrderUsd":"10"}]}`
		if r.Method == "GET" {
			if quotes.Add(1) == 2 {
				close(ready)
			}
			<-ready
		} else {
			creates.Add(1)
			body = `{"url":"https://pay.epayvista.com/pay/11111111-2222-4333-8444-555555555555","reference_id":"11111111-2222-4333-8444-555555555555"}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	input := PaymentOrderRequest{Provider: config.Provider, Purpose: model.PaymentPurposeWallet, AmountUSD: "10.00", RequestID: uuid.NewString()}
	type result struct {
		order *model.PaymentOrder
		err   error
	}
	results := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() {
			order, err := CreateVerifiedPayment(context.Background(), 1, input)
			results <- result{order, err}
		}()
	}
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotNil(t, first.order)
	require.NotNil(t, second.order)
	assert.Equal(t, first.order.ID, second.order.ID)
	assert.EqualValues(t, 1, creates.Load())
	recovered, err := FindVerifiedPaymentByRequest(1, input.RequestID)
	require.NoError(t, err)
	assert.Equal(t, first.order.ID, recovered.ID)
	_, err = FindVerifiedPaymentByRequest(2, input.RequestID)
	assert.Error(t, err)
}

func TestVerifiedPaymentCreationEnforcesDynamicMinimumUnconfiguredProviderAndIdempotency(t *testing.T) {
	db := setupVerifiedServiceDB(t)
	compliance := operation_setting.GetPaymentSetting()
	previous := *compliance
	compliance.ComplianceConfirmed, compliance.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() { *compliance = previous })
	config := setting.DefaultPaymentGateway(setting.GatewayEPayVista)
	config.Enabled = true
	config.Production = setting.PaymentGatewayProfile{APIKey: "local-api", CallbackSecret: "local-callback-secret", CallbackOrigin: "https://merchant.example", PayCurrency: "USDC", Network: "base"}
	require.NoError(t, model.SavePaymentGatewaySettings(config))
	creates := 0
	mockVerifiedPaymentHTTP(t, func(r *http.Request) (*http.Response, error) {
		body := `{"rails":[{"chain":"base","currency":"USDC","minOrderUsd":"10.01"}]}`
		if r.Method == "POST" {
			creates++
			body = `{"url":"https://pay.epayvista.com/pay/11111111-2222-4333-8444-555555555555","reference_id":"11111111-2222-4333-8444-555555555555"}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	input := PaymentOrderRequest{Provider: config.Provider, Purpose: model.PaymentPurposeWallet, AmountUSD: "10.00", RequestID: uuid.NewString()}
	_, err := CreateVerifiedPayment(context.Background(), 1, input)
	assert.Error(t, err)
	assert.Zero(t, creates, "minimum enforcement happens before minting an invoice")
	input.AmountUSD = "10.01"
	order, err := CreateVerifiedPayment(context.Background(), 1, input)
	require.NoError(t, err)
	replay, err := CreateVerifiedPayment(context.Background(), 1, input)
	require.NoError(t, err)
	assert.Equal(t, order.ID, replay.ID)
	assert.Equal(t, 1, creates)
	input.AmountUSD = "11"
	_, err = CreateVerifiedPayment(context.Background(), 1, input)
	assert.Error(t, err, "the same request ID cannot change its quote")
	input.RequestID = uuid.NewString()
	config = config.Redacted()
	config.Production.ClearCredentials = true
	require.NoError(t, model.SavePaymentGatewaySettings(config))
	_, err = CreateVerifiedPayment(context.Background(), 1, input)
	assert.Error(t, err)
	assert.Equal(t, 1, creates)
	var orders int64
	require.NoError(t, db.Model(&model.PaymentOrder{}).Count(&orders).Error)
	assert.EqualValues(t, 1, orders)
}

func TestVerifiedPaymentQuoteAndCreationRespectSiteAndMethodMinimums(t *testing.T) {
	setupVerifiedServiceDB(t)
	compliance := operation_setting.GetPaymentSetting()
	previous, methods, minimum := *compliance, operation_setting.PayMethods, operation_setting.MinTopUp
	t.Cleanup(func() {
		*compliance, operation_setting.PayMethods, operation_setting.MinTopUp = previous, methods, minimum
	})
	compliance.ComplianceConfirmed, compliance.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
	config := setting.DefaultPaymentGateway(setting.GatewayEPayVista)
	config.Enabled, config.MinimumUSD, config.MaximumUSD = true, "4.00", "20.00"
	config.Production = setting.PaymentGatewayProfile{APIKey: "local-api", CallbackSecret: "local-callback-secret", CallbackOrigin: "https://merchant.example", PayCurrency: "USDC", Network: "base"}
	require.NoError(t, model.SavePaymentGatewaySettings(config))
	operation_setting.MinTopUp = 9
	operation_setting.PayMethods = []map[string]string{{"type": "EPayVista", "min_topup": "8"}}
	mockVerifiedPaymentHTTP(t, func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, http.MethodGet, r.Method, "no invoices below the configured minimum")
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"rails":[{"chain":"base","currency":"USDC","minOrderUsd":"6.211"}]}`))}, nil
	})
	ctx := context.Background()
	quote, err := PaymentProviderQuote(ctx, config)
	require.NoError(t, err)
	assert.Equal(t, "9.00", quote.MinimumUSD)
	operation_setting.PayMethods[0]["min_topup"] = "10.001"
	quote, err = PaymentProviderQuote(ctx, config)
	require.NoError(t, err)
	assert.Equal(t, "10.01", quote.MinimumUSD)
	_, err = CreateVerifiedPayment(ctx, 1, PaymentOrderRequest{Provider: config.Provider, Purpose: model.PaymentPurposeWallet, AmountUSD: "10.00", RequestID: uuid.NewString()})
	assert.ErrorIs(t, err, ErrPaymentInvalid)
	operation_setting.MinTopUp = 21
	quote, err = PaymentProviderQuote(ctx, config)
	assert.ErrorIs(t, err, ErrPaymentUnavailable)
	assert.False(t, quote.Available)
}

func mockVerifiedPaymentHTTP(t *testing.T, handler verifiedPaymentTransport) {
	t.Helper()
	previous := verifiedPaymentHTTP
	verifiedPaymentHTTP = &http.Client{Transport: handler}
	t.Cleanup(func() { verifiedPaymentHTTP = previous })
}

func TestVerifiedPaymentNOWCreateRejectsFractionalCentQuote(t *testing.T) {
	config := setting.DefaultPaymentGateway(setting.GatewayNOWPayments)
	config.Production = setting.PaymentGatewayProfile{APIKey: "local-api-key", PayCurrency: "trx", CallbackOrigin: "https://merchant.example"}
	mockVerifiedPaymentHTTP(t, func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://api.nowpayments.io/v1/payment", r.URL.String())
		assert.Equal(t, "local-api-key", r.Header.Get("x-api-key"))
		return &http.Response{StatusCode: 201, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"payment_id":123,"pay_address":"local-address","price_amount":10.004,"price_currency":"usd","order_id":"local-order","pay_currency":"trx","pay_amount":15}`))}, nil
	})
	order := &model.PaymentOrder{ID: "local-order", AmountUSD: "10.00", Purpose: model.PaymentPurposeDonation}
	assert.Error(t, createProviderPayment(context.Background(), config, order, ""), "10.004 is not the exact immutable 10.00 quote")
}

func TestVerifiedPaymentEPayVistaUsesHostedCheckoutDefaults(t *testing.T) {
	config := setting.DefaultPaymentGateway(setting.GatewayEPayVista)
	config.Production = setting.PaymentGatewayProfile{APIKey: "local-api-key", CallbackSecret: "local-secret", CallbackOrigin: "https://merchant.example"}
	mockVerifiedPaymentHTTP(t, func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://pay.epayvista.com/api/v1/payment", r.URL.String())
		assert.Equal(t, "local-api-key", r.Header.Get("API-Key"))
		var payload map[string]interface{}
		require.NoError(t, common.DecodeJson(r.Body, &payload))
		assert.Equal(t, "local-order", payload["customerID"])
		assert.Equal(t, "10.00", payload["amountInUSD"])
		assert.NotContains(t, payload, "blockchainCode")
		assert.NotContains(t, payload, "currencyCode")
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"url":"https://pay.epayvista.com/pay/11111111-2222-4333-8444-555555555555","reference_id":"11111111-2222-4333-8444-555555555555"}`))}, nil
	})
	order := &model.PaymentOrder{ID: "local-order", UserID: 1, AmountUSD: "10.00", Purpose: model.PaymentPurposeWallet}
	require.NoError(t, createProviderPayment(context.Background(), config, order, ""))
	assert.NotEmpty(t, order.CheckoutURL)
}

func TestVerifiedPaymentProviderCreationContractsAndEnvironmentIsolation(t *testing.T) {
	for _, provider := range []string{setting.GatewayNOWPayments, setting.GatewayEPayVista, setting.GatewayPayGate} {
		t.Run(provider, func(t *testing.T) {
			config := setting.DefaultPaymentGateway(provider)
			config.Sandbox = provider != setting.GatewayPayGate
			config.Production = setting.PaymentGatewayProfile{APIKey: "production-must-not-leak", CallbackSecret: "production-secret-must-not-leak"}
			profile := setting.PaymentGatewayProfile{APIKey: "sandbox-api-key", CallbackOrigin: "https://merchant.example", PayCurrency: "trx", TestCase: "success", Network: "base"}
			if provider == setting.GatewayPayGate {
				profile.APIOrigin, profile.CheckoutOrigin, profile.PayoutAddress, profile.PayGateProvider = "https://dedicated.example", "https://checkout.example", "0x1111111111111111111111111111111111111111", "card"
				config.Production = profile
			} else {
				config.Test = profile
			}
			order := &model.PaymentOrder{ID: "11111111-2222-4333-8444-555555555555", Purpose: model.PaymentPurposeDonation, AmountUSD: "10.00"}
			calls := 0
			mockVerifiedPaymentHTTP(t, func(r *http.Request) (*http.Response, error) {
				calls++
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				assert.NotContains(t, string(body), "production-must-not-leak")
				response := ""
				switch provider {
				case setting.GatewayNOWPayments:
					assert.Equal(t, "https://api-sandbox.nowpayments.io/v1/payment", r.URL.String())
					assert.Equal(t, "sandbox-api-key", r.Header.Get("x-api-key"))
					var payload map[string]interface{}
					require.NoError(t, common.Unmarshal(body, &payload))
					assert.Equal(t, "success", payload["case"])
					assert.Equal(t, "model_donation", payload["order_description"])
					response = `{"payment_id":123,"pay_address":"local-address","price_amount":10,"price_currency":"usd","order_id":"` + order.ID + `","pay_currency":"trx","pay_amount":15,"network":"trx"}`
				case setting.GatewayEPayVista:
					assert.Equal(t, "https://pay.epayvista.com/sandbox/api/v1/payment", r.URL.String())
					assert.Equal(t, "sandbox-api-key", r.Header.Get("API-Key"))
					assert.Equal(t, order.ID, r.Header.Get("Idempotency-Key"))
					response = `{"url":"https://pay.epayvista.com/sandbox/pay/11111111-2222-4333-8444-555555555555","reference_id":"11111111-2222-4333-8444-555555555555"}`
				case setting.GatewayPayGate:
					assert.Equal(t, "dedicated.example", r.URL.Host)
					assert.Equal(t, "/control/wallet.php", r.URL.Path)
					encoded, err := common.Marshal(map[string]string{"address_in": "encrypted-checkout-token%2F%2B%3D%3D", "polygon_address_in": "0x2222222222222222222222222222222222222222", "callback_url": r.URL.Query().Get("callback")})
					require.NoError(t, err)
					response = string(encoded)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response))}, nil
			})
			require.NoError(t, createProviderPayment(context.Background(), config, order, "local@example.invalid"))
			assert.Equal(t, 1, calls)
			assert.NotEmpty(t, order.ProviderReference)
			if provider == setting.GatewayNOWPayments {
				assert.Equal(t, "15", order.PayAmount)
				assert.Empty(t, order.CheckoutURL)
			} else {
				assert.NotEmpty(t, order.CheckoutURL)
				if provider == setting.GatewayPayGate {
					checkout, err := url.Parse(order.CheckoutURL)
					require.NoError(t, err)
					assert.Equal(t, "encrypted-checkout-token/+==", checkout.Query().Get("address"))
					assert.NotContains(t, checkout.RawQuery, "%25")
				}
			}
		})
	}
}
