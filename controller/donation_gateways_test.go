package controller

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v81/webhook"
)

type donationTransport func(*http.Request) (*http.Response, error)

func seedDonationCallback(t *testing.T, ref, method, gateway, provider, binding string) string {
	t.Helper()
	db := setupVerifiedControllerDB(t)
	redis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = redis })
	confirmPaymentComplianceForTest(t)
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.User{}, &model.Log{}, &model.PaymentReceipt{}))
	old := model.LOG_DB
	model.LOG_DB = db
	t.Cleanup(func() { model.LOG_DB = old })
	require.NoError(t, db.Create(&model.User{Id: 7, Username: "donor", Quota: 100}).Error)
	require.NoError(t, db.Create(&model.TopUp{TradeNo: ref, PaymentProvider: gateway, PaymentMethod: method, UserId: 7, ModelID: 3, Purpose: model.PaymentPurposeDonation, Money: 10, Status: common.TopUpStatusPending}).Error)
	order := &model.PaymentOrder{ID: uuid.NewString(), CreatorKey: uuid.NewString(), UserID: 7, Purpose: model.PaymentPurposeDonation, ModelID: 3, Provider: provider, Environment: "production", ProviderReference: ref, AmountUSD: "10.00", PayAmount: "10.00", PayCurrency: "USD", GatewayBinding: binding, CheckoutURL: "https://example.invalid/pay"}
	require.NoError(t, model.InsertLegacyPaymentOrder(order, map[string]string{"trade_no": ref}))
	require.NoError(t, model.CompletePaymentOrderCreation(order))
	return order.ID
}

func TestDonationEPayUsesOnlySelectedMerchant(t *testing.T) {
	methods, addr, id, key, options := operation_setting.PayMethods, operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey, common.OptionMap
	t.Cleanup(func() {
		operation_setting.PayMethods, operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey, common.OptionMap = methods, addr, id, key, options
	})
	operation_setting.PayMethods = []map[string]string{{"type": "chosen"}}
	operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = "https://default.invalid", "02", "fixture-default"
	common.OptionMap = map[string]string{"EpayProviders": `[{"id":"chosen","pay_address":"https://chosen.invalid","partner_id":"01","key":"fixture-selected"}]`}
	client := GetEpayClient("chosen")
	require.NotNil(t, client)
	ref := "DONUSR7NOtest"
	orderID := seedDonationCallback(t, ref, "chosen", model.PaymentProviderEpay, "epay:chosen", epayDonationBinding(client))
	notify := func(pid, secret string) string {
		params := epay.GenerateParams(map[string]string{"pid": pid, "out_trade_no": ref, "type": "chosen", "trade_status": "TRADE_SUCCESS", "trade_no": "receipt-1", "money": "10.00"}, secret)
		v := url.Values{}
		for k, s := range params {
			v.Set(k, s)
		}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest("GET", "/notify?"+v.Encode(), nil)
		EpayNotify(c)
		return rec.Body.String()
	}
	assert.Equal(t, "fail", notify("02", "fixture-default"))
	assert.Equal(t, "fail", notify("02", "fixture-selected"))
	row, err := model.FindPaymentOrder(orderID, 7)
	require.NoError(t, err)
	assert.Equal(t, "pending", row.Status)
	for range 2 {
		assert.Equal(t, "success", notify("01", "fixture-selected"))
	}
	row, err = model.FindPaymentOrder(orderID, 7)
	require.NoError(t, err)
	assert.Equal(t, "paid", row.Status)
	assert.Empty(t, row.CheckoutURL)
}

func TestDonationStripeWebhookBindsSessionModeAndTerminalState(t *testing.T) {
	for _, tc := range []struct{ event, status, payment, want string }{{"completed", "complete", "paid", "paid"}, {"async_payment_succeeded", "complete", "paid", "paid"}, {"expired", "expired", "unpaid", "expired"}, {"async_payment_failed", "complete", "unpaid", "failed"}} {
		t.Run(tc.event, func(t *testing.T) {
			secret, api, price := setting.StripeWebhookSecret, setting.StripeApiSecret, setting.StripePriceId
			t.Cleanup(func() {
				setting.StripeWebhookSecret, setting.StripeApiSecret, setting.StripePriceId = secret, api, price
			})
			setting.StripeWebhookSecret, setting.StripeApiSecret, setting.StripePriceId = "fixture-signature", "fixture-live", "fixture-price"
			ref := "don_ref_fixture"
			orderID := seedDonationCallback(t, ref, "stripe", "stripe", "stripe", common.Sha256([]byte("cs_fixture")))
			notify := func(session string, live bool, cents int) int {
				body := fmt.Sprintf(`{"object":"event","type":"checkout.session.%s","livemode":%t,"data":{"object":{"id":%q,"object":"checkout.session","mode":"payment","livemode":%t,"client_reference_id":%q,"amount_total":%d,"currency":"usd","status":%q,"payment_status":%q}}}`, tc.event, live, session, live, ref, cents, tc.status, tc.payment)
				signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: []byte(body), Secret: setting.StripeWebhookSecret})
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest("POST", "/webhook", strings.NewReader(body))
				c.Request.Header.Set("Stripe-Signature", signed.Header)
				StripeWebhook(c)
				return rec.Code
			}
			assert.GreaterOrEqual(t, notify("cs_other", true, 1000), 400)
			assert.GreaterOrEqual(t, notify("cs_fixture", false, 1000), 400)
			if tc.want == "paid" {
				assert.GreaterOrEqual(t, notify("cs_fixture", true, 999), 400)
			}
			row, err := model.FindPaymentOrder(orderID, 7)
			require.NoError(t, err)
			assert.Equal(t, "pending", row.Status)
			for range 2 {
				assert.Equal(t, 200, notify("cs_fixture", true, 1000))
			}
			row, err = model.FindPaymentOrder(orderID, 7)
			require.NoError(t, err)
			assert.Equal(t, tc.want, row.Status)
			assert.Empty(t, row.CheckoutURL)
			assert.Zero(t, row.CreditedQuota)
		})
	}
}

func (d donationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return d(r) }

func TestDonationCatalogKeepsMethodsDistinctAndHonorsGlobalMinimum(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	methods, minTop, opts := operation_setting.PayMethods, operation_setting.MinTopUp, common.OptionMap
	addr, id, key := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey
	api, secret, products := setting.CreemApiKey, setting.CreemWebhookSecret, setting.CreemProducts
	t.Cleanup(func() {
		operation_setting.PayMethods, operation_setting.MinTopUp, common.OptionMap = methods, minTop, opts
		operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = addr, id, key
		setting.CreemApiKey, setting.CreemWebhookSecret, setting.CreemProducts = api, secret, products
	})
	operation_setting.MinTopUp = 8
	operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = "https://default.invalid", "fixture", "fixture"
	operation_setting.PayMethods = []map[string]string{{"type": "card"}, {"type": "CARD", "min_topup": "10.001"}, {"type": "custom"}, {"type": "crypto"}, {"type": "nowpayments"}, {"type": "cryptonow"}, {"type": "epayvista"}, {"type": "paygate"}}
	common.OptionMap = map[string]string{"CryptoMinTopup": "3", "CryptoWallets": `[{"address":"incomplete"}]`, "DirectLinkProviders": `[{"id":"custom","url":"https://merchant.invalid/pay","min_topup":6}]`}
	setting.CreemApiKey, setting.CreemWebhookSecret, setting.CreemProducts = "fixture", "fixture", `[{"productId":"paid","price":12.34,"currency":"USD"},{"productId":"low","price":7,"currency":"USD"},{"productId":"other","price":9,"currency":"EUR"}]`
	active := map[string]string{}
	for _, p := range legacyDonationProviders() {
		if !p.Available {
			continue
		}
		assert.NotContains(t, active, p.ID)
		if p.ID == "epay:card" {
			assert.Empty(t, p.PayCurrency, "EPay signs the local amount but does not specify an ISO currency")
		}
		active[p.ID] = p.MinimumUSD
		if strings.HasPrefix(p.ID, "creem:") {
			assert.Equal(t, "12.34", p.MaximumUSD)
		}
	}
	assert.Equal(t, map[string]string{"epay:card": "10.01", "direct:custom": "8.00", "creem:" + common.Sha256([]byte("paid"))[:32]: "12.34"}, active)
	common.OptionMap["CryptoWallets"] = `[{"id":"first","address":"fixture","network":"demo"}]`
	p, ok := findLegacyDonationProvider("crypto")
	require.True(t, ok)
	assert.True(t, p.Available)
	assert.Equal(t, "8.00", p.MinimumUSD)
	assert.False(t, model.DonationCheckoutURL("https://checkout.invalid/#token=x#two", true))
	assert.True(t, model.DonationCheckoutURL("https://checkout.invalid/#token=fixture", true))
}

func TestDonationPayTRRequiresSignedExactChargeAndDoesNotCredit(t *testing.T) {
	db := setupVerifiedControllerDB(t)
	confirmPaymentComplianceForTest(t)
	id, key, salt, mode := setting.PayTRMerchantId, setting.PayTRMerchantKey, setting.PayTRMerchantSalt, setting.PayTRTestMode
	methods, price, minTop, transport := operation_setting.PayMethods, operation_setting.Price, operation_setting.MinTopUp, http.DefaultTransport
	t.Cleanup(func() {
		setting.PayTRMerchantId, setting.PayTRMerchantKey, setting.PayTRMerchantSalt, setting.PayTRTestMode = id, key, salt, mode
		operation_setting.PayMethods, operation_setting.Price, operation_setting.MinTopUp, http.DefaultTransport = methods, price, minTop, transport
	})
	setting.PayTRMerchantId, setting.PayTRMerchantKey, setting.PayTRMerchantSalt, setting.PayTRTestMode = "test-merchant", "test-key", "test-salt", false
	operation_setting.PayMethods = []map[string]string{{"type": "paytr", "min_topup": "8.50"}}
	operation_setting.MinTopUp, operation_setting.Price = 2, 3.5
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.PaymentReceipt{}))
	require.NoError(t, db.Create(&model.User{Id: 7, Username: "test", Email: "user@example.invalid", Status: common.UserStatusEnabled, Quota: 100}).Error)
	require.NoError(t, db.Create(&model.Model{Id: 3, ModelName: "test-donor", Status: 1}).Error)
	require.NoError(t, model.SaveModelDonation(3, true, []string{"paytr"}))
	calls := 0
	var ref string
	http.DefaultTransport = donationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "www.paytr.com", r.URL.Host)
		require.NoError(t, r.ParseForm())
		ref = r.PostForm.Get("merchant_oid")
		assert.Equal(t, "2975", r.PostForm.Get("payment_amount"))
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"status":"success","token":"token-fixture"}`))}, nil
	})
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("id", 7)
	c.Request = httptest.NewRequest("POST", "/api/payments/orders", nil)
	in := service.PaymentOrderRequest{Provider: "paytr", AmountUSD: "8.49", Purpose: model.PaymentPurposeDonation, ModelID: 3, RequestID: uuid.NewString()}
	_, err := createLegacyDonationOrder(c, in)
	require.ErrorIs(t, err, service.ErrPaymentInvalid)
	assert.Zero(t, calls)
	in.AmountUSD = "8.50"
	o, err := createLegacyDonationOrder(c, in)
	require.NoError(t, err)
	require.NotEmpty(t, ref)
	require.Contains(t, o.CheckoutURL, "token-fixture")
	again, err := createLegacyDonationOrder(c, in)
	require.NoError(t, err)
	assert.Equal(t, o.ID, again.ID)
	assert.Equal(t, 1, calls)
	notify := func(total, secret string) string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ref + setting.PayTRMerchantSalt + "success" + total))
		v := url.Values{"merchant_oid": {ref}, "status": {"success"}, "total_amount": {total}, "hash": {base64.StdEncoding.EncodeToString(mac.Sum(nil))}}
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest("POST", "/", strings.NewReader(v.Encode()))
		ctx.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		PayTRNotify(ctx)
		return rec.Body.String()
	}
	assert.NotEqual(t, "OK", notify("2975", "wrong"))
	assert.NotEqual(t, "OK", notify("2974", "test-key"))
	row, err := model.FindPaymentOrder(o.ID, 7)
	require.NoError(t, err)
	assert.Equal(t, "pending", row.Status)
	for range 2 {
		require.Equal(t, "OK", notify("2975", "test-key"))
	}
	row, err = model.FindPaymentOrder(o.ID, 7)
	require.NoError(t, err)
	assert.Equal(t, "paid", row.Status)
	assert.Equal(t, "8.50", row.AccountedUSD)
	assert.Zero(t, row.CreditedQuota)
	var user model.User
	require.NoError(t, db.First(&user, 7).Error)
	assert.Equal(t, 100, user.Quota)
}
