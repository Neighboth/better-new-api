package model

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ModelDonation struct {
	ModelID   int    `json:"model_id" gorm:"primaryKey;autoIncrement:false"`
	Enabled   bool   `json:"enabled"`
	Providers string `json:"-" gorm:"type:text"`
	UpdatedAt int64  `json:"updated_at"`
}

const (
	DonationProviderStripe = "stripe"
	DonationProviderCrypto = "crypto"
	LegacyEPayPrefix       = "epay:"
)

var legacyEPayMethodPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

var legacyReservedDonationMethods = map[string]bool{
	"epay": true, "stripe": true, "waffo": true, "waffo_pancake": true,
	"waffo-pancake": true, "direct": true, "direct_link": true, "direct-link": true,
	"crypto": true, "shopier": true, "paytr": true, "paypal": true, "iyzico": true,
	"shopify": true, "creem": true, "balance": true, "redemption": true,
	"paygate": true, "nowpayments": true, "epayvista": true, "cryptonow": true,
}

func IsLegacyDonationProvider(provider string) bool {
	switch provider {
	case DonationProviderStripe, DonationProviderCrypto, PaymentProviderPayTR, PaymentProviderShopier, PaymentProviderPayPal, PaymentProviderIyzico, PaymentProviderShopify, PaymentProviderWaffo, PaymentProviderWaffoPancake, PaymentProviderDirectLink:
		return true
	}
	if slug, ok := strings.CutPrefix(provider, "direct:"); ok {
		return legacyEPayMethodPattern.MatchString(slug) && !legacyReservedDonationMethods[slug]
	}
	if slug, ok := strings.CutPrefix(provider, "creem:"); ok {
		return len(slug) == 32 && legacyEPayMethodPattern.MatchString(slug)
	}
	method, ok := strings.CutPrefix(provider, LegacyEPayPrefix)
	return ok && legacyEPayMethodPattern.MatchString(method) && (method == "epay" || !legacyReservedDonationMethods[method])
}

func IsAllowedDonationProviderID(provider string) bool {
	return slices.Contains([]string{setting.GatewayPayGate, setting.GatewayNOWPayments, setting.GatewayEPayVista, setting.GatewayCryptoNow}, provider) ||
		IsLegacyDonationProvider(provider)
}

func legacyEPayCredentialsConfigured(method string) bool {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap["EpayProviders"]
	direct := common.OptionMap["DirectLinkProviders"]
	common.OptionMapRWMutex.RUnlock()
	var links []struct {
		ID string `json:"id"`
	}
	_ = common.UnmarshalJsonStr(direct, &links)
	for _, link := range links {
		if strings.EqualFold(strings.TrimSpace(link.ID), method) {
			return false
		}
	}
	var providers []struct {
		ID         string `json:"id"`
		PayAddress string `json:"pay_address"`
		PartnerID  string `json:"partner_id"`
		Key        string `json:"key"`
	}
	_ = common.UnmarshalJsonStr(raw, &providers)
	for _, provider := range providers {
		if strings.EqualFold(strings.TrimSpace(provider.ID), method) {
			return DonationCheckoutURL(provider.PayAddress, false) && strings.TrimSpace(provider.PartnerID) != "" && strings.TrimSpace(provider.Key) != ""
		}
	}
	return DonationCheckoutURL(operation_setting.PayAddress, false) && strings.TrimSpace(operation_setting.EpayId) != "" && strings.TrimSpace(operation_setting.EpayKey) != ""
}

func DonationCheckoutURL(raw string, pancake bool) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "\\\t\r\n ") {
		return false
	}
	if u.Fragment == "" {
		return true
	}
	token, ok := strings.CutPrefix(u.Fragment, "token=")
	return pancake && ok && token != "" && !strings.ContainsAny(token, "#\t\r\n ")
}

type DonationLink struct {
	ID  string `json:"id"`
	URL string `json:"url"`
	Min int    `json:"min_topup"`
}

func ConfiguredDonationLink(provider string) (DonationLink, bool) {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	if provider == PaymentProviderDirectLink {
		for _, slug := range []string{"direct_link", "direct-link", "direct"} {
			if operation_setting.ContainsPayMethod(slug) {
				link := DonationLink{ID: slug, URL: strings.TrimSpace(common.OptionMap["DirectLinkUrl"])}
				return link, DonationCheckoutURL(link.URL, false)
			}
		}
	}
	slug, ok := strings.CutPrefix(provider, "direct:")
	if !ok || !operation_setting.ContainsPayMethod(slug) {
		return DonationLink{}, false
	}
	var links []DonationLink
	if common.UnmarshalJsonStr(common.OptionMap["DirectLinkProviders"], &links) == nil {
		for _, link := range links {
			if strings.EqualFold(strings.TrimSpace(link.ID), slug) {
				return link, DonationCheckoutURL(link.URL, false)
			}
		}
	}
	return DonationLink{}, false
}

type DonationProduct struct {
	ID       string  `json:"productId"`
	Name     string  `json:"name"`
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
}

func DonationProducts() map[string]DonationProduct {
	var products []DonationProduct
	if setting.CreemApiKey == "" || setting.CreemWebhookSecret == "" || common.UnmarshalJsonStr(setting.CreemProducts, &products) != nil {
		return nil
	}
	result := map[string]DonationProduct{}
	for _, p := range products {
		if p.ID != "" && strings.EqualFold(p.Currency, "USD") && p.Price > 0 && p.Price <= 5000 {
			result["creem:"+common.Sha256([]byte(p.ID))[:32]] = p
		}
	}
	return result
}

func legacyCryptoWalletConfigured() bool {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap["CryptoWallets"]
	common.OptionMapRWMutex.RUnlock()
	var wallets []struct {
		ID      string  `json:"id"`
		Network string  `json:"network"`
		Address string  `json:"address"`
		Minimum float64 `json:"min_deposit"`
	}
	if common.UnmarshalJsonStr(raw, &wallets) != nil {
		return false
	}
	for _, wallet := range wallets {
		if strings.TrimSpace(wallet.ID) != "" && strings.TrimSpace(wallet.Network) != "" && strings.TrimSpace(wallet.Address) != "" && wallet.Minimum >= 0 && wallet.Minimum <= 5000 {
			return true
		}
	}
	return false
}

// LegacyDonationProviderAvailable reports current server-side availability. It
// intentionally does not treat manual crypto approval as an automatic callback;
// it only confirms that the existing reviewed crypto flow is configured.
func LegacyDonationProviderAvailable(provider string) bool {
	if !operation_setting.IsPaymentComplianceConfirmed() || !IsLegacyDonationProvider(provider) {
		return false
	}
	switch {
	case provider == PaymentProviderShopier:
		return setting.ShopierApiKey != "" && setting.ShopierApiSecret != ""
	case provider == PaymentProviderPayTR:
		return setting.PayTRMerchantId != "" && setting.PayTRMerchantKey != "" && setting.PayTRMerchantSalt != ""
	case provider == PaymentProviderPayPal:
		return setting.PayPalClientId != "" && setting.PayPalClientSecret != ""
	case provider == PaymentProviderIyzico:
		switch strings.ToLower(strings.TrimSpace(setting.IyzicoBaseUrl)) {
		case "", "live", "sandbox", "production", "https://sandbox-api.iyzipay.com", "https://api.iyzipay.com":
			return setting.IyzicoApiKey != "" && setting.IyzicoSecretKey != ""
		}
		return false
	case provider == PaymentProviderShopify:
		return strings.HasSuffix(setting.ShopifyStoreDomain, ".myshopify.com") && !strings.ContainsAny(setting.ShopifyStoreDomain, "/@:#?\\") && setting.ShopifyAccessToken != "" && setting.ShopifyWebhookSecret != ""
	case provider == PaymentProviderWaffoPancake:
		return setting.WaffoPancakeMerchantID != "" && setting.WaffoPancakePrivateKey != "" && setting.WaffoPancakeProductID != "" && setting.WaffoPancakeStoreID != ""
	case provider == PaymentProviderWaffo:
		if !operation_setting.ContainsPayMethod("waffo") || setting.WaffoMerchantId == "" {
			return false
		}
		if setting.WaffoSandbox {
			return setting.WaffoSandboxApiKey != "" && setting.WaffoSandboxPrivateKey != "" && setting.WaffoSandboxPublicCert != ""
		}
		return setting.WaffoApiKey != "" && setting.WaffoPrivateKey != "" && setting.WaffoPublicCert != ""
	case provider == PaymentProviderDirectLink || strings.HasPrefix(provider, "direct:"):
		_, ok := ConfiguredDonationLink(provider)
		return ok
	case strings.HasPrefix(provider, "creem:"):
		_, ok := DonationProducts()[provider]
		return ok
	case provider == DonationProviderStripe:
		return strings.TrimSpace(setting.StripeApiSecret) != "" &&
			strings.TrimSpace(setting.StripeWebhookSecret) != "" &&
			strings.TrimSpace(setting.StripePriceId) != ""
	case provider == DonationProviderCrypto:
		return operation_setting.ContainsPayMethod(DonationProviderCrypto) && legacyCryptoWalletConfigured()
	case strings.HasPrefix(provider, LegacyEPayPrefix):
		method := strings.TrimPrefix(provider, LegacyEPayPrefix)
		return operation_setting.ContainsPayMethod(method) && legacyEPayCredentialsConfigured(method)
	default:
		return false
	}
}

func GetModelDonation(modelID int) (ModelDonation, []string, error) {
	row := ModelDonation{ModelID: modelID}
	if err := DB.Where("model_id = ?", modelID).First(&row).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return row, nil, err
	}
	providers := []string{}
	if row.Providers != "" {
		if err := common.UnmarshalJsonStr(row.Providers, &providers); err != nil {
			return row, nil, err
		}
	}
	return row, providers, nil
}

func SaveModelDonation(modelID int, enabled bool, providers []string) error {
	if modelID <= 0 || len(providers) > 32 || (enabled && len(providers) == 0) {
		return errors.New("invalid donation settings")
	}
	seen := map[string]bool{}
	inactive := []string{}
	for _, provider := range providers {
		if seen[provider] || !IsAllowedDonationProviderID(provider) {
			return errors.New("invalid donation provider")
		}
		seen[provider] = true
		if IsLegacyDonationProvider(provider) {
			if !LegacyDonationProviderAvailable(provider) {
				inactive = append(inactive, provider)
			}
			continue
		}
		config, err := GetPaymentGatewaySettings(provider)
		if err != nil {
			return err
		}
		if !config.Enabled || config.Validate() != nil {
			inactive = append(inactive, provider)
		}
	}
	body, err := common.Marshal(providers)
	if err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var meta Model
		if err := lockForUpdate(tx).Where("id = ?", modelID).First(&meta).Error; err != nil {
			return err
		}
		var previous ModelDonation
		if err := tx.Where("model_id = ?", modelID).First(&previous).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		historical := []string{}
		if previous.Providers != "" {
			if err := common.UnmarshalJsonStr(previous.Providers, &historical); err != nil {
				return err
			}
		}
		for _, provider := range inactive {
			// Existing disabled selections remain editable/removable, never newly
			// selectable. Creation rechecks live availability independently.
			if !slices.Contains(historical, provider) {
				return errors.New("donation provider is inactive")
			}
		}
		row := ModelDonation{ModelID: modelID, Enabled: enabled, Providers: string(body), UpdatedAt: common.GetTimestamp()}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "model_id"}}, DoUpdates: clause.AssignmentColumns([]string{"enabled", "providers", "updated_at"})}).Create(&row).Error
	})
}

func ValidateDonationModel(modelID int, provider string) error {
	var meta Model
	if err := DB.Where("id = ? AND status = ?", modelID, 1).First(&meta).Error; err != nil {
		return errors.New("model donations unavailable")
	}
	row, providers, err := GetModelDonation(modelID)
	if err != nil {
		return err
	}
	if row.Enabled {
		for _, allowed := range providers {
			if allowed == provider {
				return nil
			}
		}
	}
	return errors.New("provider not allowed for this model")
}
