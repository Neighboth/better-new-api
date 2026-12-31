package model

import (
	"errors"
	"regexp"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	PaymentPurposeWallet   = "wallet_topup"
	PaymentPurposeDonation = "model_donation"
)

// Quote, owner, purpose and environment are write-once. Never use legacy topup
// approval APIs for these orders. Secrets are authenticated against the local ID.
type PaymentOrder struct {
	ID                   string            `gorm:"primaryKey;size:36" json:"id"`
	CreatorKey           string            `gorm:"size:64;uniqueIndex" json:"-"`
	UserID               int               `gorm:"index;not null" json:"-"`
	Purpose              string            `gorm:"size:24;not null" json:"purpose"`
	ModelID              int               `gorm:"index" json:"model_id"`
	Provider             string            `gorm:"size:64;index;not null" json:"provider"`
	Environment          string            `gorm:"size:16;not null" json:"environment"`
	AmountUSD            string            `gorm:"size:40;not null" json:"amount_usd"`
	QuotaPerUSD          string            `gorm:"size:40;not null" json:"-"`
	PayCurrency          string            `gorm:"size:40" json:"pay_currency"`
	Network              string            `gorm:"size:40" json:"network"`
	PayAmount            string            `gorm:"size:80" json:"pay_amount"`
	PayAddress           string            `gorm:"size:256" json:"pay_address"`
	PayExtraID           string            `gorm:"size:256" json:"pay_extra_id,omitempty"`
	ProviderReference    string            `gorm:"size:128;index" json:"-"`
	GatewayBinding       string            `gorm:"size:64" json:"-"`
	CheckoutURL          string            `gorm:"type:text" json:"checkout_url,omitempty"`
	CheckoutParamsJSON   string            `gorm:"type:text" json:"-"`
	CheckoutParams       map[string]string `gorm:"-" json:"checkout_params,omitempty"`
	VerificationEnvelope string            `gorm:"type:text;not null" json:"-"`
	Status               string            `gorm:"size:32;not null" json:"status"`
	ProviderStatus       string            `gorm:"size:40" json:"provider_status"`
	ReceivedUSD          string            `gorm:"size:80" json:"received_usd"`
	AccountedUSD         string            `gorm:"size:40" json:"accounted_usd"`
	CreditedQuota        int               `json:"-"`
	ReviewRequired       bool              `json:"review_required"`
	Revision             int64             `json:"-"`
	CreatedAt            int64             `json:"created_at"`
	UpdatedAt            int64             `json:"updated_at"`
}

// A transaction hash is unique across orders, not merely within one order.
type PaymentReceipt struct {
	ID        string `gorm:"primaryKey;size:64"`
	OrderID   string `gorm:"size:36;index;not null"`
	AmountUSD string `gorm:"size:80;not null"`
}

var ErrPaymentConflict = errors.New("payment order conflict")
var paymentDecimalPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,12})(\.[0-9]{1,24})?$`)

func ParsePaymentDecimal(value string) (decimal.Decimal, error) {
	if !paymentDecimalPattern.MatchString(value) {
		return decimal.Zero, errors.New("invalid payment decimal")
	}
	return decimal.NewFromString(value)
}

func InsertPaymentOrder(order *PaymentOrder, config setting.PaymentGatewaySettings) error {
	if order.UserID <= 0 || (order.Purpose != PaymentPurposeWallet && order.Purpose != PaymentPurposeDonation) || order.Provider != config.Provider || order.Environment != config.Environment() {
		return ErrPaymentConflict
	}
	if _, err := setting.ParsePaymentUSD(order.AmountUSD); err != nil {
		return err
	}
	body, err := common.Marshal(config)
	if err != nil {
		return err
	}
	order.VerificationEnvelope, err = common.SealPaymentSecret("order:"+order.ID, body)
	if err != nil {
		return err
	}
	order.Status, order.ReceivedUSD, order.AccountedUSD = "creating", "0", "0"
	order.CreatedAt, order.UpdatedAt = common.GetTimestamp(), common.GetTimestamp()
	return DB.Create(order).Error
}

// InsertLegacyPaymentOrder records a donation paid through an existing wallet
// gateway. The legacy TopUp/CryptoDeposit row remains the gateway-specific order;
// this PaymentOrder is the owner-scoped, purpose-bound donation ledger/read model.
func InsertLegacyPaymentOrder(order *PaymentOrder, binding any) error {
	if order.UserID <= 0 || order.Purpose != PaymentPurposeDonation || order.ModelID <= 0 || order.Provider == "" || order.Environment == "" {
		return ErrPaymentConflict
	}
	if _, err := ParsePaymentDecimal(order.AmountUSD); err != nil {
		return err
	}
	body, err := common.Marshal(binding)
	if err != nil {
		return err
	}
	envelope, err := common.SealPaymentSecret("legacy-order:"+order.ID, body)
	if err != nil {
		return err
	}
	order.VerificationEnvelope = envelope
	order.Status, order.ReceivedUSD, order.AccountedUSD = "creating", "0", "0"
	order.CreatedAt, order.UpdatedAt = common.GetTimestamp(), common.GetTimestamp()
	return DB.Create(order).Error
}

func PaymentOrderConfig(order *PaymentOrder) (setting.PaymentGatewaySettings, error) {
	var config setting.PaymentGatewaySettings
	body, err := common.OpenPaymentSecret("order:"+order.ID, order.VerificationEnvelope)
	if err != nil {
		return config, err
	}
	err = common.Unmarshal(body, &config)
	if config.Provider != order.Provider || config.Environment() != order.Environment {
		return config, ErrPaymentConflict
	}
	return config, err
}

func FindPaymentOrder(id string, userID int) (*PaymentOrder, error) {
	var order PaymentOrder
	q := DB.Where("id = ?", id)
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if err := q.First(&order).Error; err != nil {
		return &order, err
	}
	order.HydrateCheckoutParams()
	return &order, nil
}

func (order *PaymentOrder) HydrateCheckoutParams() {
	if order.Status != "pending" && IsLegacyDonationProvider(order.Provider) {
		order.CheckoutURL, order.CheckoutParams = "", nil
		return
	}
	if order.CheckoutParamsJSON == "" {
		return
	}
	var params map[string]string
	if err := common.UnmarshalJsonStr(order.CheckoutParamsJSON, &params); err == nil {
		order.CheckoutParams = params
	}
}

func FindPaymentOrderByReference(provider, environment, reference string) (*PaymentOrder, error) {
	var order PaymentOrder
	err := DB.Where("provider = ? AND environment = ? AND provider_reference = ?", provider, environment, reference).First(&order).Error
	return &order, err
}

func CompletePaymentOrderCreation(order *PaymentOrder) error {
	result := DB.Model(&PaymentOrder{}).Where("id = ? AND status = ?", order.ID, "creating").Updates(map[string]interface{}{
		"gateway_binding": order.GatewayBinding, "review_required": order.ReviewRequired,
		"provider_reference": order.ProviderReference, "pay_currency": order.PayCurrency, "network": order.Network,
		"pay_amount": order.PayAmount, "pay_address": order.PayAddress, "pay_extra_id": order.PayExtraID,
		"checkout_url": order.CheckoutURL, "checkout_params_json": order.CheckoutParamsJSON, "status": "pending", "updated_at": common.GetTimestamp(),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrPaymentConflict
	}
	order.Status = "pending"
	return nil
}

// PaymentEvent is produced ONLY after provider authentication and binding checks.
// Cumulative receipts may grow, but never roll back already-accounted money.
type PaymentEvent struct {
	OrderID, Provider, Environment, Reference string
	Status, ReceivedUSD, ReceiptID            string
	Final, Refund, Review                     bool
	DonationOnly                              bool
}

func ApplyPaymentEvent(event PaymentEvent) error {
	var credited, owner int
	err := DB.Transaction(func(tx *gorm.DB) error {
		var order PaymentOrder
		if err := lockForUpdate(tx).Where("id = ?", event.OrderID).First(&order).Error; err != nil {
			return err
		}
		if order.Provider != event.Provider || order.Environment != event.Environment || order.ProviderReference != event.Reference || order.Status == "creating" {
			return ErrPaymentConflict
		}
		if event.DonationOnly && (order.Purpose != PaymentPurposeDonation || order.ReviewRequired || (order.Status != "pending" && order.Status != "paid")) {
			return ErrPaymentConflict
		}
		quote, err := setting.ParsePaymentUSD(order.AmountUSD)
		if err != nil {
			return err
		}
		oldReceipt, err := ParsePaymentDecimal(order.ReceivedUSD)
		if err != nil {
			return err
		}
		received, err := ParsePaymentDecimal(event.ReceivedUSD)
		if err != nil {
			return err
		}
		if event.ReceiptID != "" {
			var receipt PaymentReceipt
			err := tx.Where("id = ?", event.ReceiptID).First(&receipt).Error
			if err == nil {
				if receipt.OrderID != order.ID || receipt.AmountUSD != received.String() {
					return ErrPaymentConflict
				}
				if event.DonationOnly && order.Status == "paid" {
					return nil
				}
				received = oldReceipt
			} else if errors.Is(err, gorm.ErrRecordNotFound) {
				if event.DonationOnly && order.Status == "paid" {
					return ErrPaymentConflict
				}
				if err := tx.Create(&PaymentReceipt{ID: event.ReceiptID, OrderID: order.ID, AmountUSD: received.String()}).Error; err != nil {
					return err
				}
				received = oldReceipt.Add(received)
			} else {
				return err
			}
		}
		settledReceipt := received
		if received.LessThan(oldReceipt) {
			received = oldReceipt
		}
		accounted, err := ParsePaymentDecimal(order.AccountedUSD)
		if err != nil {
			return err
		}
		target := accounted
		if event.Final && !event.Refund && order.Status != "refund_review" {
			target = decimal.Min(quote, settledReceipt).Truncate(2)
		}
		if target.LessThan(accounted) {
			target = accounted
		}
		updates := map[string]interface{}{
			"received_usd": received.String(), "provider_status": event.Status, "updated_at": common.GetTimestamp(),
			"revision": order.Revision + 1, "review_required": order.ReviewRequired || event.Refund || event.Review || received.GreaterThan(quote) || (event.Final && settledReceipt.LessThan(quote)),
		}
		status := event.Status
		if event.Final && target.LessThan(quote) {
			status = "partially_paid"
		}
		if order.Status == "paid" || accounted.GreaterThanOrEqual(quote) || (event.Final && target.GreaterThanOrEqual(quote)) {
			status = "paid"
		}
		if event.Refund {
			status = "refund_review"
		}
		if order.Status == "refund_review" {
			status = "refund_review"
		}
		updates["status"] = status
		if order.Environment == "sandbox" {
			// Testnet callbacks can never create real spendable quota or donations.
			updates["accounted_usd"] = "0"
		} else if target.GreaterThan(accounted) {
			updates["accounted_usd"] = target.StringFixed(2)
			if order.Purpose == PaymentPurposeWallet {
				rate, err := ParsePaymentDecimal(order.QuotaPerUSD)
				if err != nil || !rate.IsPositive() {
					return ErrInvalidTopUpQuota
				}
				totalQuota, err := common.QuotaFromDecimalStrict(target.Mul(rate))
				if err != nil {
					return err
				}
				credited = totalQuota - order.CreditedQuota
				if credited < 0 {
					return ErrInvalidTopUpQuota
				}
				if credited > 0 {
					if err := creditTopUpQuota(tx, order.UserID, credited, nil); err != nil {
						return err
					}
				}
				updates["credited_quota"] = totalQuota
			} else if order.Purpose != PaymentPurposeDonation {
				return ErrPaymentConflict
			}
		}
		result := tx.Model(&PaymentOrder{}).Where("id = ? AND revision = ?", order.ID, order.Revision).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPaymentConflict
		}
		owner = order.UserID
		return nil
	})
	if err == nil && credited > 0 {
		syncCreditUserQuotaCache(owner, credited, "verified payment")
	}
	return err
}
