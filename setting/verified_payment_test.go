package setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPayGateConfigurationRequiresDedicatedAPIAndOwnCheckout(t *testing.T) {
	config := DefaultPaymentGateway(GatewayPayGate)
	config.Enabled = true
	config.Production = PaymentGatewayProfile{
		CallbackOrigin: "https://merchant.example", APIOrigin: "https://api-shop-0123456789abcdef01234567.paygate.to",
		CheckoutOrigin: "https://checkout.merchant.example", PayoutAddress: "0x1111111111111111111111111111111111111111",
		PayCurrency: "polygon_usdc", PayGateProvider: "stripe",
	}
	require.NoError(t, config.Validate())
	for _, test := range []struct{ name, apiOrigin, checkoutOrigin string }{
		{"retired API", "https://api.paygate.to", "https://checkout.merchant.example"},
		{"retired API with casing and port", "https://API.PAYGATE.TO:443/", "https://checkout.merchant.example"},
		{"retired API with DNS root dot", "https://api.paygate.sbs.", "https://checkout.merchant.example"},
		{"retired checkout", config.Production.APIOrigin, "https://checkout.paygate.to:443/"},
		{"dedicated API used as checkout", config.Production.APIOrigin, config.Production.APIOrigin},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := config
			next.Production.APIOrigin, next.Production.CheckoutOrigin = test.apiOrigin, test.checkoutOrigin
			assert.Error(t, next.Validate())
		})
	}
	config.Production.CheckoutOrigin = "https://shop.example.workers.dev"
	assert.NoError(t, config.Validate(), "a free Cloudflare worker is a documented checkout option")
	config.Sandbox = true
	assert.Error(t, config.Validate(), "PayGate does not document a sandbox")
}

func TestCryptoNowConfigurationUsesDocumentedTokenNetworkPairs(t *testing.T) {
	config := DefaultPaymentGateway(GatewayCryptoNow)
	config.Enabled = true
	config.Production = PaymentGatewayProfile{CallbackOrigin: "https://merchant.example", APIKey: "fixture-public-key", CallbackSecret: "fixture-private-key"}
	require.NoError(t, config.Validate(), "project defaults can select the checkout assets")
	for _, test := range []struct {
		name, token, network string
		valid                bool
	}{
		{"USDC on Base", "USDC", "base", true},
		{"USDT on Solana", "USDT", "solana", true},
		{"native SOL", "SOL", "solana", true},
		{"unsupported network for token", "SOL", "base", false},
		{"unsupported asset", "BTC", "bitcoin", false},
		{"lowercase token", "usdc", "base", false},
		{"uppercase network", "USDC", "BASE", false},
		{"missing token", "", "base", false},
		{"missing network", "USDC", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := config
			next.Production.PayCurrency, next.Production.Network = test.token, test.network
			if test.valid {
				assert.NoError(t, next.Validate())
			} else {
				assert.Error(t, next.Validate())
			}
		})
	}
}

func TestEPayVistaConfigurationAllowsHostedCheckoutDefaults(t *testing.T) {
	config := DefaultPaymentGateway(GatewayEPayVista)
	config.Enabled = true
	config.Production = PaymentGatewayProfile{APIKey: "fixture-key", CallbackSecret: "fixture-callback-secret", CallbackOrigin: "https://merchant.example"}
	assert.True(t, config.Configured())
	assert.NoError(t, config.Validate())
	config.Production.Network = "../../invalid"
	assert.Error(t, config.Validate())
}
