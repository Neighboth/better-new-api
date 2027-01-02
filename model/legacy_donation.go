package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

var ErrLegacyDonationBinding = errors.New("legacy donation binding mismatch")

func lockLegacyDonationOrderTx(tx *gorm.DB, topUp *TopUp) (*PaymentOrder, error) {
	var order PaymentOrder
	if err := lockForUpdate(tx).
		Where("provider_reference = ?", topUp.TradeNo).
		First(&order).Error; err != nil {
		return nil, err
	}
	if order.UserID != topUp.UserId ||
		order.Purpose != PaymentPurposeDonation ||
		order.ModelID != topUp.ModelID ||
		order.ProviderReference != topUp.TradeNo {
		return nil, ErrLegacyDonationBinding
	}
	return &order, nil
}

func settleLegacyDonationOrderTx(tx *gorm.DB, order *PaymentOrder, receivedUSD string) error {
	if order.Status == "paid" {
		return nil
	}
	if order.Status != "pending" {
		return ErrPaymentConflict
	}
	quote, err := ParsePaymentDecimal(order.AmountUSD)
	if err != nil {
		return err
	}
	received, err := ParsePaymentDecimal(receivedUSD)
	if err != nil || !received.IsPositive() {
		return ErrPaymentConflict
	}
	accounted := decimal.Min(quote, received).Truncate(2)
	if order.Environment == "sandbox" {
		accounted = decimal.Zero
	}
	status := "paid"
	review := order.ReviewRequired || !received.Equal(quote)
	if review {
		status = "review_required"
	}
	result := tx.Model(&PaymentOrder{}).
		Where("id = ? AND revision = ?", order.ID, order.Revision).
		Updates(map[string]interface{}{
			"status":          status,
			"provider_status": "success",
			"received_usd":    received.StringFixed(2),
			"accounted_usd":   accounted.StringFixed(2),
			"review_required": review,
			"revision":        order.Revision + 1,
			"updated_at":      common.GetTimestamp(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrPaymentConflict
	}
	return nil
}

func completeLegacyDonationTopUpTx(tx *gorm.DB, topUp *TopUp, actualPaymentMethod string) error {
	if actualPaymentMethod != "" {
		topUp.PaymentMethod = actualPaymentMethod
	}
	topUp.Status = common.TopUpStatusSuccess
	topUp.CompleteTime = common.GetTimestamp()
	return tx.Save(topUp).Error
}

// RechargeEpayDonation settles an authenticated EPay callback for a model
// donation. It deliberately never calls the wallet quota path.
func RechargeEpayDonation(tradeNo, actualPaymentMethod, paidMoney, binding, receiptID, callerIP string) (alreadyDone bool, err error) {
	if tradeNo == "" {
		return false, errors.New("missing payment reference")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}
	var topUp TopUp
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if topUp.PaymentProvider != PaymentProviderEpay || topUp.Purpose != PaymentPurposeDonation {
			return ErrPaymentMethodMismatch
		}
		order, err := lockLegacyDonationOrderTx(tx, &topUp)
		if err != nil {
			return err
		}
		if binding == "" || binding != order.GatewayBinding || order.Environment != "production" || strings.TrimSpace(receiptID) == "" || actualPaymentMethod == "" || actualPaymentMethod != topUp.PaymentMethod || order.Provider != LegacyEPayPrefix+topUp.PaymentMethod {
			return ErrLegacyDonationBinding
		}
		expected, err := ParsePaymentDecimal(order.PayAmount)
		if err != nil || !expected.IsPositive() {
			return ErrLegacyDonationBinding
		}
		paid, err := ParsePaymentDecimal(paidMoney)
		if err != nil || !paid.Equal(expected) {
			return ErrLegacyDonationBinding
		}
		receipt := PaymentReceipt{ID: common.Sha256([]byte("epay:" + binding + ":" + receiptID)), OrderID: order.ID, AmountUSD: order.AmountUSD}
		if topUp.Status == common.TopUpStatusSuccess && order.Status == "paid" {
			if err := tx.Where("id = ? AND order_id = ?", receipt.ID, order.ID).First(&PaymentReceipt{}).Error; err != nil {
				return ErrLegacyDonationBinding
			}
			alreadyDone = true
			return nil
		}
		if topUp.Status != common.TopUpStatusPending || order.Status != "pending" {
			return ErrTopUpStatusInvalid
		}
		if err := tx.Create(&receipt).Error; err != nil {
			return err
		}
		if err := completeLegacyDonationTopUpTx(tx, &topUp, actualPaymentMethod); err != nil {
			return err
		}
		return settleLegacyDonationOrderTx(tx, order, order.AmountUSD)
	})
	if err != nil {
		return false, err
	}
	if alreadyDone {
		return true, nil
	}
	RecordLog(topUp.UserId, LogTypeTopup, fmt.Sprintf("EPay model donation confirmed trade_no=%s model_id=%d money=%.2f caller_ip=%s", topUp.TradeNo, topUp.ModelID, topUp.Money, callerIP))
	return false, nil
}

// RechargeStripeDonation settles a verified Stripe Checkout event without
// crediting wallet quota. Stripe reports the exact USD cent total.
func RechargeStripeDonation(tradeNo string, customerID string, amountTotalCents int64, currency, environment, sessionID, callerIP string) (alreadyDone bool, err error) {
	if tradeNo == "" {
		return false, errors.New("missing payment reference")
	}
	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}
	var topUp TopUp
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(&topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if topUp.PaymentProvider != PaymentProviderStripe || topUp.Purpose != PaymentPurposeDonation {
			return ErrPaymentMethodMismatch
		}
		order, err := lockLegacyDonationOrderTx(tx, &topUp)
		if err != nil {
			return err
		}
		if order.Provider != DonationProviderStripe || topUp.PaymentMethod != PaymentMethodStripe || order.Environment != environment || sessionID == "" || order.GatewayBinding != common.Sha256([]byte(sessionID)) {
			return ErrLegacyDonationBinding
		}
		quote, err := ParsePaymentDecimal(order.AmountUSD)
		if err != nil {
			return err
		}
		expectedCents := quote.Mul(decimal.NewFromInt(100)).IntPart()
		if currency != "usd" || amountTotalCents <= 0 || amountTotalCents != expectedCents {
			return ErrLegacyDonationBinding
		}
		if topUp.Status == common.TopUpStatusSuccess && order.Status == "paid" {
			alreadyDone = true
			return nil
		}
		if topUp.Status != common.TopUpStatusPending || order.Status != "pending" {
			return ErrTopUpStatusInvalid
		}
		if customerID != "" && environment == "production" {
			if err := tx.Model(&User{}).Where("id = ? AND (stripe_customer = '' OR stripe_customer IS NULL)", topUp.UserId).Update("stripe_customer", customerID).Error; err != nil {
				return err
			}
		}
		if err := completeLegacyDonationTopUpTx(tx, &topUp, PaymentMethodStripe); err != nil {
			return err
		}
		return settleLegacyDonationOrderTx(tx, order, order.AmountUSD)
	})
	if err != nil {
		return false, err
	}
	if alreadyDone {
		return true, nil
	}
	RecordLog(topUp.UserId, LogTypeTopup, fmt.Sprintf("Stripe model donation confirmed trade_no=%s model_id=%d amount_usd=%.2f caller_ip=%s", topUp.TradeNo, topUp.ModelID, topUp.Money, callerIP))
	return false, nil
}

func CreateCryptoDonationForRequest(deposit *CryptoDeposit, creatorKey string) error {
	if deposit.UserId < 0 || (deposit.UserId == 0 && len(deposit.GuestKey) != 64) || deposit.ModelID <= 0 || deposit.AmountUSD == "" || creatorKey == "" {
		return ErrLegacyDonationBinding
	}
	amount, err := setting.ParsePaymentUSD(deposit.AmountUSD)
	if err != nil || !amount.IsPositive() {
		return ErrLegacyDonationBinding
	}
	deposit.Purpose = PaymentPurposeDonation
	deposit.AmountUSD = amount.StringFixed(2)
	deposit.Amount = amount.InexactFloat64()
	deposit.Quota = 0
	if deposit.ReferenceCode == "" {
		deposit.ReferenceCode = GenerateCryptoReferenceCode()
	}
	if deposit.TradeNo == "" {
		deposit.TradeNo = fmt.Sprintf("CRYPTO-DON-USR%d-%s-%d", deposit.UserId, common.GetRandomString(6), common.GetTimestamp())
	}
	deposit.Status = CryptoDepositStatusPending
	deposit.CreateTime = common.GetTimestamp()
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(deposit).Error; err != nil {
			return err
		}
		order := &PaymentOrder{
			ID:                uuid.NewString(),
			CreatorKey:        creatorKey,
			UserID:            deposit.UserId,
			GuestKey:          deposit.GuestKey,
			Purpose:           PaymentPurposeDonation,
			ModelID:           deposit.ModelID,
			Provider:          DonationProviderCrypto,
			Environment:       "production",
			AmountUSD:         amount.StringFixed(2),
			QuotaPerUSD:       decimal.NewFromFloat(common.QuotaPerUnit).String(),
			PayCurrency:       "USD",
			Network:           deposit.Network,
			PayAmount:         amount.StringFixed(2),
			PayAddress:        deposit.Address,
			ProviderReference: deposit.TradeNo,
		}
		body, err := common.Marshal(map[string]any{"crypto_deposit_id": deposit.Id, "trade_no": deposit.TradeNo})
		if err != nil {
			return err
		}
		envelope, err := common.SealPaymentSecret("legacy-order:"+order.ID, body)
		if err != nil {
			return err
		}
		order.VerificationEnvelope = envelope
		order.Status = "pending"
		order.ReceivedUSD, order.AccountedUSD = "0", "0"
		order.CreatedAt, order.UpdatedAt = common.GetTimestamp(), common.GetTimestamp()
		return tx.Create(order).Error
	})
	if err == nil {
		return nil
	}
	// A lost response can be replayed, but the original owner, purpose, model,
	// network, destination and amount must all match. The duplicate insert and
	// its temporary deposit have already been rolled back together.
	var order PaymentOrder
	if DB.Where("creator_key = ? AND user_id = ? AND purpose = ? AND provider = ? AND model_id = ?", creatorKey, deposit.UserId, PaymentPurposeDonation, DonationProviderCrypto, deposit.ModelID).First(&order).Error != nil {
		return err
	}
	if order.PayAddress != deposit.Address || order.Network != deposit.Network || order.AmountUSD != amount.StringFixed(2) {
		return ErrLegacyDonationBinding
	}
	var previous CryptoDeposit
	if err := DB.Where("user_id = ? AND trade_no = ? AND purpose = ? AND model_id = ?", deposit.UserId, order.ProviderReference, PaymentPurposeDonation, deposit.ModelID).First(&previous).Error; err != nil {
		return err
	}
	*deposit = previous
	return nil
}

func lockCryptoDonationOrderTx(tx *gorm.DB, deposit *CryptoDeposit) (*PaymentOrder, error) {
	var order PaymentOrder
	if err := lockForUpdate(tx).Where("provider_reference = ? AND provider = ? AND environment = ?", deposit.TradeNo, DonationProviderCrypto, "production").First(&order).Error; err != nil {
		return nil, err
	}
	if order.UserID != deposit.UserId || order.ModelID != deposit.ModelID || order.Purpose != PaymentPurposeDonation ||
		order.AmountUSD != deposit.AmountUSD || order.PayAddress != deposit.Address || order.Network != deposit.Network ||
		order.Status != "pending" || deposit.Quota != 0 {
		return nil, ErrLegacyDonationBinding
	}
	return &order, nil
}

func ApproveCryptoDonationDeposit(depositID int, adminUsername string, callerIP string) (*CryptoDeposit, error) {
	deposit := &CryptoDeposit{}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ?", depositID).First(deposit).Error; err != nil {
			return errors.New("crypto donation not found")
		}
		if deposit.Purpose != PaymentPurposeDonation || strings.TrimSpace(deposit.TxHash) == "" {
			return ErrLegacyDonationBinding
		}
		if deposit.Status != CryptoDepositStatusPending {
			return errors.New("this donation has already been finalized")
		}
		deposit.Status = CryptoDepositStatusApproved
		deposit.CompleteTime = common.GetTimestamp()
		if err := tx.Save(deposit).Error; err != nil {
			return err
		}
		order, err := lockCryptoDonationOrderTx(tx, deposit)
		if err != nil {
			return err
		}
		return settleLegacyDonationOrderTx(tx, order, deposit.AmountUSD)
	})
	if err != nil {
		return nil, err
	}
	RecordLog(deposit.UserId, LogTypeTopup, fmt.Sprintf("Crypto model donation approved id=%d trade_no=%s model_id=%d admin=%s caller_ip=%s", deposit.Id, deposit.TradeNo, deposit.ModelID, adminUsername, callerIP))
	return deposit, nil
}
