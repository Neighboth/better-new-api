package service

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// A free initial group can defer funding until after prompt-backend activation.
// Funding authorization and redemption settlement must still use the captured
// visible-model contract, not the mutable routing or provider identity.
func TestLateTieredBillingKeepsVisibleModelFundingContract(t *testing.T) {
	for _, tc := range []struct {
		name, source, poolModels, packageMode, packageModels string
		denied                                               bool
	}{
		{"wallet", BillingSourceWallet, "visible", "whitelist", "visible", false},
		{"tokens", BillingSourceTokens, "visible", "whitelist", "visible", false},
		{"requests", BillingSourceRequests, "visible", "whitelist", "visible", false},
		{"subscription", BillingSourceSubscription, "visible", "", "", false},
		{"captured alias", BillingSourceWallet, "visible", "whitelist", "client-alias", false},
		{"backend pool cannot authorize visible model", BillingSourceWallet, "backend", "", "", true},
		{"backend package cannot authorize visible model", BillingSourceWallet, "visible", "whitelist", "backend", true},
		{"blacklisted client alias remains blocked", BillingSourceWallet, "visible", "blacklist", "client-alias", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			oldDB := model.DB
			oldBatch, oldRedis, oldCache := common.BatchUpdateEnabled, common.RedisEnabled, common.MemoryCacheEnabled
			model.DB = db
			common.BatchUpdateEnabled, common.RedisEnabled, common.MemoryCacheEnabled = false, false, false
			common.OptionMapRWMutex.Lock()
			oldOptions := common.OptionMap
			common.OptionMap = map[string]string{
				"EnableBillingRequests": "false", "EnableBillingTokens": "false",
				"EnableBillingSubscription": "false", "EnableBillingWallet": "false",
			}
			poolSuffix := map[string]string{BillingSourceWallet: "Wallet", BillingSourceTokens: "Tokens", BillingSourceRequests: "Requests", BillingSourceSubscription: "Subscription"}[tc.source]
			common.OptionMap["EnableBilling"+poolSuffix] = "true"
			common.OptionMap["BillingPoolModelFilterMode"+poolSuffix] = "whitelist"
			common.OptionMap["BillingPoolModels"+poolSuffix] = tc.poolModels
			common.OptionMapRWMutex.Unlock()
			t.Cleanup(func() {
				model.DB = oldDB
				common.BatchUpdateEnabled, common.RedisEnabled, common.MemoryCacheEnabled = oldBatch, oldRedis, oldCache
				common.OptionMapRWMutex.Lock()
				common.OptionMap = oldOptions
				common.OptionMapRWMutex.Unlock()
				require.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserBalancePackage{}, &model.UserSubscription{}, &model.SubscriptionPlan{}, &model.SubscriptionPreConsumeRecord{}))
			user := &model.User{Username: "funding-contract", AffCode: "funding-contract", Quota: 100, TokensBalance: 100, RequestsBalance: 100}
			require.NoError(t, db.Create(user).Error)
			poolType := map[string]int{BillingSourceWallet: 0, BillingSourceTokens: 2, BillingSourceRequests: 1}[tc.source]
			pkg := &model.UserBalancePackage{UserId: user.Id, Type: poolType, InitialAmount: 100, RemainingAmount: 100, ModelFilterMode: tc.packageMode, Models: tc.packageModels}
			if tc.packageMode != "" {
				require.NoError(t, db.Create(pkg).Error)
			}
			var sub model.UserSubscription
			if tc.source == BillingSourceSubscription {
				plan := &model.SubscriptionPlan{Title: "funding contract", TotalAmount: 100, QuotaResetPeriod: "never"}
				require.NoError(t, db.Create(plan).Error)
				model.InvalidateSubscriptionPlanCache(plan.Id)
				t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
				sub = model.UserSubscription{UserId: user.Id, PlanId: plan.Id, AmountTotal: 100, Status: "active", StartTime: time.Now().Unix(), EndTime: time.Now().Add(time.Hour).Unix()}
				require.NoError(t, db.Create(&sub).Error)
			}
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{
				UserId: user.Id, IsPlayground: true, ForcePreConsume: true, RequestId: "late-tiered-funding",
				OriginModelName: "backend", RequestedModelName: "visible",
				ChannelMeta:      &relaycommon.ChannelMeta{UpstreamModelName: "provider-model"},
				BillingModelName: "visible", BillingMode: "tiered_expr", BillingModelAliases: []string{"client-alias"},
				UserSetting: dto.UserSetting{BillingPriority: []string{tc.source}},
				TieredBillingSnapshot: &billingexpr.BillingSnapshot{
					BillingMode: "tiered_expr", ExprString: `tier("base", p)`, ExprHash: billingexpr.ExprHashString(`tier("base", p)`),
					GroupRatio: 0, EstimatedQuotaBeforeGroup: 100, QuotaPerUnit: 1_000_000,
				},
				PriceData: types.PriceData{FreeModel: true, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
			}
			apiErr := PrepareTieredBillingForSelectedGroup(ctx, info)
			charge := 0
			if tc.denied {
				require.NotNil(t, apiErr)
				assert.Nil(t, info.Billing)
			} else {
				require.Nil(t, apiErr)
				require.NotNil(t, info.Billing)
				assert.Equal(t, tc.source, info.BillingSource)
				// Neither later fallback routing nor mutation of the original alias
				// slice may change the redemption ledger's authorized candidates.
				info.OriginModelName, info.RequestedModelName, info.UpstreamModelName = "next-backend", "next-client", "next-provider"
				info.BillingModelAliases[0] = "next-alias"
				ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 30})
				require.True(t, ok)
				require.Equal(t, 30, quota)
				require.NoError(t, info.Billing.Settle(quota))
				charge = quota
				if tc.source == BillingSourceRequests {
					charge = 1
				}
				other := GenerateTextOtherInfo(ctx, info, 1, 1, 1, 0, 0, 0, 0)
				InjectTieredBillingInfo(other, info, result)
				assert.Equal(t, "visible", other["billing_model"])
				assert.Equal(t, "tiered_expr", other["billing_mode"])
				assert.Equal(t, tc.source, other["billing_source"])
			}
			require.NoError(t, db.First(user, user.Id).Error)
			wantWallet, wantTokens, wantRequests := 100, int64(100), 100
			switch tc.source {
			case BillingSourceWallet:
				wantWallet -= charge
			case BillingSourceTokens:
				wantTokens -= int64(charge)
			case BillingSourceRequests:
				wantRequests -= charge
			case BillingSourceSubscription:
				require.NoError(t, db.First(&sub, sub.Id).Error)
				assert.EqualValues(t, charge, sub.AmountUsed)
			}
			assert.Equal(t, wantWallet, user.Quota)
			assert.Equal(t, wantTokens, user.TokensBalance)
			assert.Equal(t, wantRequests, user.RequestsBalance)
			if tc.packageMode != "" {
				require.NoError(t, db.First(pkg, pkg.Id).Error)
				assert.EqualValues(t, 100-charge, pkg.RemainingAmount, "authorization and deduction must agree on the immutable model aliases")
			}
		})
	}
}
