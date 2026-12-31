package model

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Hosted donations have no wallet or subscription row. The reference is a
// compact UUID (PayTR accepts only alphanumeric merchant order IDs).
func HostedDonation(reference string) (*PaymentOrder, error) {
	if !strings.HasPrefix(reference, "D6") || len(reference) != 34 {
		return nil, ErrLegacyDonationBinding
	}
	id, err := uuid.Parse(reference[2:])
	if err != nil {
		return nil, ErrLegacyDonationBinding
	}
	var o PaymentOrder
	err = DB.Where("id = ? AND purpose = ? AND provider_reference = ?", id.String(), PaymentPurposeDonation, reference).First(&o).Error
	if err != nil {
		return nil, err
	}
	if o.ModelID <= 0 || o.UserID <= 0 || o.ProviderReference != reference || o.CreditedQuota != 0 {
		return nil, ErrLegacyDonationBinding
	}
	return &o, nil
}

// Only the authenticated gateway handler may construct this proof. The
// settlement transaction checks it against the immutable order, even on replay.
type DonationProof struct {
	Reference, Provider, Environment, Currency, Amount, Receipt, Binding string
}

func ConfirmHostedDonation(proof DonationProof) error {
	o, err := HostedDonation(proof.Reference)
	if err != nil {
		return err
	}
	if o.Provider != proof.Provider || o.Environment != proof.Environment || o.PayCurrency != proof.Currency || o.GatewayBinding != proof.Binding || proof.Receipt == "" || o.ReviewRequired || (o.Status != "pending" && o.Status != "paid") {
		return ErrLegacyDonationBinding
	}
	quoted, err := ParsePaymentDecimal(o.PayAmount)
	if err != nil || !quoted.IsPositive() {
		return ErrLegacyDonationBinding
	}
	paid, err := ParsePaymentDecimal(proof.Amount)
	if err != nil || !paid.Equal(quoted) {
		return ErrLegacyDonationBinding
	}
	return ApplyPaymentEvent(PaymentEvent{OrderID: o.ID, Provider: o.Provider, Environment: o.Environment, Reference: o.ProviderReference, Status: "paid", Final: true, ReceivedUSD: o.AmountUSD, ReceiptID: common.Sha256([]byte(o.Provider + ":" + o.Environment + ":" + proof.Receipt)), DonationOnly: true})
}

// A signed expiration or payment failure retires both Stripe records in the
// same transaction, so recovery cannot offer a dead checkout or undo payment.
func EndStripeDonation(reference, environment, sessionID, status string) error {
	if status != common.TopUpStatusFailed && status != common.TopUpStatusExpired {
		return ErrPaymentConflict
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var row TopUp
		if err := lockForUpdate(tx).Where("trade_no = ? AND payment_provider = ? AND purpose = ?", reference, PaymentProviderStripe, PaymentPurposeDonation).First(&row).Error; err != nil {
			return err
		}
		o, err := lockLegacyDonationOrderTx(tx, &row)
		if err != nil {
			return err
		}
		if o.Provider != PaymentProviderStripe || o.Environment != environment || sessionID == "" || o.GatewayBinding != common.Sha256([]byte(sessionID)) {
			return ErrLegacyDonationBinding
		}
		if row.Status != common.TopUpStatusPending || o.Status != "pending" {
			return nil
		}
		result := tx.Model(o).Where("revision = ? AND status = ?", o.Revision, "pending").Updates(map[string]any{"status": status, "revision": o.Revision + 1, "updated_at": common.GetTimestamp()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPaymentConflict
		}
		return tx.Model(&row).Updates(map[string]any{"status": status, "complete_time": common.GetTimestamp()}).Error
	})
}
