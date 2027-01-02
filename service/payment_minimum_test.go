package service

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func TestPaymentMinimumUsesEachMethodInsteadOfHighestMinimum(t *testing.T) {
	methods, siteMin := operation_setting.PayMethods, operation_setting.MinTopUp
	t.Cleanup(func() { operation_setting.PayMethods, operation_setting.MinTopUp = methods, siteMin })
	operation_setting.MinTopUp = 5
	operation_setting.PayMethods = []map[string]string{{"type": "first", "min_topup": "1"}, {"type": "second", "min_topup": "5"}}
	assert.Equal(t, "1.00", PaymentMinimumUSD("first", decimal.Zero).StringFixed(2))
	assert.Equal(t, "5.00", PaymentMinimumUSD("second", decimal.Zero).StringFixed(2))
	assert.Equal(t, "5.00", PaymentMinimumUSD("unspecified", decimal.Zero).StringFixed(2))
	assert.Equal(t, "6.00", PaymentMinimumUSD("first", decimal.NewFromInt(6)).StringFixed(2))
}
