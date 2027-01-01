package setting

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

const (
	GatewayPayGate     = "paygate"
	GatewayNOWPayments = "nowpayments"
	GatewayEPayVista   = "epayvista"
	GatewayCryptoNow   = "cryptonow"
)

var PaymentGatewayNames = map[string]string{
	GatewayPayGate: "PayGate.to", GatewayNOWPayments: "NOWPayments",
	GatewayEPayVista: "ePayVista", GatewayCryptoNow: "CryptoNow",
}

// Credentials never enter the generic options cache or a public status response.
type PaymentGatewayProfile struct {
	APIKey            string `json:"api_key"`
	CallbackSecret    string `json:"callback_secret"`
	APIKeySet         bool   `json:"api_key_set,omitempty"`
	CallbackSecretSet bool   `json:"callback_secret_set,omitempty"`
	ClearCredentials  bool   `json:"clear_credentials,omitempty"`
	CallbackOrigin    string `json:"callback_origin"`
	APIOrigin         string `json:"api_origin"`
	CheckoutOrigin    string `json:"checkout_origin"`
	PayoutAddress     string `json:"payout_address"`
	PayCurrency       string `json:"pay_currency"`
	OutcomeCurrency   string `json:"outcome_currency"`
	Network           string `json:"network"`
	PayGateProvider   string `json:"paygate_provider"`
	TestCase          string `json:"test_case"`
}

type PaymentGatewaySettings struct {
	Provider   string                `json:"provider"`
	Enabled    bool                  `json:"enabled"`
	Sandbox    bool                  `json:"sandbox"`
	MinimumUSD string                `json:"minimum_usd"`
	MaximumUSD string                `json:"maximum_usd"`
	Production PaymentGatewayProfile `json:"production"`
	Test       PaymentGatewayProfile `json:"test"`
}

func DefaultPaymentGateway(provider string) PaymentGatewaySettings {
	return PaymentGatewaySettings{Provider: provider, MinimumUSD: "5.00", MaximumUSD: "5000.00"}
}

func (s PaymentGatewaySettings) Environment() string {
	if s.Sandbox {
		return "sandbox"
	}
	return "production"
}

func (s PaymentGatewaySettings) Profile() PaymentGatewayProfile {
	if s.Sandbox {
		return s.Test
	}
	return s.Production
}

// Configured reports whether the selected environment has all required inputs.
// Draft profiles remain unavailable until they can pass full validation.
func (s PaymentGatewaySettings) Configured() bool {
	p := s.Profile()
	if strings.TrimSpace(p.CallbackOrigin) == "" {
		return false
	}
	if s.Provider == GatewayPayGate {
		return p.APIOrigin != "" && p.CheckoutOrigin != "" && p.PayoutAddress != "" && p.PayGateProvider != "" && p.PayCurrency != ""
	}
	if strings.TrimSpace(p.APIKey) == "" || strings.TrimSpace(p.CallbackSecret) == "" {
		return false
	}
	switch s.Provider {
	case GatewayCryptoNow:
		return true
	case GatewayNOWPayments:
		return p.PayCurrency != "" && p.OutcomeCurrency != "" && (!s.Sandbox || p.TestCase != "")
	case GatewayEPayVista:
		return true
	}
	return false
}

func (s PaymentGatewaySettings) Redacted() PaymentGatewaySettings {
	s.Production = s.Production.Redacted()
	s.Test = s.Test.Redacted()
	return s
}

func (p PaymentGatewayProfile) Redacted() PaymentGatewayProfile {
	p.APIKeySet, p.CallbackSecretSet = p.APIKey != "", p.CallbackSecret != ""
	p.APIKey, p.CallbackSecret = "", ""
	p.ClearCredentials = false
	return p
}

// Only exact cents are accepted. Exponents, signs, whitespace, huge and fractional
// cents are rejected before any decimal arithmetic or upstream call.
var paymentUSDPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,6})(\.[0-9]{1,2})?$`)
var paymentCodePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)
var evmPaymentAddress = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)

func ParsePaymentUSD(value string) (decimal.Decimal, error) {
	if !paymentUSDPattern.MatchString(value) {
		return decimal.Zero, errors.New("invalid USD amount")
	}
	amount, err := decimal.NewFromString(value)
	if err != nil || !amount.IsPositive() || amount.GreaterThan(decimal.NewFromInt(1000000)) {
		return decimal.Zero, errors.New("invalid USD amount")
	}
	return amount, nil
}

func ValidatePaymentOrigin(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" ||
		u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") ||
		(u.Port() != "" && u.Port() != "443") || net.ParseIP(u.Hostname()) != nil ||
		!strings.Contains(u.Hostname(), ".") || strings.ContainsAny(value, "\r\n\\") {
		return errors.New("public HTTPS origin required")
	}
	return nil
}

func (s PaymentGatewaySettings) Validate() error {
	if _, ok := PaymentGatewayNames[s.Provider]; !ok {
		return errors.New("unknown payment provider")
	}
	if s.Provider == GatewayCryptoNow && s.Sandbox {
		return errors.New("CryptoNow sandbox is not documented")
	}
	if s.Provider == GatewayPayGate && s.Sandbox {
		return errors.New("PayGate sandbox is not documented")
	}
	minimum, err := ParsePaymentUSD(s.MinimumUSD)
	if err != nil {
		return err
	}
	maximum, err := ParsePaymentUSD(s.MaximumUSD)
	if err != nil || maximum.LessThan(minimum) || maximum.GreaterThan(decimal.NewFromInt(5000)) {
		return errors.New("invalid payment limits")
	}
	if !s.Enabled {
		return nil
	}
	p := s.Profile()
	if err := ValidatePaymentOrigin(p.CallbackOrigin); err != nil {
		return err
	}
	if s.Provider != GatewayCryptoNow && s.Provider != GatewayEPayVista && !paymentCodePattern.MatchString(p.PayCurrency) {
		return errors.New("payment currency is required")
	}
	switch s.Provider {
	case GatewayPayGate:
		if ValidatePaymentOrigin(p.APIOrigin) != nil || ValidatePaymentOrigin(p.CheckoutOrigin) != nil || !evmPaymentAddress.MatchString(p.PayoutAddress) || !paymentCodePattern.MatchString(p.PayGateProvider) {
			return errors.New("PayGate dedicated API, own checkout, payout wallet and provider are required")
		}
		apiURL, _ := url.Parse(p.APIOrigin)
		checkoutURL, _ := url.Parse(p.CheckoutOrigin)
		apiHost := strings.TrimSuffix(strings.ToLower(apiURL.Hostname()), ".")
		checkoutHost := strings.TrimSuffix(strings.ToLower(checkoutURL.Hostname()), ".")
		if apiHost == "api.paygate.to" || apiHost == "api.paygate.sbs" || apiHost == "checkout.paygate.to" {
			return errors.New("retired shared PayGate domains are not supported")
		}
		if checkoutHost == "paygate.to" || strings.HasSuffix(checkoutHost, ".paygate.to") || checkoutHost == "paygate.sbs" || strings.HasSuffix(checkoutHost, ".paygate.sbs") {
			return errors.New("PayGate checkout must use your own domain or workers.dev address")
		}
		if p.PayCurrency != "polygon_usdc" {
			return errors.New("PayGate settlement currency must be polygon_usdc")
		}
	case GatewayCryptoNow:
		if strings.TrimSpace(p.APIKey) == "" || len(p.CallbackSecret) < 16 {
			return errors.New("CryptoNow project public and private keys required")
		}
		if p.APIOrigin != "" || p.CheckoutOrigin != "" {
			return errors.New("provider API URLs are fixed per environment")
		}
		if (p.PayCurrency == "") != (p.Network == "") {
			return errors.New("CryptoNow optional token and network must be configured together")
		}
		if p.PayCurrency != "" {
			// API v2 uses uppercase tokens and lowercase network identifiers.
			assets := map[string][]string{
				"USDT": {"bsc", "ton", "solana", "aptos", "avalanche", "arbitrum", "polygon"},
				"USDC": {"bsc", "solana", "aptos", "base", "optimism", "unichain", "avalanche", "arbitrum", "polygon"},
				"SOL":  {"solana"}, "APT": {"aptos"}, "GRAM": {"ton"},
				"ETH": {"base", "optimism", "unichain", "arbitrum"},
				"OP":  {"optimism"}, "ARB": {"arbitrum"}, "AVAX": {"avalanche"}, "BNB": {"bsc"}, "POL": {"polygon"},
			}
			if !slices.Contains(assets[p.PayCurrency], p.Network) {
				return errors.New("unsupported CryptoNow token and network combination")
			}
		}
	case GatewayNOWPayments, GatewayEPayVista:
		if strings.TrimSpace(p.APIKey) == "" || len(p.CallbackSecret) < 16 {
			return errors.New("API key and callback secret required")
		}
		if p.APIOrigin != "" || p.CheckoutOrigin != "" {
			return errors.New("provider API URLs are fixed per environment")
		}
		if s.Provider == GatewayNOWPayments {
			if !paymentCodePattern.MatchString(p.OutcomeCurrency) {
				return errors.New("NOWPayments outcome currency required")
			}
			if s.Sandbox && p.TestCase != "success" && p.TestCase != "common" && p.TestCase != "failed" && p.TestCase != "partially_paid" {
				return errors.New("invalid NOWPayments sandbox case")
			}
		} else if (p.Network != "" && !paymentCodePattern.MatchString(p.Network)) || (p.PayCurrency != "" && !paymentCodePattern.MatchString(p.PayCurrency)) {
			return errors.New("invalid ePayVista network or currency")
		}
	}
	return nil
}

func PaymentGatewayBase(provider, environment string, p PaymentGatewayProfile) string {
	switch provider {
	case GatewayNOWPayments:
		if environment == "sandbox" {
			return "https://api-sandbox.nowpayments.io/v1"
		}
		return "https://api.nowpayments.io/v1"
	case GatewayEPayVista:
		if environment == "sandbox" {
			return "https://pay.epayvista.com/sandbox"
		}
		return "https://pay.epayvista.com"
	case GatewayCryptoNow:
		if environment != "production" {
			return ""
		}
		return "https://cryptnow.io/api/v2"
	case GatewayPayGate:
		return strings.TrimRight(p.APIOrigin, "/")
	}
	return ""
}
