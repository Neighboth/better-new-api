package model

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLegacyDonationProviderAllowsGenericEPayCheckout(t *testing.T) {
	for _, provider := range []string{"epay:epay", "epay:alipay", "epay:wxpay"} {
		assert.True(t, IsLegacyDonationProvider(provider), provider)
	}
	for _, provider := range []string{"epay:stripe", "epay:../epay", "epay:", "epay:direct_link"} {
		assert.False(t, IsLegacyDonationProvider(provider), provider)
	}
}

func TestHostedDonationRejectsReceiptReuseAndSeparatesReviewAndTestMode(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	makeOrder := func(provider, env string, review bool) (*PaymentOrder, DonationProof) {
		id := uuid.NewString()
		ref := "D6" + strings.ReplaceAll(id, "-", "")
		o := &PaymentOrder{ID: id, CreatorKey: uuid.NewString(), UserID: 1, ModelID: 42, Provider: provider, Purpose: PaymentPurposeDonation, Environment: env, ProviderReference: ref, AmountUSD: "12.00", PayCurrency: "USD", PayAmount: "12.00", GatewayBinding: "test-merchant", ReviewRequired: review, CheckoutURL: "https://example.invalid"}
		require.NoError(t, InsertLegacyPaymentOrder(o, map[string]string{"trade_no": ref}))
		require.NoError(t, CompletePaymentOrderCreation(o))
		return o, DonationProof{Reference: ref, Provider: provider, Environment: env, Currency: "USD", Amount: "12", Binding: o.GatewayBinding, Receipt: "txn-1"}
	}
	for _, provider := range []string{"direct_link", "shopier"} {
		o, p := makeOrder(provider, "production", true)
		require.ErrorIs(t, ConfirmHostedDonation(p), ErrLegacyDonationBinding)
		stored, err := FindPaymentOrder(o.ID, 1)
		require.NoError(t, err)
		assert.True(t, stored.ReviewRequired)
		assert.Equal(t, "pending", stored.Status)
		assert.Equal(t, "0", stored.AccountedUSD)
	}
	for _, provider := range []string{"waffo", "waffo_pancake", "paypal", "iyzico", "shopify", "creem:0123456789abcdef0123456789abcdef"} {
		o, p := makeOrder(provider, "production", false)
		_, err := FindPaymentOrder(o.ID, 2)
		require.Error(t, err)
		for _, change := range []func(*DonationProof){func(v *DonationProof) { v.Binding = "different" }, func(v *DonationProof) { v.Environment = "sandbox" }, func(v *DonationProof) { v.Amount = "11.99" }, func(v *DonationProof) { v.Currency = "EUR" }, func(v *DonationProof) { v.Provider = "other" }, func(v *DonationProof) { v.Receipt = "" }} {
			v := p
			change(&v)
			require.ErrorIs(t, ConfirmHostedDonation(v), ErrLegacyDonationBinding)
		}
		for range 2 {
			require.NoError(t, ConfirmHostedDonation(p))
		}
		stored, err := FindPaymentOrder(o.ID, 1)
		require.NoError(t, err)
		assert.Equal(t, "12.00", stored.AccountedUSD)
		assert.Equal(t, 42, stored.ModelID)
		assert.Empty(t, stored.CheckoutURL)
		assert.Zero(t, stored.CreditedQuota)
		_, reused := makeOrder(provider, "production", false)
		require.ErrorIs(t, ConfirmHostedDonation(reused), ErrPaymentConflict)
		p.Receipt = "duplicate"
		require.ErrorIs(t, ConfirmHostedDonation(p), ErrPaymentConflict)
	}
	o, p := makeOrder("paypal", "sandbox", false)
	require.NoError(t, ConfirmHostedDonation(p))
	stored, err := FindPaymentOrder(o.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "paid", stored.Status)
	assert.Equal(t, "0", stored.AccountedUSD)
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota)
}

func seedLegacyDonationOrder(t *testing.T, provider, reference, amountUSD, payAmount, environment string) *PaymentOrder {
	t.Helper()
	order := &PaymentOrder{
		ID: uuid.NewString(), CreatorKey: uuid.NewString(), UserID: 1,
		Purpose: PaymentPurposeDonation, ModelID: 42, Provider: provider,
		Environment: environment, AmountUSD: amountUSD, QuotaPerUSD: "500000",
		ProviderReference: reference, PayAmount: payAmount, GatewayBinding: common.Sha256([]byte("session")),
	}
	require.NoError(t, InsertLegacyPaymentOrder(order, map[string]string{"trade_no": reference}))
	require.NoError(t, CompletePaymentOrderCreation(order))
	return order
}

func TestEPayDonationCallbackSettlesWithoutWalletCreditAndReplays(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&TopUp{}))
	reference := "DONUSR1EPAY"
	topUp := &TopUp{UserId: 1, TradeNo: reference, Money: 73, PaymentMethod: "alipay", PaymentProvider: PaymentProviderEpay, Purpose: PaymentPurposeDonation, ModelID: 42, Status: "pending"}
	require.NoError(t, db.Create(topUp).Error)
	order := seedLegacyDonationOrder(t, "epay:alipay", reference, "10.00", "73.00", "production")

	already, err := RechargeEpayDonation(reference, "alipay", "73.00", order.GatewayBinding, "receipt", "127.0.0.1")
	require.NoError(t, err)
	assert.False(t, already)
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota, "donations never create wallet quota")
	reloaded, err := FindPaymentOrder(order.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "paid", reloaded.Status)
	assert.Equal(t, "10.00", reloaded.AccountedUSD)

	already, err = RechargeEpayDonation(reference, "alipay", "73.00", order.GatewayBinding, "receipt", "127.0.0.1")
	require.NoError(t, err)
	assert.True(t, already)
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota)
}

func TestEPayDonationRejectsMismatchedPaidAmount(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&TopUp{}))
	reference := "DONUSR1MISMATCH"
	require.NoError(t, db.Create(&TopUp{UserId: 1, TradeNo: reference, Money: 73, PaymentMethod: "alipay", PaymentProvider: PaymentProviderEpay, Purpose: PaymentPurposeDonation, ModelID: 42, Status: "pending"}).Error)
	order := seedLegacyDonationOrder(t, "epay:alipay", reference, "10.00", "73.00", "production")

	_, err := RechargeEpayDonation(reference, "alipay", "1.00", order.GatewayBinding, "receipt", "127.0.0.1")
	assert.ErrorIs(t, err, ErrLegacyDonationBinding)
	_, err = RechargeEpayDonation(reference, "other", "73.00", order.GatewayBinding, "receipt", "127.0.0.1")
	assert.ErrorIs(t, err, ErrLegacyDonationBinding)
	reloaded, err := FindPaymentOrder(order.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "pending", reloaded.Status)
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota)
}

func TestStripeDonationCannotBeCreditedOrDeletedByWalletOperations(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&TopUp{}))
	for _, reference := range []string{"manual", "automatic", "cleanup"} {
		require.NoError(t, db.Create(&TopUp{UserId: 1, TradeNo: reference, Money: 10, PaymentMethod: PaymentMethodStripe, PaymentProvider: PaymentProviderStripe, Purpose: PaymentPurposeDonation, ModelID: 42, Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp()}).Error)
	}
	assert.Error(t, ManualCompleteTopUp("manual", "127.0.0.1"))
	assert.Error(t, Recharge("automatic", "cus_demo", "127.0.0.1"))
	_, total, err := GetUserTopUps(1, &common.PageInfo{})
	require.NoError(t, err)
	assert.Zero(t, total)
	deleted, err := CleanupStaleTopUps(1, common.GetTimestamp()+1)
	require.NoError(t, err)
	assert.Zero(t, deleted)
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota)
}

func TestStripeDonationCallbackVerifiesExactCentsAndDoesNotCredit(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&TopUp{}))
	reference := "don_ref_stripe"
	require.NoError(t, db.Create(&TopUp{UserId: 1, TradeNo: reference, Money: 10, PaymentMethod: PaymentMethodStripe, PaymentProvider: PaymentProviderStripe, Purpose: PaymentPurposeDonation, ModelID: 42, Status: "pending"}).Error)
	order := seedLegacyDonationOrder(t, PaymentProviderStripe, reference, "10.00", "10.00", "production")

	_, err := RechargeStripeDonation(reference, "cus_fixture", 999, "usd", "production", "session", "127.0.0.1")
	assert.ErrorIs(t, err, ErrLegacyDonationBinding)
	_, err = RechargeStripeDonation(reference, "cus_fixture", 1000, "usd", "production", "session", "127.0.0.1")
	require.NoError(t, err)
	reloaded, err := FindPaymentOrder(order.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "paid", reloaded.Status)
	assert.Equal(t, "10.00", reloaded.AccountedUSD)
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota)
}

func TestCryptoDonationApprovalSettlesDonationWithoutTopUpOrQuota(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&CryptoDeposit{}, &TopUp{}))
	deposit := &CryptoDeposit{UserId: 1, Username: "donor", Network: "TRC20", Address: "T-address", Amount: 10, AmountUSD: "10.00", ModelID: 42}
	require.NoError(t, CreateCryptoDonationForRequest(deposit, uuid.NewString()))
	_, err := ApproveCryptoDeposit(deposit.Id, "admin", "127.0.0.1")
	require.Error(t, err, "review must verify an actual TxID")
	_, err = SubmitCryptoTxHash(1, deposit.Id, "fixture-tx", "")
	require.NoError(t, err)

	approved, err := ApproveCryptoDeposit(deposit.Id, "admin", "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, CryptoDepositStatusApproved, approved.Status)
	var order PaymentOrder
	require.NoError(t, db.Where("provider_reference = ?", deposit.TradeNo).First(&order).Error)
	assert.Equal(t, PaymentPurposeDonation, order.Purpose)
	assert.Equal(t, "paid", order.Status)
	assert.Equal(t, "10.00", order.AccountedUSD)
	var topUps int64
	require.NoError(t, db.Model(&TopUp{}).Count(&topUps).Error)
	assert.Zero(t, topUps, "manual crypto donation approval must not create a wallet TopUp")
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota)
}

func TestCryptoDonationTransferCannotChangeOwnerOrBeClaimedTwice(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&CryptoDeposit{}, &TopUp{}))
	first := &CryptoDeposit{UserId: 1, ModelID: 42, AmountUSD: "10.00", Network: "TEST", Address: "fixture"}
	second := &CryptoDeposit{UserId: 2, ModelID: 42, AmountUSD: "10.00", Network: "TEST", Address: "fixture"}
	for _, item := range []*CryptoDeposit{first, second} {
		require.NoError(t, CreateCryptoDonationForRequest(item, uuid.NewString()))
	}
	_, err := SubmitCryptoTxHash(2, first.Id, "tx-1", "")
	require.Error(t, err)
	for range 2 {
		_, err = SubmitCryptoTxHash(1, first.Id, " tx-1 ", "sender")
		require.NoError(t, err)
	}
	_, err = SubmitCryptoTxHash(1, first.Id, "tx-2", "sender")
	assert.Error(t, err)
	_, err = SubmitCryptoTxHash(2, second.Id, "tx-1", "")
	assert.Error(t, err)
	_, err = RejectCryptoDeposit(first.Id, "incorrect")
	require.NoError(t, err)
	_, err = SubmitCryptoTxHash(1, first.Id, "tx-3", "")
	assert.Error(t, err)
	_, err = SubmitCryptoTxHash(2, second.Id, "tx-1", "")
	require.NoError(t, err)
	_, err = ApproveCryptoDeposit(second.Id, "admin", "127.0.0.1")
	require.NoError(t, err)
	_, err = SubmitCryptoTxHash(2, second.Id, "tx-4", "")
	assert.Error(t, err)
	var orders []PaymentOrder
	require.NoError(t, db.Order("user_id").Find(&orders).Error)
	require.Len(t, orders, 2)
	assert.Equal(t, "cancelled", orders[0].Status)
	assert.Equal(t, "paid", orders[1].Status)
}

func TestCryptoDonationRejectionRollsBackOnWrongOrder(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&CryptoDeposit{}))
	d := &CryptoDeposit{UserId: 1, ModelID: 42, AmountUSD: "10.00", Network: "TEST", Address: "fixture"}
	require.NoError(t, CreateCryptoDonationForRequest(d, uuid.NewString()))
	require.NoError(t, db.Model(&PaymentOrder{}).Where("provider_reference = ?", d.TradeNo).Update("user_id", 2).Error)
	_, err := RejectCryptoDeposit(d.Id, "incorrect")
	assert.Error(t, err)
	var order PaymentOrder
	require.NoError(t, db.First(&order).Error)
	assert.Equal(t, "pending", order.Status)
	require.NoError(t, db.First(d, d.Id).Error)
	assert.Equal(t, CryptoDepositStatusPending, d.Status)
}
