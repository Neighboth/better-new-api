package service

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/bytedance/gopkg/util/gopool"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type TokenDetails struct {
	TextTokens  int
	AudioTokens int
}

type QuotaInfo struct {
	InputDetails           TokenDetails
	OutputDetails          TokenDetails
	ModelName              string
	UsePrice               bool
	ModelPrice             float64
	ModelRatio             float64
	GroupRatio             float64
	UseTimeSeconds         int64
	BillingDurationSeconds float64
	BillingCharacters      int
}

func hasCustomModelRatio(modelName string, currentRatio float64) bool {
	defaultRatio, exists := ratio_setting.GetDefaultModelRatioMap()[modelName]
	if !exists {
		return true
	}
	return currentRatio != defaultRatio
}

func calculateAudioQuota(info QuotaInfo) (int, *common.QuotaClamp) {
	billingMode := billing_setting.GetBillingMode(info.ModelName)
	durationSeconds := float64(info.UseTimeSeconds)
	if info.BillingDurationSeconds > 0 && !math.IsNaN(info.BillingDurationSeconds) && !math.IsInf(info.BillingDurationSeconds, 0) {
		// Audio duration is media time, not the maximum video-task duration.
		// The final quota conversion saturates and audits unrepresentable costs.
		durationSeconds = info.BillingDurationSeconds
	}
	if info.UsePrice {
		modelPrice := decimal.NewFromFloat(info.ModelPrice)
		quotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
		groupRatio := decimal.NewFromFloat(info.GroupRatio)

		durationMultiplier := decimal.NewFromInt(1)
		switch billingMode {
		case billing_setting.BillingModeDurationSecond:
			seconds := math.Max(1, durationSeconds)
			durationMultiplier = decimal.NewFromFloat(seconds)
		case billing_setting.BillingModeDurationMinute:
			minutes := math.Max(1.0/60.0, durationSeconds/60.0)
			durationMultiplier = decimal.NewFromFloat(minutes)
		case billing_setting.BillingModeDurationHour:
			hours := math.Max(1.0/3600.0, durationSeconds/3600.0)
			durationMultiplier = decimal.NewFromFloat(hours)
		case billing_setting.BillingModeCharacters:
			characters := math.Min(float64(max(info.BillingCharacters, 0)), float64(math.MaxInt32))
			durationMultiplier = decimal.NewFromFloat(characters / 1_000_000)
		}

		quota := modelPrice.Mul(durationMultiplier).Mul(quotaPerUnit).Mul(groupRatio)
		return common.QuotaFromDecimalChecked(quota)
	}

	completionRatio := decimal.NewFromFloat(ratio_setting.GetCompletionRatio(info.ModelName))
	audioRatio := decimal.NewFromFloat(ratio_setting.GetAudioRatio(info.ModelName))
	audioCompletionRatio := decimal.NewFromFloat(ratio_setting.GetAudioCompletionRatio(info.ModelName))

	groupRatio := decimal.NewFromFloat(info.GroupRatio)
	modelRatio := decimal.NewFromFloat(info.ModelRatio)
	ratio := groupRatio.Mul(modelRatio)

	inputTextTokens := decimal.NewFromInt(int64(info.InputDetails.TextTokens))
	outputTextTokens := decimal.NewFromInt(int64(info.OutputDetails.TextTokens))
	inputAudioTokens := decimal.NewFromInt(int64(info.InputDetails.AudioTokens))
	outputAudioTokens := decimal.NewFromInt(int64(info.OutputDetails.AudioTokens))

	quota := decimal.Zero
	switch billingMode {
	case billing_setting.BillingModeInputOnly:
		quota = quota.Add(inputTextTokens)
		quota = quota.Add(inputAudioTokens.Mul(audioRatio))
	case billing_setting.BillingModeOutputOnly:
		quota = quota.Add(outputTextTokens.Mul(completionRatio))
		quota = quota.Add(outputAudioTokens.Mul(audioRatio).Mul(audioCompletionRatio))
	case billing_setting.BillingModeCharacters:
		characters := math.Min(float64(max(info.BillingCharacters, 0)), float64(math.MaxInt32))
		quota = decimal.NewFromFloat(characters)
	case billing_setting.BillingModeDurationSecond:
		seconds := math.Max(1, durationSeconds)
		quota = decimal.NewFromFloat(seconds).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	case billing_setting.BillingModeDurationMinute:
		minutes := math.Max(1.0/60.0, durationSeconds/60.0)
		quota = decimal.NewFromFloat(minutes).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	case billing_setting.BillingModeDurationHour:
		hours := math.Max(1.0/3600.0, durationSeconds/3600.0)
		quota = decimal.NewFromFloat(hours).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	default:
		quota = quota.Add(inputTextTokens)
		quota = quota.Add(outputTextTokens.Mul(completionRatio))
		quota = quota.Add(inputAudioTokens.Mul(audioRatio))
		quota = quota.Add(outputAudioTokens.Mul(audioRatio).Mul(audioCompletionRatio))
	}

	quota = quota.Mul(ratio)

	// If ratio is not zero and quota is less than or equal to zero, set quota to 1
	if !ratio.IsZero() && quota.LessThanOrEqual(decimal.Zero) {
		quota = decimal.NewFromInt(1)
	}

	return common.QuotaFromDecimalChecked(quota)
}

func PreWssConsumeQuota(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.RealtimeUsage) error {
	if relayInfo.UsePrice {
		return nil
	}
	modelName := relayInfo.OriginModelName
	textInputTokens := usage.InputTokenDetails.TextTokens
	textOutTokens := usage.OutputTokenDetails.TextTokens
	audioInputTokens := usage.InputTokenDetails.AudioTokens
	audioOutTokens := usage.OutputTokenDetails.AudioTokens
	groupRatio := ratio_setting.GetGroupRatio(relayInfo.UsingGroup)
	modelRatio, _, _ := ratio_setting.GetModelRatio(modelName)

	autoGroup, exists := common.GetContextKey(ctx, constant.ContextKeyAutoGroup)
	if exists {
		groupRatio = ratio_setting.GetGroupRatio(autoGroup.(string))
		logger.LogDebug(ctx, "final group ratio: %f", groupRatio)
		relayInfo.UsingGroup = autoGroup.(string)
	}

	actualGroupRatio := groupRatio
	userGroupRatio, ok := ratio_setting.GetGroupGroupRatio(relayInfo.UserGroup, relayInfo.UsingGroup)
	if ok {
		actualGroupRatio = userGroupRatio
	}

	quotaInfo := QuotaInfo{
		InputDetails: TokenDetails{
			TextTokens:  textInputTokens,
			AudioTokens: audioInputTokens,
		},
		OutputDetails: TokenDetails{
			TextTokens:  textOutTokens,
			AudioTokens: audioOutTokens,
		},
		ModelName:  modelName,
		UsePrice:   relayInfo.UsePrice,
		ModelRatio: modelRatio,
		GroupRatio: actualGroupRatio,
	}

	quota, clamp := calculateAudioQuota(quotaInfo)
	noteQuotaClamp(relayInfo, clamp)

	// Realtime turns are part of the same billing session. Reserve the
	// cumulative amount, rather than independently charging each turn and
	// then charging it again at the final settlement.
	previous := ctx.GetInt("wallet_realtime_reserved_quota")
	if quota < 0 || previous < 0 || quota > common.MaxQuota-previous {
		return fmt.Errorf("realtime quota exceeds supported range")
	}
	total := previous + quota
	if relayInfo.Billing != nil {
		if err := relayInfo.Billing.Reserve(total); err != nil {
			return err
		}
	} else {
		userQuota, err := model.GetUserQuota(relayInfo.UserId, false)
		if err != nil {
			return err
		}
		token, err := model.GetTokenByKey(strings.TrimPrefix(relayInfo.TokenKey, "sk-"), false)
		if err != nil {
			return err
		}
		if userQuota < quota {
			return fmt.Errorf("user quota is not enough, user quota: %s, need quota: %s", logger.FormatQuota(userQuota), logger.FormatQuota(quota))
		}
		if !token.UnlimitedQuota && token.RemainQuota < quota {
			return fmt.Errorf("token quota is not enough, token remain quota: %s, need quota: %s", logger.FormatQuota(token.RemainQuota), logger.FormatQuota(quota))
		}
		sequence := ctx.GetInt("wallet_realtime_event_sequence") + 1
		ctx.Set("wallet_realtime_event_sequence", sequence)
		_, err = postConsumeQuotaWithHold(relayInfo, quota, 0, false, ctx.GetString(common.WalletTransferHoldContextKey), fmt.Sprintf("realtime-%d", sequence))
		if err != nil {
			ctx.Set(common.WalletTransferHoldRetainContextKey, true)
			return err
		}
		if relayInfo.FinalPreConsumedQuota > common.MaxQuota-quota {
			ctx.Set(common.WalletTransferHoldRetainContextKey, true)
			return fmt.Errorf("realtime pre-consumed quota exceeds supported range")
		}
		relayInfo.FinalPreConsumedQuota += quota
	}
	ctx.Set("wallet_realtime_reserved_quota", total)
	logger.LogInfo(ctx, "realtime streaming consume quota success, quota: "+fmt.Sprintf("%d", quota))
	return nil
}

func PostWssConsumeQuota(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, modelName string,
	usage *dto.RealtimeUsage, extraContent string) {
	if usage != nil {
		recordWindowUsage(ctx, &dto.Usage{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, TotalTokens: usage.TotalTokens})
	}
	if ctx != nil && common.GetContextKeyBool(ctx, constant.ContextKeyFreeInternalRequest) {
		return
	}

	var tieredResult *billingexpr.TieredResult
	tieredOk, tieredQuota, tieredRes := TryTieredSettle(relayInfo, billingexpr.TokenParams{
		P:   float64(usage.InputTokens),
		C:   float64(usage.OutputTokens),
		Len: float64(usage.InputTokens),
	})
	if tieredOk {
		tieredResult = tieredRes
	}

	useTimeSeconds := time.Now().Unix() - relayInfo.StartTime.Unix()
	textInputTokens := usage.InputTokenDetails.TextTokens
	textOutTokens := usage.OutputTokenDetails.TextTokens

	audioInputTokens := usage.InputTokenDetails.AudioTokens
	audioOutTokens := usage.OutputTokenDetails.AudioTokens

	tokenName := ctx.GetString("token_name")
	completionRatio := decimal.NewFromFloat(ratio_setting.GetCompletionRatio(modelName))
	audioRatio := decimal.NewFromFloat(ratio_setting.GetAudioRatio(relayInfo.OriginModelName))
	audioCompletionRatio := decimal.NewFromFloat(ratio_setting.GetAudioCompletionRatio(modelName))

	modelRatio := relayInfo.PriceData.ModelRatio
	groupRatio := relayInfo.PriceData.GroupRatioInfo.GroupRatio
	modelPrice := relayInfo.PriceData.ModelPrice
	usePrice := relayInfo.PriceData.UsePrice

	quotaInfo := QuotaInfo{
		InputDetails: TokenDetails{
			TextTokens:  textInputTokens,
			AudioTokens: audioInputTokens,
		},
		OutputDetails: TokenDetails{
			TextTokens:  textOutTokens,
			AudioTokens: audioOutTokens,
		},
		ModelName:  modelName,
		UsePrice:   usePrice,
		ModelRatio: modelRatio,
		GroupRatio: groupRatio,
	}

	quota, clamp := calculateAudioQuota(quotaInfo)
	noteQuotaClamp(relayInfo, clamp)
	if tieredOk {
		quota = tieredQuota
	}

	totalTokens := usage.TotalTokens
	var logContent string
	if !usePrice {
		logContent = fmt.Sprintf("模型倍率 %.2f，补全倍率 %.2f，音频倍率 %.2f，音频补全倍率 %.2f，分组倍率 %.2f",
			modelRatio, completionRatio.InexactFloat64(), audioRatio.InexactFloat64(), audioCompletionRatio.InexactFloat64(), groupRatio)
	} else {
		logContent = fmt.Sprintf("模型价格 %.2f，分组倍率 %.2f", modelPrice, groupRatio)
	}

	if ctx.GetBool(common.WalletTransferHoldRetainContextKey) {
		// A previous realtime adjustment may have committed without an
		// acknowledgement. Do not issue another, potentially duplicate debit.
		logger.LogError(ctx, "realtime billing requires reconciliation; final settlement skipped")
	} else if err := SettleBilling(ctx, relayInfo, quota); err != nil {
		logger.LogError(ctx, "error settling billing: "+err.Error())
	}

	// record all the consume log even if quota is 0
	if totalTokens == 0 {
		// in this case, must be some error happened
		// we cannot just return, because we may have to return the pre-consumed quota
		quota = 0
		logContent += "（可能是上游超时）"
		logger.LogError(ctx, fmt.Sprintf("total tokens is 0, cannot consume quota, userId %d, channelId %d, "+
			"tokenId %d, model %s， pre-consumed quota %d", relayInfo.UserId, relayInfo.ChannelId, relayInfo.TokenId, modelName, relayInfo.FinalPreConsumedQuota))
	} else {
		userUsedDelta := quota
		if bs, ok := relayInfo.Billing.(*BillingSession); ok {
			if ref := bs.ReferralConsumedQuota(); ref > 0 {
				userUsedDelta = max(0, quota-ref)
			}
		}
		model.UpdateUserUsedQuotaAndRequestCount(relayInfo.UserId, userUsedDelta)
		model.UpdateChannelUsedQuota(relayInfo.ChannelId, quota)
	}

	logModel := relayInfo.RequestedModelName
	if logModel == "" {
		logModel = modelName
	}
	if extraContent != "" {
		logContent += ", " + extraContent
	}
	other := GenerateWssOtherInfo(ctx, relayInfo, usage, modelRatio, groupRatio,
		completionRatio.InexactFloat64(), audioRatio.InexactFloat64(), audioCompletionRatio.InexactFloat64(), modelPrice, relayInfo.PriceData.GroupRatioInfo.GroupSpecialRatio)
	if tieredResult != nil {
		InjectTieredBillingInfo(other, relayInfo, tieredResult)
	}
	attachQuotaSaturation(ctx, relayInfo, other)
	model.RecordConsumeLog(ctx, relayInfo.UserId, model.RecordConsumeLogParams{
		ChannelId:        relayInfo.ChannelId,
		PromptTokens:     usage.InputTokens,
		CompletionTokens: usage.OutputTokens,
		ModelName:        logModel,
		TokenName:        tokenName,
		Quota:            quota,
		Content:          logContent,
		TokenId:          relayInfo.TokenId,
		UseTimeSeconds:   int(useTimeSeconds),
		IsStream:         relayInfo.IsStream,
		Group:            relayInfo.UsingGroup,
		Other:            other,
	})
}

func CalcOpenRouterCacheCreateTokens(usage dto.Usage, priceData types.PriceData) int {
	if priceData.CacheCreationRatio == 1 {
		return 0
	}
	quotaPrice := priceData.ModelRatio / common.QuotaPerUnit
	promptCacheCreatePrice := quotaPrice * priceData.CacheCreationRatio
	promptCacheReadPrice := quotaPrice * priceData.CacheRatio
	completionPrice := quotaPrice * priceData.CompletionRatio

	cost, _ := usage.Cost.(float64)
	totalPromptTokens := float64(usage.PromptTokens)
	completionTokens := float64(usage.CompletionTokens)
	promptCacheReadTokens := float64(usage.PromptTokensDetails.CachedTokens)

	return int(math.Round((cost -
		totalPromptTokens*quotaPrice +
		promptCacheReadTokens*(quotaPrice-promptCacheReadPrice) -
		completionTokens*completionPrice) /
		(promptCacheCreatePrice - quotaPrice)))
}

func PostAudioConsumeQuota(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage, extraContent string) {
	completedAt := time.Now()
	recordWindowUsage(ctx, usage)
	if ctx != nil && common.GetContextKeyBool(ctx, constant.ContextKeyFreeInternalRequest) {
		return
	}
	telemetrySample := perfmetrics.NewRelayUsageSample(relayInfo, usage, completedAt)

	var tieredUsedVars map[string]bool
	if snap := relayInfo.TieredBillingSnapshot; snap != nil {
		tieredUsedVars = billingexpr.UsedVars(snap.ExprString)
	}
	var tieredResult *billingexpr.TieredResult
	tieredOk, tieredQuota, tieredRes := TryTieredSettle(relayInfo, BuildTieredTokenParams(usage, false, tieredUsedVars))
	if tieredOk {
		tieredResult = tieredRes
	}

	useTimeSeconds := time.Now().Unix() - relayInfo.StartTime.Unix()
	textInputTokens := usage.PromptTokensDetails.TextTokens
	textOutTokens := usage.CompletionTokenDetails.TextTokens

	audioInputTokens := usage.PromptTokensDetails.AudioTokens
	audioOutTokens := usage.CompletionTokenDetails.AudioTokens

	tokenName := ctx.GetString("token_name")
	completionRatio := decimal.NewFromFloat(ratio_setting.GetCompletionRatio(relayInfo.OriginModelName))
	audioRatio := decimal.NewFromFloat(ratio_setting.GetAudioRatio(relayInfo.OriginModelName))
	audioCompletionRatio := decimal.NewFromFloat(ratio_setting.GetAudioCompletionRatio(relayInfo.OriginModelName))

	modelRatio := relayInfo.PriceData.ModelRatio
	groupRatio := relayInfo.PriceData.GroupRatioInfo.GroupRatio
	modelPrice := relayInfo.PriceData.ModelPrice
	usePrice := relayInfo.PriceData.UsePrice

	quotaInfo := QuotaInfo{
		InputDetails: TokenDetails{
			TextTokens:  textInputTokens,
			AudioTokens: audioInputTokens,
		},
		OutputDetails: TokenDetails{
			TextTokens:  textOutTokens,
			AudioTokens: audioOutTokens,
		},
		ModelName:              relayInfo.OriginModelName,
		UsePrice:               usePrice,
		ModelPrice:             modelPrice,
		ModelRatio:             modelRatio,
		GroupRatio:             groupRatio,
		UseTimeSeconds:         useTimeSeconds,
		BillingDurationSeconds: relayInfo.BillingDurationSeconds,
		BillingCharacters:      relayInfo.BillingCharacters,
	}

	quota, clamp := calculateAudioQuota(quotaInfo)
	noteQuotaClamp(relayInfo, clamp)
	if tieredOk {
		quota = tieredQuota
	}

	totalTokens := usage.TotalTokens
	var logContent string
	if !usePrice {
		logContent = fmt.Sprintf("模型倍率 %.2f，补全倍率 %.2f，音频倍率 %.2f，音频补全倍率 %.2f，分组倍率 %.2f",
			modelRatio, completionRatio.InexactFloat64(), audioRatio.InexactFloat64(), audioCompletionRatio.InexactFloat64(), groupRatio)
	} else {
		logContent = fmt.Sprintf("模型价格 %.2f，分组倍率 %.2f", modelPrice, groupRatio)
	}

	if err := SettleBilling(ctx, relayInfo, quota); err != nil {
		logger.LogError(ctx, "error settling billing: "+err.Error())
	}

	// record all the consume log even if quota is 0
	if totalTokens == 0 {
		// in this case, must be some error happened
		// we cannot just return, because we may have to return the pre-consumed quota
		quota = 0
		logContent += "（可能是上游超时）"
		logger.LogError(ctx, fmt.Sprintf("total tokens is 0, cannot consume quota, userId %d, channelId %d, "+
			"tokenId %d, model %s， pre-consumed quota %d", relayInfo.UserId, relayInfo.ChannelId, relayInfo.TokenId, relayInfo.OriginModelName, relayInfo.FinalPreConsumedQuota))
	} else {
		userUsedDelta := quota
		if bs, ok := relayInfo.Billing.(*BillingSession); ok {
			if ref := bs.ReferralConsumedQuota(); ref > 0 {
				userUsedDelta = max(0, quota-ref)
			}
		}
		model.UpdateUserUsedQuotaAndRequestCount(relayInfo.UserId, userUsedDelta)
		model.UpdateChannelUsedQuota(relayInfo.ChannelId, quota)
	}

	logModel := relayInfo.RequestedModelName
	if logModel == "" {
		logModel = relayInfo.OriginModelName
	}
	if extraContent != "" {
		logContent += ", " + extraContent
	}
	other := GenerateAudioOtherInfo(ctx, relayInfo, usage, modelRatio, groupRatio,
		completionRatio.InexactFloat64(), audioRatio.InexactFloat64(), audioCompletionRatio.InexactFloat64(), modelPrice, relayInfo.PriceData.GroupRatioInfo.GroupSpecialRatio)
	if tieredResult != nil {
		InjectTieredBillingInfo(other, relayInfo, tieredResult)
	}
	attachQuotaSaturation(ctx, relayInfo, other)
	model.RecordConsumeLog(ctx, relayInfo.UserId, model.RecordConsumeLogParams{
		ChannelId:        relayInfo.ChannelId,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		ModelName:        logModel,
		TokenName:        tokenName,
		Quota:            quota,
		Content:          logContent,
		TokenId:          relayInfo.TokenId,
		UseTimeSeconds:   int(useTimeSeconds),
		IsStream:         relayInfo.IsStream,
		Group:            relayInfo.UsingGroup,
		Other:            other,
	})
	gopool.Go(func() {
		perfmetrics.Record(telemetrySample)
	})
}

var ErrInsufficientTokenQuota = errors.New("token quota is not enough")

func PreConsumeTokenQuota(relayInfo *relaycommon.RelayInfo, quota int) error {
	if quota < 0 {
		return errors.New("quota 不能为负数！")
	}
	if relayInfo.IsPlayground {
		return nil
	}
	// 原子预扣：检查与扣减在同一操作中完成，并发请求不可能同时通过检查后超扣。
	reserved, err := model.TryReserveTokenQuota(relayInfo.TokenId, relayInfo.TokenKey, quota, relayInfo.TokenUnlimited)
	if err != nil {
		return err
	}
	if !reserved {
		remainQuota := 0
		if token, tokenErr := model.GetTokenByKey(relayInfo.TokenKey, false); tokenErr == nil && token != nil {
			remainQuota = token.RemainQuota
		}
		return fmt.Errorf("%w, token remain quota: %s, need quota: %s", ErrInsufficientTokenQuota, logger.FormatQuota(remainQuota), logger.FormatQuota(quota))
	}
	return nil
}

type postConsumeQuotaResult struct {
	FundingApplied bool
	TokenApplied   bool
}

func PostConsumeQuota(relayInfo *relaycommon.RelayInfo, quota int, preConsumedQuota int, sendEmail bool) error {
	_, err := postConsumeQuotaWithResult(relayInfo, quota, preConsumedQuota, sendEmail)
	return err
}

func postConsumeQuotaWithResult(relayInfo *relaycommon.RelayInfo, quota int, preConsumedQuota int, sendEmail bool) (result postConsumeQuotaResult, err error) {
	return postConsumeQuotaWithHold(relayInfo, quota, preConsumedQuota, sendEmail, "", "")
}

func postConsumeQuotaWithHold(relayInfo *relaycommon.RelayInfo, quota int, preConsumedQuota int, sendEmail bool, holdID, eventKey string) (result postConsumeQuotaResult, err error) {
	return postConsumeQuotaWithHoldAndReservation(relayInfo, quota, preConsumedQuota, sendEmail, holdID, eventKey, false)
}

func postConsumeQuotaWithHoldAndReservation(relayInfo *relaycommon.RelayInfo, quota int, preConsumedQuota int, sendEmail bool, holdID, eventKey string, walletReserved bool) (result postConsumeQuotaResult, err error) {

	// 1) Consume from wallet quota OR subscription item
	if walletReserved {
		if relayInfo == nil || relayInfo.BillingSource == BillingSourceSubscription {
			return result, errors.New("invalid wallet reservation funding source")
		}
	} else if relayInfo != nil && relayInfo.BillingSource == BillingSourceSubscription {
		if relayInfo.SubscriptionId == 0 {
			return result, errors.New("subscription id is missing")
		}
		delta := int64(quota)
		if delta != 0 {
			if err := model.PostConsumeUserSubscriptionDelta(relayInfo.SubscriptionId, delta); err != nil {
				return result, err
			}
			relayInfo.SubscriptionPostDelta += delta
		}
	} else {
		// Wallet
		if quota > 0 {
			// The referral balance is spent before the plain wallet balance:
			// it is promotional money that the user did not top up.
			var refTaken int64
			var rErr error
			if refTaken, _, rErr = model.ReserveReferralQuota(relayInfo.UserId, int64(quota)); rErr != nil {
				return result, rErr
			}
			remaining := quota - int(refTaken)
			if holdID != "" && eventKey != "" && !common.BatchUpdateEnabled {
				err = model.ApplyWalletHoldDelta(relayInfo.UserId, holdID, eventKey, -remaining)
			} else if remaining > 0 {
				err = model.DecreaseUserQuota(relayInfo.UserId, remaining, false)
			}
		} else {
			// The legacy path does not know the wallet / referral split, so
			// refunds restore the plain wallet balance. (The referral share
			// of the pre-payment is restored by the session path; in
			// practice this path only runs for free models.)
			if holdID != "" && eventKey != "" && !common.BatchUpdateEnabled {
				err = model.ApplyWalletHoldDelta(relayInfo.UserId, holdID, eventKey, -quota)
			} else {
				err = model.IncreaseUserQuota(relayInfo.UserId, -quota, false)
			}
		}
		if err != nil {
			return result, err
		}
	}
	// Redemption-code balance packages must be consumed on the settled
	// models on every settlement path; otherwise a whitelisted code never
	// leaves its "remaining" balance and the plain wallet pays instead.
	if relayInfo != nil && quota > 0 {
		if deducted, pkgErr := model.DeductUserBalancePackage(relayInfo.UserId, relayInfo.OriginModelName, 0, int64(quota), relayInfo.GetUpstreamModelName(), relayInfo.RequestedModelName); pkgErr != nil {
			common.SysLog(fmt.Sprintf("failed to consume redemption balance package (userId=%d, model=%s): %v",
				relayInfo.UserId, relayInfo.OriginModelName, pkgErr))
		} else if deducted > 0 {
			common.SysLog(fmt.Sprintf("redemption balance package consumed: userId=%d, model=%s, amount=%d",
				relayInfo.UserId, relayInfo.OriginModelName, deducted))
		}
	}

	result.FundingApplied = true

	if !relayInfo.IsPlayground {
		if quota > 0 {
			err = model.DecreaseTokenQuota(relayInfo.TokenId, relayInfo.TokenKey, quota)
		} else {
			err = model.IncreaseTokenQuota(relayInfo.TokenId, relayInfo.TokenKey, -quota)
		}
		if err != nil {
			return result, err
		}
		result.TokenApplied = true
	}

	if sendEmail {
		if (quota + preConsumedQuota) != 0 {
			checkAndSendQuotaNotify(relayInfo, quota, preConsumedQuota)
		}
	}

	return result, nil
}

func checkAndSendQuotaNotify(relayInfo *relaycommon.RelayInfo, quota int, preConsumedQuota int) {
	gopool.Go(func() {
		userSetting := relayInfo.UserSetting
		threshold := common.QuotaRemindThreshold
		if userSetting.QuotaWarningThreshold != 0 {
			threshold = int(userSetting.QuotaWarningThreshold)
		}

		//noMoreQuota := userCache.Quota-(quota+preConsumedQuota) <= 0
		quotaTooLow := false
		consumeQuota := quota + preConsumedQuota
		// The referral balance pays before the wallet, so it counts towards
		// the balance that would trigger the warning.
		available := int64(relayInfo.UserQuota) - int64(consumeQuota)
		if refQuota, refErr := model.GetReferralQuota(relayInfo.UserId); refErr == nil {
			available += refQuota
		}
		if available < int64(threshold) {
			quotaTooLow = true
		}
		if quotaTooLow {
			prompt := "您的额度即将用尽"
			topUpLink := PaymentReturnURL("/wallet")

			// 根据通知方式生成不同的内容格式
			var content string
			var values []interface{}

			notifyType := userSetting.NotifyType
			if notifyType == "" {
				notifyType = dto.NotifyTypeEmail
			}

			if notifyType == dto.NotifyTypeBark {
				// Bark推送使用简短文本，不支持HTML
				content = "{{value}}，剩余额度：{{value}}，请及时充值"
				values = []interface{}{prompt, logger.FormatQuota(relayInfo.UserQuota)}
			} else if notifyType == dto.NotifyTypeGotify {
				content = "{{value}}，当前剩余额度为 {{value}}，请及时充值。"
				values = []interface{}{prompt, logger.FormatQuota(relayInfo.UserQuota)}
			} else {
				// 默认内容格式，适用于Email和Webhook（支持HTML）
				content = "{{value}}，当前剩余额度为 {{value}}，为了不影响您的使用，请及时充值。<br/>充值链接：<a href='{{value}}'>{{value}}</a>"
				values = []interface{}{prompt, logger.FormatQuota(relayInfo.UserQuota), topUpLink, topUpLink}
			}

			err := NotifyUser(relayInfo.UserId, relayInfo.UserEmail, relayInfo.UserSetting, dto.NewNotify(dto.NotifyTypeQuotaExceed, prompt, content, values))
			if err != nil {
				common.SysError(fmt.Sprintf("failed to send quota notify to user %d: %s", relayInfo.UserId, err.Error()))
			}
		}
	})
}

func checkAndSendSubscriptionQuotaNotify(relayInfo *relaycommon.RelayInfo) {
	gopool.Go(func() {
		if relayInfo == nil {
			return
		}
		if relayInfo.SubscriptionId == 0 || relayInfo.SubscriptionAmountTotal <= 0 {
			return
		}

		userSetting := relayInfo.UserSetting
		threshold := common.QuotaRemindThreshold
		if userSetting.QuotaWarningThreshold != 0 {
			threshold = int(userSetting.QuotaWarningThreshold)
		}

		usedAfter := relayInfo.SubscriptionAmountUsedAfterPreConsume + relayInfo.SubscriptionPostDelta
		remaining := relayInfo.SubscriptionAmountTotal - usedAfter
		if remaining >= int64(threshold) {
			return
		}

		prompt := "您的订阅额度即将用尽"
		topUpLink := PaymentReturnURL("/wallet")

		var content string
		var values []interface{}
		notifyType := userSetting.NotifyType
		if notifyType == "" {
			notifyType = dto.NotifyTypeEmail
		}

		if notifyType == dto.NotifyTypeBark {
			content = "{{value}}，剩余额度：{{value}}，请及时充值"
			values = []interface{}{prompt, logger.FormatQuota(int(remaining))}
		} else if notifyType == dto.NotifyTypeGotify {
			content = "{{value}}，当前剩余额度为 {{value}}，请及时充值。"
			values = []interface{}{prompt, logger.FormatQuota(int(remaining))}
		} else {
			content = "{{value}}，当前剩余额度为 {{value}}，为了不影响您的使用，请及时充值。<br/>充值链接：<a href='{{value}}'>{{value}}</a>"
			values = []interface{}{prompt, logger.FormatQuota(int(remaining)), topUpLink, topUpLink}
		}

		if err := NotifyUser(relayInfo.UserId, relayInfo.UserEmail, relayInfo.UserSetting, dto.NewNotify(dto.NotifyTypeQuotaExceed, prompt, content, values)); err != nil {
			common.SysError(fmt.Sprintf("failed to send subscription quota notify to user %d: %s", relayInfo.UserId, err.Error()))
		}
	})
}
