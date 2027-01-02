package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"strconv"
	"strings"
)

var ErrPaymentUnavailable = errors.New("payment provider unavailable")
var ErrPaymentInvalid = errors.New("invalid payment request")

type PaymentProviderInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon,omitempty"`
	Description string `json:"description,omitempty"`
	Environment string `json:"environment"`
	Currency    string `json:"currency"`
	PayCurrency string `json:"pay_currency"`
	Network     string `json:"network"`
	MinimumUSD  string `json:"minimum_usd"`
	MaximumUSD  string `json:"maximum_usd"`
	Available   bool   `json:"available"`
	CheckoutURL string `json:"checkout_url,omitempty"`
}

// PaymentMinimumUSD matches wallet checkout: an explicit method minimum
// replaces the site default, while a provider's hard floor still applies.
func PaymentMinimumUSD(slug string, configured decimal.Decimal) decimal.Decimal {
	minimum := configured
	if !minimum.IsPositive() {
		minimum = decimal.NewFromInt(int64(operation_setting.MinTopUp))
	}
	for _, method := range operation_setting.PayMethods {
		if !strings.EqualFold(strings.TrimSpace(method["type"]), slug) {
			continue
		}
		if value, err := model.ParsePaymentDecimal(strings.TrimSpace(method["min_topup"])); err == nil {
			minimum = value
			break
		}
	}
	return decimal.Max(configured, minimum, decimal.New(1, -2)).RoundCeil(2)
}

type PaymentOrderRequest struct {
	GuestKey  string `json:"-"`
	Email     string `json:"email,omitempty"`
	Provider  string `json:"provider"`
	Purpose   string `json:"purpose"`
	ModelID   int    `json:"model_id"`
	AmountUSD string `json:"amount_usd"`
	RequestID string `json:"request_id"`
}

func FindVerifiedPaymentByRequest(userID int, requestID string) (*model.PaymentOrder, error) {
	parsed, err := uuid.Parse(requestID)
	if err != nil || userID <= 0 {
		return nil, ErrPaymentInvalid
	}
	digest := sha256.Sum256([]byte(strconv.Itoa(userID) + ":" + parsed.String()))
	var order model.PaymentOrder
	err = model.DB.Where("creator_key = ? AND user_id = ?", hex.EncodeToString(digest[:]), userID).First(&order).Error
	return &order, err
}
