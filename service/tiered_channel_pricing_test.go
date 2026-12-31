package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTieredSelectedChannelUpdatesEstimateWithoutGroupChange(t *testing.T) {
	billing := &recordingBillingSettler{preConsumedQuota: 288}
	info := &relaycommon.RelayInfo{
		Billing: billing,
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode: "tiered_expr", GroupRatio: 1,
			EstimatedQuotaBeforeGroup: 288, EstimatedQuotaAfterGroup: 288,
		},
		PriceData: types.PriceData{GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
	}
	for _, test := range []struct {
		multiplier float64
		want       int
	}{{0.5, 144}, {1.5, 432}, {1, 288}} {
		info.PriceData.AddOtherRatio("channel_discount", test.multiplier)
		require.Nil(t, PrepareTieredBillingForSelectedGroup(nil, info))
		assert.Equal(t, test.want, info.TieredBillingSnapshot.EstimatedQuotaAfterGroup)
	}
	assert.Equal(t, []int{144, 432, 288}, billing.reserveTargets)
	assert.Equal(t, 432, info.FinalPreConsumedQuota, "cheaper attempts are refunded only at settlement")
}

func TestTieredChannelMultiplierPrecedesRoundingAndSaturation(t *testing.T) {
	for _, test := range []struct {
		name, expr string
		multiplier float64
		want       int
		clamped    bool
	}{
		{"fractional quota", `tier("base", p * 1.49)`, 2, 3, false},
		{"discount avoids intermediate saturation", `tier("base", p * 3000000000)`, 0.5, 1_500_000_000, false},
		{"markup records final saturation", `tier("base", p * 1500000000)`, 2, common.MaxQuota, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{TieredBillingSnapshot: &billingexpr.BillingSnapshot{
				BillingMode: "tiered_expr", ExprString: test.expr,
				ExprHash: billingexpr.ExprHashString(test.expr), GroupRatio: 1, QuotaPerUnit: 1_000_000,
			}}
			info.PriceData.AddOtherRatio("channel_discount", test.multiplier)
			ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 1})
			require.True(t, ok)
			require.NotNil(t, result)
			assert.Equal(t, test.want, quota)
			assert.Equal(t, test.want, result.ActualQuotaAfterGroup)
			assert.Equal(t, test.clamped, info.QuotaClamp != nil)
		})
	}
}

func TestTieredChannelMultiplierDoesNotDiscountIndependentToolSurcharge(t *testing.T) {
	info := &relaycommon.RelayInfo{TieredBillingSnapshot: &billingexpr.BillingSnapshot{
		BillingMode: "tiered_expr", ExprString: cacheExpr, ExprHash: billingexpr.ExprHashString(cacheExpr), GroupRatio: 1, QuotaPerUnit: 1_000_000,
	}}
	info.PriceData.AddOtherRatio("channel_discount", 0.5)
	ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 72, C: 12, CR: 20, CC: 8})
	require.True(t, ok)
	require.NotNil(t, result)
	assert.Equal(t, 144, quota)
	summary := textQuotaSummary{ToolCallSurchargeQuota: decimal.NewFromInt(100)}
	assert.Equal(t, 244, composeTieredTextQuota(info, summary, quota, result))
}
