package setting

import (
	"errors"
	"github.com/shopspring/decimal"
	"regexp"
)

var paymentUSDPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,6})(\.[0-9]{1,2})?$`)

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
