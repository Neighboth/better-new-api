package controller

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/mail"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/waffo-com/waffo-go/types/order"
)

func epayDonationBinding(client *epay.Client) string {
	return common.Sha256([]byte(client.BaseUrl.String() + "\x00" + client.Config.PartnerID))
}

func verifyIyzicoDonation(c *gin.Context, ref, token string) error {
	o, err := model.HostedDonation(ref)
	if err != nil || o.Provider != "iyzico" || !model.LegacyDonationProviderAvailable("iyzico") || token == "" || o.GatewayBinding != common.Sha256([]byte(token)) {
		return model.ErrLegacyDonationBinding
	}
	base := normalizeIyzicoBaseUrl(setting.IyzicoBaseUrl)
	if o.Environment != donationEnvironment(base == "https://sandbox-api.iyzipay.com") {
		return model.ErrLegacyDonationBinding
	}
	const path = "/payment/iyzipay/checkoutform/auth/ecom/detail"
	body, err := common.Marshal(map[string]string{"locale": "tr", "conversationId": ref, "token": token})
	if err != nil {
		return err
	}
	rnd := common.GetRandomString(16)
	mac := hmac.New(sha256.New, []byte(setting.IyzicoSecretKey))
	mac.Write([]byte(rnd + path))
	mac.Write(body)
	auth := "apiKey:" + setting.IyzicoApiKey + "&randomKey:" + rnd + "&signature:" + hex.EncodeToString(mac.Sum(nil))
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, base+path, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "IYZWSv2 "+base64.StdEncoding.EncodeToString([]byte(auth)))
	req.Header.Set("x-iyzi-rnd", rnd)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var result struct {
		Status, PaymentStatus, BasketID, PaymentID, Currency string
		PaidPrice                                            json.Number
	}
	if res.StatusCode != 200 || common.DecodeJson(io.LimitReader(res.Body, 1<<20), &result) != nil || result.Status != "success" || result.PaymentStatus != "SUCCESS" || result.BasketID != ref {
		return model.ErrLegacyDonationBinding
	}
	return model.ConfirmHostedDonation(model.DonationProof{Reference: ref, Provider: "iyzico", Environment: o.Environment, Amount: result.PaidPrice.String(), Currency: result.Currency, Receipt: result.PaymentID, Binding: o.GatewayBinding})
}

func donationEnvironment(sandbox bool) string {
	if sandbox {
		return "sandbox"
	}
	return "production"
}

func hostedDonationProviders() []service.PaymentProviderInfo {
	if !isPaymentComplianceConfirmed() {
		return nil
	}
	minimum := operation_setting.MinTopUp
	var result []service.PaymentProviderInfo
	for _, g := range []struct {
		id, name, currency string
		minimum            int
		sandbox            bool
	}{
		{"shopier", "Shopier", "TRY", minimum, false}, {"paytr", "PayTR", "TRY", minimum, setting.PayTRTestMode},
		{"paypal", "PayPal", "USD", minimum, setting.PayPalMode != "live"}, {"iyzico", "iyzico", "TRY", minimum, normalizeIyzicoBaseUrl(setting.IyzicoBaseUrl) == "https://sandbox-api.iyzipay.com"},
		{"shopify", "Shopify", "USD", minimum, false}, {"waffo", "Waffo", strings.ToUpper(getWaffoCurrency()), setting.WaffoMinTopUp, setting.WaffoSandbox},
		{"waffo_pancake", "Waffo Pancake", "USD", setting.WaffoPancakeMinTopUp, false},
	} {
		if !model.LegacyDonationProviderAvailable(g.id) {
			continue
		}
		minUSD := legacyMinimumUSD(g.id, g.minimum)
		if g.id == "waffo_pancake" {
			minUSD = higherDonationMinimum(minUSD, legacyMinimumUSD("waffo-pancake", g.minimum))
		}
		result = append(result, service.PaymentProviderInfo{ID: g.id, Name: g.name, Environment: donationEnvironment(g.sandbox), Currency: "USD", PayCurrency: g.currency, Network: g.name, MinimumUSD: minUSD, MaximumUSD: legacyDonationMaximumUSD, Available: true})
	}
	for id, p := range model.DonationProducts() {
		price := decimal.NewFromFloat(p.Price)
		minUSD, _ := model.ParsePaymentDecimal(legacyMinimumUSD("creem", minimum))
		if price.LessThan(minUSD) || !price.Equal(price.Round(2)) {
			continue
		}
		fixed := price.StringFixed(2)
		result = append(result, service.PaymentProviderInfo{ID: id, Name: "Creem · " + p.Name + " · $" + fixed, Environment: donationEnvironment(setting.CreemTestMode), Currency: "USD", PayCurrency: "USD", Network: "Creem", MinimumUSD: fixed, MaximumUSD: fixed, Available: true})
	}
	links := []string{"direct_link"}
	for _, link := range GetDirectLinkProviders() {
		links = append(links, "direct:"+strings.ToLower(strings.TrimSpace(link.Id)))
	}
	for _, id := range links {
		link, ok := model.ConfiguredDonationLink(id)
		if !ok || !model.IsLegacyDonationProvider(id) {
			continue
		}
		if id == "direct_link" {
			link.Min = getDirectLinkMinTopup()
		}
		name := "Direct Link"
		for _, method := range operation_setting.PayMethods {
			if strings.EqualFold(strings.TrimSpace(method["type"]), link.ID) && method["name"] != "" {
				name = method["name"]
				break
			}
		}
		result = append(result, service.PaymentProviderInfo{ID: id, Name: name, Environment: "production", Currency: "USD", PayCurrency: "USD", Network: "Direct Link", CheckoutURL: link.URL, MinimumUSD: legacyMinimumUSD(link.ID, max(link.Min, minimum)), MaximumUSD: legacyDonationMaximumUSD, Available: true})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func higherDonationMinimum(a, b string) string {
	x, _ := model.ParsePaymentDecimal(a)
	y, _ := model.ParsePaymentDecimal(b)
	return decimal.Max(x, y).StringFixed(2)
}

func createHostedDonation(c *gin.Context, input service.PaymentOrderRequest, amount decimal.Decimal, provider service.PaymentProviderInfo, key string) (*model.PaymentOrder, error) {
	user := &model.User{Email: input.Email, Username: "Guest"}
	var err error
	if c.GetInt("id") > 0 {
		user, err = model.GetUserById(c.GetInt("id"), false)
		if err != nil || user == nil {
			return nil, service.ErrPaymentInvalid
		}
	}
	if user.Id == 0 && (provider.ID == "shopier" || provider.ID == "paytr" || provider.ID == "iyzico" || provider.ID == "waffo" || provider.ID == "waffo_pancake" || strings.HasPrefix(provider.ID, "creem:")) {
		email, parseErr := mail.ParseAddress(input.Email)
		if parseErr != nil || email.Address != input.Email || len(input.Email) > 254 {
			return nil, service.ErrPaymentInvalid
		}
	}

	rate := 1.0
	if provider.PayCurrency != "USD" {
		rate = operation_setting.Price
		if provider.ID == "waffo" {
			rate = setting.WaffoUnitPrice
		}
	}
	if !(rate > 0) || rate > 1e6 || math.IsInf(rate, 0) {
		return nil, service.ErrPaymentInvalid
	}
	pay := amount.Mul(decimal.NewFromFloat(rate)).Round(2)
	if zeroDecimalCurrencies[provider.PayCurrency] {
		pay = pay.Round(0)
	}
	if !pay.IsPositive() || pay.GreaterThan(decimal.NewFromInt(20000000)) {
		return nil, service.ErrPaymentInvalid
	}
	o := &model.PaymentOrder{ID: uuid.NewString(), CreatorKey: key, UserID: user.Id, GuestKey: input.GuestKey, Purpose: model.PaymentPurposeDonation, ModelID: input.ModelID, Provider: provider.ID, Environment: provider.Environment, AmountUSD: amount.StringFixed(2), QuotaPerUSD: "0", PayCurrency: provider.PayCurrency, Network: provider.Network, PayAmount: pay.StringFixed(2)}
	ref := "D6" + strings.ReplaceAll(o.ID, "-", "")
	if err := model.InsertLegacyPaymentOrder(o, map[string]string{"trade_no": ref, "provider": provider.ID}); err != nil {
		if old, ok, findErr := findLegacyDonationIdempotentOrder(user.Id, input, key); findErr == nil && ok {
			return old, nil
		}
		return nil, service.ErrPaymentUnavailable
	}
	o.ProviderReference = ref
	err = prepareDonationCheckout(c, o, user, pay.InexactFloat64())
	if err == nil && model.DonationCheckoutURL(o.CheckoutURL, o.Provider == "waffo_pancake") {
		if err = model.CompletePaymentOrderCreation(o); err == nil {
			return o, nil
		}
	}
	// No payable instructions on an ambiguous creation. Retrying the UUID only
	// recovers this order; no second provider invoice is generated.
	o.CheckoutURL, o.CheckoutParams, o.Status, o.ReviewRequired = "", nil, "creation_unknown", true
	_ = model.DB.Model(o).Where("status = ?", "creating").Updates(map[string]any{"status": o.Status, "review_required": true}).Error
	return o, service.ErrPaymentUnavailable
}

func prepareDonationCheckout(c *gin.Context, o *model.PaymentOrder, user *model.User, pay float64) error {
	ref := o.ProviderReference
	callback := strings.TrimRight(service.GetCallbackAddress(), "/")
	const name = "Model donation"
	var err error
	switch o.Provider {
	case "shopier":
		action, params := buildShopierPayment(ref, pay, name, user.Id, user.Email)
		o.CheckoutParams = make(map[string]string, len(params))
		for k, v := range params {
			o.CheckoutParams[k] = fmt.Sprint(v)
		}
		raw, marshalErr := common.Marshal(o.CheckoutParams)
		if marshalErr != nil {
			return marshalErr
		}
		// Shopier authenticates the order reference but not a captured amount.
		o.CheckoutURL, o.CheckoutParamsJSON, o.ReviewRequired = action, string(raw), true
	case "paytr":
		token, e := requestPayTRToken(ref, pay, name, user.Id, user.Email, c.ClientIP(), paymentReturnPath("/"), paymentReturnPath("/"))
		if e != nil || token == "" {
			return service.ErrPaymentUnavailable
		}
		o.CheckoutURL = "https://www.paytr.com/odeme/guvenli/" + url.PathEscape(token)
		o.GatewayBinding = common.Sha256([]byte(setting.PayTRMerchantId))
	case "paypal":
		var token string
		o.CheckoutURL, token, err = createPayPalOrder(ref, pay, callback+"/api/user/paypal/capture?trade_no="+ref, paymentReturnPath("/"))
		if token == "" {
			return service.ErrPaymentUnavailable
		}
		o.GatewayBinding = common.Sha256([]byte(token))
	case "iyzico":
		var token string
		o.CheckoutURL, token, err = initializeIyzicoCheckout(ref, pay, name, user.Id, user.Email, c.ClientIP(), callback+"/api/user/iyzico/callback?trade_no="+ref)
		if token == "" {
			return service.ErrPaymentUnavailable
		}
		o.GatewayBinding = common.Sha256([]byte(token))
	case "shopify":
		o.CheckoutURL, err = createShopifyDraftOrder(ref, pay, name, user.Id)
		o.GatewayBinding = common.Sha256([]byte(setting.ShopifyStoreDomain))
	case "waffo_pancake":
		seconds := 45 * 60
		session, e := service.CreateWaffoPancakeCheckoutSession(c.Request.Context(), &service.WaffoPancakeCreateSessionParams{ProductID: setting.WaffoPancakeProductID, BuyerIdentity: getWaffoPancakeBuyerIdentity(user), BuyerEmail: getWaffoPancakeBuyerEmail(user), OrderMerchantExternalID: ref, ExpiresInSeconds: &seconds, PriceSnapshot: &service.WaffoPancakePriceSnapshot{Amount: o.PayAmount, TaxCategory: "saas"}})
		if e != nil {
			return e
		}
		o.CheckoutURL = session.CheckoutURL
		o.GatewayBinding = common.Sha256([]byte(setting.WaffoPancakeStoreID + ":" + getWaffoPancakeBuyerIdentity(user)))
	case "waffo":
		sdk, e := getWaffoSDK()
		if e != nil {
			return e
		}
		notify := setting.WaffoNotifyUrl
		if notify == "" {
			notify = callback + "/api/waffo/webhook"
		}
		result, e := sdk.Order().Create(c.Request.Context(), &order.CreateOrderParams{PaymentRequestID: ref, MerchantOrderID: ref, OrderAmount: formatWaffoAmount(pay, o.PayCurrency), OrderCurrency: o.PayCurrency, OrderDescription: name, OrderRequestedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), NotifyURL: notify, MerchantInfo: &order.MerchantInfo{MerchantID: setting.WaffoMerchantId}, UserInfo: &order.UserInfo{UserID: strconv.Itoa(user.Id), UserEmail: user.Email, UserTerminal: "WEB"}, PaymentInfo: &order.PaymentInfo{ProductName: "ONE_TIME_PAYMENT"}, GoodsInfo: &order.GoodsInfo{GoodsName: name, AppName: common.SystemName}, SuccessRedirectURL: paymentReturnPath("/"), FailedRedirectURL: paymentReturnPath("/")}, nil)
		if e != nil || result == nil || !result.IsSuccess() {
			return service.ErrPaymentUnavailable
		}
		data := result.GetData()
		o.CheckoutURL = data.FetchRedirectURL()
		if o.CheckoutURL == "" {
			o.CheckoutURL = data.OrderAction
		}
		o.GatewayBinding = common.Sha256([]byte(setting.WaffoMerchantId + ":" + ref))
	default:
		if p, ok := model.DonationProducts()[o.Provider]; ok {
			o.CheckoutURL, err = genCreemLink(c.Request.Context(), ref, &CreemProduct{ProductId: p.ID, Name: name, Price: p.Price, Currency: "USD"}, user.Email, user.Username)
			o.GatewayBinding = common.Sha256([]byte(p.ID))
		} else if link, ok := model.ConfiguredDonationLink(o.Provider); ok {
			// Ordinary external URLs have no authenticated receipt protocol. Never
			// append account data, infer a payment on redirect, or issue quota.
			o.CheckoutURL, o.ReviewRequired = link.URL, true
		} else {
			return service.ErrPaymentUnavailable
		}
	}
	return err
}
