package model

import (
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupVerifiedPaymentDB(t *testing.T) *gorm.DB {
	t.Helper()
	t.Setenv("CRYPTO_SECRET", "local-payment-fixture-encryption-key-32-characters")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&PaymentGatewayConfig{}, &PaymentOrder{}, &PaymentReceipt{}, &ModelDonation{}, &Model{}, &User{}))
	previous, redis := DB, common.RedisEnabled
	DB, common.RedisEnabled = db, false
	t.Cleanup(func() { DB, common.RedisEnabled = previous, redis; _ = sqlDB.Close() })
	require.NoError(t, db.Create(&User{Id: 1, Username: "local-payer", AffCode: "local-payer", Status: common.UserStatusEnabled, Quota: 100}).Error)
	return db
}

func seedVerifiedOrder(t *testing.T, purpose, environment string) *PaymentOrder {
	t.Helper()
	config := setting.DefaultPaymentGateway(setting.GatewayNOWPayments)
	config.Sandbox = environment == "sandbox"
	order := &PaymentOrder{ID: uuid.NewString(), CreatorKey: uuid.NewString(), UserID: 1, Purpose: purpose, ModelID: 42, Provider: config.Provider, Environment: environment, AmountUSD: "10.00", QuotaPerUSD: "100", ProviderReference: "1234", PayCurrency: "trx", PayAmount: "15", PayAddress: "local-address"}
	require.NoError(t, InsertPaymentOrder(order, config))
	require.NoError(t, CompletePaymentOrderCreation(order))
	return order
}

func TestVerifiedPaymentCumulativeSettlementCapsCreditAndPinsPaidState(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	order := seedVerifiedOrder(t, PaymentPurposeWallet, "production")
	event := PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: order.Environment, Reference: order.ProviderReference, Status: "partially_paid", ReceivedUSD: "4.999"}
	require.NoError(t, ApplyPaymentEvent(event))
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota, "non-final observations cannot credit")
	event.Final = true
	require.NoError(t, ApplyPaymentEvent(event))
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 599, user.Quota, "fractional cents round down")
	event.ReceivedUSD, event.Status = "12", "finished"
	require.NoError(t, ApplyPaymentEvent(event))
	require.NoError(t, ApplyPaymentEvent(event))
	event.Final, event.Status, event.ReceivedUSD = false, "waiting", "0"
	require.NoError(t, ApplyPaymentEvent(event))
	reloaded, err := FindPaymentOrder(order.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "paid", reloaded.Status)
	assert.Equal(t, "10.00", reloaded.AccountedUSD)
	assert.Equal(t, "12", reloaded.ReceivedUSD)
	assert.True(t, reloaded.ReviewRequired)
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 1100, user.Quota)
	event.Refund, event.Status = true, "refunded"
	require.NoError(t, ApplyPaymentEvent(event))
	event.Refund, event.Final, event.ReceivedUSD = false, true, "20"
	require.NoError(t, ApplyPaymentEvent(event))
	reloaded, err = FindPaymentOrder(order.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "refund_review", reloaded.Status)
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 1100, user.Quota, "refunds require review, never a second grant or unsafe automatic debit")
}

func TestVerifiedPaymentDonationAndSandboxNeverCreditWallet(t *testing.T) {
	for _, tc := range []struct{ purpose, environment, accounted string }{{PaymentPurposeDonation, "production", "10.00"}, {PaymentPurposeDonation, "sandbox", "0"}, {PaymentPurposeWallet, "sandbox", "0"}} {
		t.Run(tc.purpose+"_"+tc.environment, func(t *testing.T) {
			db := setupVerifiedPaymentDB(t)
			order := seedVerifiedOrder(t, tc.purpose, tc.environment)
			require.NoError(t, ApplyPaymentEvent(PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: order.Environment, Reference: order.ProviderReference, Status: "finished", ReceivedUSD: "10", Final: true}))
			row, err := FindPaymentOrder(order.ID, 1)
			require.NoError(t, err)
			assert.Equal(t, tc.accounted, row.AccountedUSD)
			assert.Zero(t, row.CreditedQuota)
			assert.Equal(t, "paid", row.Status)
			var user User
			require.NoError(t, db.First(&user, 1).Error)
			assert.Equal(t, 100, user.Quota)
		})
	}
}

func TestVerifiedPaymentMultiConnectionReplayAndReceiptRaceNeverDoubleCredit(t *testing.T) {
	for _, scenario := range []string{"cumulative replay", "distinct receipts", "receipt reused across orders"} {
		t.Run(scenario, func(t *testing.T) {
			setupVerifiedPaymentDB(t)
			db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ledger.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(2)
			t.Cleanup(func() { _ = sqlDB.Close() })
			DB = db
			require.NoError(t, db.AutoMigrate(&PaymentOrder{}, &PaymentReceipt{}, &User{}))
			require.NoError(t, db.Create(&User{Id: 1, Username: "concurrent-payer", AffCode: "concurrent-payer", Status: common.UserStatusEnabled, Quota: 100}).Error)
			order := seedVerifiedOrder(t, PaymentPurposeWallet, "production")
			first := PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: order.Environment, Reference: order.ProviderReference, Status: "finished", ReceivedUSD: "10", Final: true}
			second := first
			expectedQuota := 1100
			if scenario != "cumulative replay" {
				first.ReceivedUSD, first.ReceiptID = "5", "first-receipt"
				second = first
				if scenario == "distinct receipts" {
					second.ReceiptID = "second-receipt"
				} else {
					second.OrderID = seedVerifiedOrder(t, PaymentPurposeWallet, "production").ID
					expectedQuota = 600
				}
			}
			// Both transactions must read before either writes. This barrier cannot
			// complete on a one-connection pool and deterministically exercises the
			// SQLite no-FOR-UPDATE branch rather than serialized goroutines.
			var reads atomic.Int32
			ready := make(chan struct{})
			require.NoError(t, db.Callback().Query().After("gorm:query").Register("payment-race", func(query *gorm.DB) {
				if query.Statement.Table != "payment_orders" {
					return
				}
				n := reads.Add(1)
				if n == 2 {
					close(ready)
				}
				if n <= 2 {
					<-ready
				}
			}))
			type result struct {
				event PaymentEvent
				err   error
			}
			results := make(chan result, 2)
			for _, event := range []PaymentEvent{first, second} {
				go func(event PaymentEvent) { results <- result{event, ApplyPaymentEvent(event)} }(event)
			}
			one, two := <-results, <-results
			require.True(t, one.err == nil || two.err == nil, "at least one callback must commit")
			assert.GreaterOrEqual(t, sqlDB.Stats().OpenConnections, 2)
			// SQLite may reject a competing write. The HTTP handler must return
			// non-2xx then; delivery retry, not an unsafe partial success, completes it.
			for _, outcome := range []result{one, two} {
				retryErr := ApplyPaymentEvent(outcome.event)
				if scenario == "receipt reused across orders" && outcome.err != nil {
					assert.ErrorIs(t, retryErr, ErrPaymentConflict)
				} else {
					require.NoError(t, retryErr)
				}
			}
			var user User
			require.NoError(t, db.First(&user, 1).Error)
			assert.Equal(t, expectedQuota, user.Quota)
			var orders []PaymentOrder
			require.NoError(t, db.Find(&orders).Error)
			credited := 0
			for _, row := range orders {
				credited += row.CreditedQuota
			}
			assert.Equal(t, expectedQuota-100, credited, "transaction rollback must include both quota and ledger")
		})
	}
}

func TestVerifiedPaymentNonfinalObservationCannotInflateFinalCredit(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	order := seedVerifiedOrder(t, PaymentPurposeWallet, "production")
	event := PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: order.Environment, Reference: order.ProviderReference, Status: "confirming", ReceivedUSD: "12"}
	require.NoError(t, ApplyPaymentEvent(event))
	event.Final, event.Status, event.ReceivedUSD = true, "finished", "5"
	require.NoError(t, ApplyPaymentEvent(event))
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 600, user.Quota, "only the final authenticated amount may settle")
}

func TestVerifiedPaymentReceiptCannotBeReusedOrChangedAcrossOrders(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	first := seedVerifiedOrder(t, PaymentPurposeWallet, "production")
	second := seedVerifiedOrder(t, PaymentPurposeWallet, "production")
	event := PaymentEvent{OrderID: first.ID, Provider: first.Provider, Environment: first.Environment, Reference: first.ProviderReference, Status: "confirmed", ReceivedUSD: "5", ReceiptID: "local-transaction", Final: true}
	require.NoError(t, ApplyPaymentEvent(event))
	require.NoError(t, ApplyPaymentEvent(event))
	event.ReceivedUSD = "6"
	assert.ErrorIs(t, ApplyPaymentEvent(event), ErrPaymentConflict)
	event.OrderID, event.ReceivedUSD = second.ID, "5"
	assert.ErrorIs(t, ApplyPaymentEvent(event), ErrPaymentConflict)
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 600, user.Quota)
	var count int64
	require.NoError(t, db.Model(&PaymentReceipt{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestVerifiedPaymentBindingAndOwnerFailuresLeaveAccountingUnchanged(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	order := seedVerifiedOrder(t, PaymentPurposeWallet, "production")
	base := PaymentEvent{OrderID: order.ID, Provider: order.Provider, Environment: order.Environment, Reference: order.ProviderReference, Status: "finished", ReceivedUSD: "10", Final: true}
	for _, change := range []func(*PaymentEvent){func(e *PaymentEvent) { e.Provider = "epayvista" }, func(e *PaymentEvent) { e.Environment = "sandbox" }, func(e *PaymentEvent) { e.Reference = "other" }, func(e *PaymentEvent) { e.ReceivedUSD = "-1" }, func(e *PaymentEvent) { e.ReceivedUSD = "1e100" }} {
		event := base
		change(&event)
		assert.Error(t, ApplyPaymentEvent(event))
	}
	_, err := FindPaymentOrder(order.ID, 2)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	var user User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 100, user.Quota)
}

func TestVerifiedPaymentEncryptedSettingsPreserveSeparateCredentials(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	config := setting.DefaultPaymentGateway(setting.GatewayNOWPayments)
	config.Production = setting.PaymentGatewayProfile{APIKey: "local-production-key", CallbackSecret: "local-production-secret"}
	config.Test = setting.PaymentGatewayProfile{APIKey: "local-test-key", CallbackSecret: "local-test-secret"}
	require.NoError(t, SavePaymentGatewaySettings(config))
	var row PaymentGatewayConfig
	require.NoError(t, db.First(&row).Error)
	assert.NotContains(t, row.Envelope, "local-production")
	assert.NotContains(t, row.Envelope, "local-test")
	redacted := config.Redacted()
	require.NoError(t, SavePaymentGatewaySettings(redacted))
	loaded, err := GetPaymentGatewaySettings(config.Provider)
	require.NoError(t, err)
	assert.Equal(t, config.Production.APIKey, loaded.Production.APIKey)
	assert.Equal(t, config.Test.CallbackSecret, loaded.Test.CallbackSecret)
	redacted.Test.ClearCredentials = true
	require.NoError(t, SavePaymentGatewaySettings(redacted))
	loaded, err = GetPaymentGatewaySettings(config.Provider)
	require.NoError(t, err)
	assert.Empty(t, loaded.Test.APIKey)
	assert.Equal(t, config.Production.APIKey, loaded.Production.APIKey)
	_, err = common.OpenPaymentSecret("gateway:epayvista", row.Envelope)
	assert.Error(t, err, "ciphertext must be bound to its provider row")
}

func TestVerifiedPaymentAvailabilityFollowsConfiguredEnvironmentWithoutEnableToggle(t *testing.T) {
	setupVerifiedPaymentDB(t)
	config := setting.DefaultPaymentGateway(setting.GatewayNOWPayments)
	config.Production = setting.PaymentGatewayProfile{
		APIKey: "production-key", CallbackSecret: "production-webhook-secret",
		CallbackOrigin: "https://merchant.example", PayCurrency: "usdttrc20", OutcomeCurrency: "usdttrc20",
	}
	// The legacy enabled field cannot keep a complete configuration unavailable.
	require.NoError(t, SavePaymentGatewaySettings(config))
	loaded, err := GetPaymentGatewaySettings(config.Provider)
	require.NoError(t, err)
	assert.True(t, loaded.Enabled)

	// Switching to an incomplete sandbox saves a draft without using live keys.
	loaded.Sandbox = true
	require.NoError(t, SavePaymentGatewaySettings(loaded.Redacted()))
	loaded, err = GetPaymentGatewaySettings(config.Provider)
	require.NoError(t, err)
	assert.False(t, loaded.Enabled)
	assert.Equal(t, "production-key", loaded.Production.APIKey)

	loaded.Test = setting.PaymentGatewayProfile{
		APIKey: "sandbox-key", CallbackSecret: "sandbox-webhook-secret",
		CallbackOrigin: "https://sandbox.example", PayCurrency: "usdttrc20", OutcomeCurrency: "usdttrc20", TestCase: "success",
	}
	require.NoError(t, SavePaymentGatewaySettings(loaded))
	loaded, err = GetPaymentGatewaySettings(config.Provider)
	require.NoError(t, err)
	assert.True(t, loaded.Enabled)

	redacted := loaded.Redacted()
	redacted.Test.ClearCredentials = true
	require.NoError(t, SavePaymentGatewaySettings(redacted))
	loaded, err = GetPaymentGatewaySettings(config.Provider)
	require.NoError(t, err)
	assert.False(t, loaded.Enabled)
	assert.Empty(t, loaded.Test.APIKey)
	assert.Equal(t, "production-key", loaded.Production.APIKey)
}

func TestVerifiedPaymentDonationRejectsFakeModelAndUnselectedProvider(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.Create(&Model{Id: 42, ModelName: "donation-fixture", Status: 1}).Error)
	assert.Error(t, SaveModelDonation(999, true, []string{"nowpayments"}))
	assert.Error(t, SaveModelDonation(42, true, nil))
	assert.Error(t, SaveModelDonation(42, true, []string{"cryptonow"}))
	assert.Error(t, SaveModelDonation(42, true, []string{"nowpayments"}), "disabled providers cannot be selected")
	require.NoError(t, db.Create(&ModelDonation{ModelID: 42, Enabled: true, Providers: `["nowpayments"]`}).Error)
	assert.NoError(t, ValidateDonationModel(42, "nowpayments"))
	assert.Error(t, ValidateDonationModel(42, "paygate"))
	assert.Error(t, ValidateDonationModel(999, "nowpayments"))
	require.NoError(t, db.Model(&Model{}).Where("id = ?", 42).Update("status", 0).Error)
	assert.Error(t, ValidateDonationModel(42, "nowpayments"))
}

func TestVerifiedPaymentDisablingDonationPreservesHistoricalInactiveSelection(t *testing.T) {
	db := setupVerifiedPaymentDB(t)
	require.NoError(t, db.Create(&Model{Id: 42, ModelName: "historical-donation", Status: 1}).Error)
	require.NoError(t, db.Create(&ModelDonation{ModelID: 42, Enabled: true, Providers: `["nowpayments"]`}).Error)
	require.NoError(t, SaveModelDonation(42, false, []string{"nowpayments"}))
	row, providers, err := GetModelDonation(42)
	require.NoError(t, err)
	assert.False(t, row.Enabled)
	assert.Equal(t, []string{"nowpayments"}, providers)
	assert.Error(t, SaveModelDonation(42, false, []string{"epayvista"}), "do not add a new inactive historical selection")
}
