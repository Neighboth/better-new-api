package helper

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func modelPriceNotConfiguredError(modelName string, userId int) error {
	if model.IsAdmin(userId) {
		return fmt.Errorf(
			"模型 %s 的价格未配置。请前往「系统设置 → 运营设置」开启自用模式，或在「系统设置 → 分组与模型定价设置」中为该模型配置价格；"+
				"Model %s price not configured. Go to System Settings → Operation Settings to enable self-use mode, or configure the model price in System Settings → Group & Model Pricing.",
			modelName, modelName,
		)
	}
	return fmt.Errorf(
		"模型 %s 的价格尚未由管理员配置，暂时无法使用，请联系站点管理员开启该模型；"+
			"Model %s has not been priced by the administrator yet. Please contact the site administrator to enable this model.",
		modelName, modelName,
	)
}

// https://docs.claude.com/en/docs/build-with-claude/prompt-caching#1-hour-cache-duration
const claudeCacheCreation1hMultiplier = 6 / 3.75

// defaultTieredPreConsumeMaxTokens is the fallback completion-token estimate
// used for tiered expression pre-consume when the client omits max_tokens, so
// the pre-consumed quota still reflects a plausible output cost in paid groups.
const defaultTieredPreConsumeMaxTokens = 8192

// HandleGroupRatio checks for "auto_group" in the context and updates the group ratio and relayInfo.UsingGroup if present
func HandleGroupRatio(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) hosttypes.GroupRatioInfo {
	groupRatioInfo := hosttypes.GroupRatioInfo{
		GroupRatio:        1.0, // default ratio
		GroupSpecialRatio: -1,
	}

	// check auto group
	autoGroup, exists := ctx.Get("auto_group")
	if exists {
		logger.LogDebug(ctx, "final group: %s", autoGroup)
		relayInfo.UsingGroup = autoGroup.(string)
	}

	// check user group special ratio
	userGroupRatio, ok := ratio_setting.GetGroupGroupRatio(relayInfo.UserGroup, relayInfo.UsingGroup)
	if ok {
		// user group special ratio
		groupRatioInfo.GroupSpecialRatio = userGroupRatio
		groupRatioInfo.GroupRatio = userGroupRatio
		groupRatioInfo.HasSpecialRatio = true
	} else {
		// normal group ratio
		groupRatioInfo.GroupRatio = ratio_setting.GetGroupRatio(relayInfo.UsingGroup)
	}

	return groupRatioInfo
}

func ModelPriceHelper(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta) (hosttypes.PriceData, error) {
	info.BillingModelName = model.PromptModelBillingName(info.OriginModelName)
	info.BillingMode = billing_setting.GetBillingMode(info.BillingModelName)
	info.BillingModelAliases = []string{info.GetUpstreamModelName(), info.RequestedModelName}
	if common.GetContextKeyBool(c, constant.ContextKeyFreeInternalRequest) {
		groupRatioInfo := HandleGroupRatio(c, info)
		priceData := hosttypes.PriceData{
			FreeModel:         true,
			GroupRatioInfo:    groupRatioInfo,
			QuotaToPreConsume: 0,
		}
		info.PriceData = priceData
		return priceData, nil
	}
	modelPrice, usePrice := ratio_setting.GetModelPrice(info.GetBillingModelName(), false)
	if meta != nil {
		info.BillingCharacters = utf8.RuneCountInString(meta.CombineText)
	}
	if info.RelayMode == relayconstant.RelayModeAudioTranscription || info.RelayMode == relayconstant.RelayModeAudioTranslation {
		if duration, err := audioRequestDuration(c); err == nil && duration > 0 {
			info.BillingDurationSeconds = duration
		}
	}

	groupRatioInfo := HandleGroupRatio(c, info)

	// Check if this model uses tiered_expr billing
	if info.BillingMode == billing_setting.BillingModeTieredExpr {
		return modelPriceHelperTiered(c, info, promptTokens, meta, groupRatioInfo)
	}

	var preConsumedQuota int
	var modelRatio float64
	var completionRatio float64
	var cacheRatio float64
	var imageRatio float64
	var cacheCreationRatio float64
	var cacheCreationRatio5m float64
	var cacheCreationRatio1h float64
	var audioRatio float64
	var audioCompletionRatio float64
	var freeModel bool
	if !usePrice {
		preConsumedTokens := common.Max(promptTokens, common.PreConsumedQuota)
		billingMode := info.BillingMode
		if billingMode == billing_setting.BillingModeInputOnly {
			preConsumedTokens = promptTokens
		}
		if meta.MaxTokens != 0 && billingMode != billing_setting.BillingModeInputOnly {
			preConsumedTokens += meta.MaxTokens
		}
		var success bool
		modelRatio, success, _ = ratio_setting.GetModelRatio(info.GetBillingModelName())
		if !success {
			acceptUnsetRatio := info.UserSetting.AcceptUnsetRatioModel || model.IsAdmin(info.UserId) || operation_setting.SelfUseModeEnabled
			if !acceptUnsetRatio {
				modelRatio = 1.0
				success = true
			}
		}
		completionRatio = ratio_setting.GetCompletionRatio(info.GetBillingModelName())
		cacheRatio, _ = ratio_setting.GetCacheRatio(info.GetBillingModelName())
		cacheCreationRatio, _ = ratio_setting.GetCreateCacheRatio(info.GetBillingModelName())
		cacheCreationRatio5m = cacheCreationRatio
		// 固定1h和5min缓存写入价格的比例
		cacheCreationRatio1h = cacheCreationRatio * claudeCacheCreation1hMultiplier
		imageRatio, _ = ratio_setting.GetImageRatio(info.GetBillingModelName())
		audioRatio = ratio_setting.GetAudioRatio(info.GetBillingModelName())
		audioCompletionRatio = ratio_setting.GetAudioCompletionRatio(info.GetBillingModelName())
		ratio := modelRatio * groupRatioInfo.GroupRatio
		quota, err := common.QuotaFromFloatStrict(float64(preConsumedTokens) * ratio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		preConsumedQuota = quota
	} else {
		if meta.ImagePriceRatio != 0 {
			modelPrice = modelPrice * meta.ImagePriceRatio
		}
	}

	// check if free model (price is 0, ratio is 0, or group ratio is 0)
	if groupRatioInfo.GroupRatio == 0 || (usePrice && modelPrice == 0) || (!usePrice && modelRatio == 0) {
		preConsumedQuota = 0
		freeModel = true
	}

	priceData := hosttypes.PriceData{
		FreeModel:            freeModel,
		ModelPrice:           modelPrice,
		ModelRatio:           modelRatio,
		CompletionRatio:      completionRatio,
		GroupRatioInfo:       groupRatioInfo,
		UsePrice:             usePrice,
		CacheRatio:           cacheRatio,
		ImageRatio:           imageRatio,
		AudioRatio:           audioRatio,
		AudioCompletionRatio: audioCompletionRatio,
		CacheCreationRatio:   cacheCreationRatio,
		CacheCreation5mRatio: cacheCreationRatio5m,
		CacheCreation1hRatio: cacheCreationRatio1h,
		QuotaToPreConsume:    preConsumedQuota,
	}
	if usePrice {
		for name, ratio := range meta.BillingRatios {
			priceData.AddOtherRatio(name, ratio)
		}
		unitMultiplier := 1.0
		switch info.BillingMode {
		case billing_setting.BillingModeDurationSecond:
			unitMultiplier = math.Max(1, info.BillingDurationSeconds)
		case billing_setting.BillingModeDurationMinute:
			unitMultiplier = math.Max(1.0/60.0, info.BillingDurationSeconds/60.0)
		case billing_setting.BillingModeDurationHour:
			unitMultiplier = math.Max(1.0/3600.0, info.BillingDurationSeconds/3600.0)
		case billing_setting.BillingModeCharacters:
			unitMultiplier = float64(info.BillingCharacters) / 1_000_000
		}
		quotaToPreConsume := priceData.ApplyOtherRatiosToFloat(modelPrice * unitMultiplier * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		quota, err := common.QuotaFromFloatStrict(quotaToPreConsume)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		priceData.QuotaToPreConsume = quota
		if modelPrice == 0 || groupRatioInfo.GroupRatio == 0 {
			priceData.QuotaToPreConsume = 0
			priceData.FreeModel = true
		}
	}

	if common.DebugEnabled {
		logger.LogDebug(c, "model_price_helper result: %s", priceData.ToSetting())
	}
	info.PriceData = priceData
	return priceData, nil
}

// audioRequestDuration reads uploaded media time, independent of video limits.
// Price estimation rejects costs outside the supported quota range before relay.
func audioRequestDuration(c *gin.Context) (float64, error) {
	form, err := common.ParseMultipartFormReusable(c)
	if err != nil {
		return 0, err
	}
	var total float64
	for _, header := range form.File["file"] {
		file, err := header.Open()
		if err != nil {
			return 0, err
		}
		duration, durationErr := common.GetAudioDuration(c.Request.Context(), file, filepath.Ext(header.Filename))
		_ = file.Close()
		if durationErr != nil {
			return 0, durationErr
		}
		if duration > 0 && !math.IsNaN(duration) && !math.IsInf(duration, 0) {
			total += duration
		}
		if math.IsInf(total, 1) {
			return math.MaxFloat64, nil
		}
	}
	return total, nil
}

// ModelPriceHelperPerCall 按次/按量计费的 PriceHelper (MJ、Task)
func ModelPriceHelperPerCall(c *gin.Context, info *relaycommon.RelayInfo) (hosttypes.PriceData, error) {
	if common.GetContextKeyBool(c, constant.ContextKeyFreeInternalRequest) {
		groupRatioInfo := HandleGroupRatio(c, info)
		return hosttypes.PriceData{
			FreeModel:      true,
			Quota:          0,
			GroupRatioInfo: groupRatioInfo,
		}, nil
	}
	groupRatioInfo := HandleGroupRatio(c, info)

	modelPrice, success := ratio_setting.GetModelPrice(info.OriginModelName, true)
	usePrice := success
	var modelRatio float64
	if prices, err := model.GetVideoSecondPrices(info.OriginModelName); err != nil {
		return hosttypes.PriceData{}, err
	} else if len(prices) > 0 {
		req, ok := c.Get("task_request")
		task, typed := req.(relaycommon.TaskSubmitReq)
		if !ok || !typed {
			return hosttypes.PriceData{}, fmt.Errorf("video request details required for resolution pricing")
		}
		if info.TaskRelayInfo != nil && info.Action == constant.TaskActionRemix && task.Size == "" {
			task.Size = c.GetString("origin_video_resolution")
		}
		resolution := model.NormalizeVideoResolution(task.Size)
		price, found := prices[resolution]
		if !found {
			return hosttypes.PriceData{}, fmt.Errorf("video resolution %q has no configured per-second price", task.Size)
		}
		seconds := task.Duration
		if seconds == 0 && task.Seconds != "" {
			seconds, _ = strconv.Atoi(task.Seconds)
		}
		if seconds == 0 && info.TaskRelayInfo != nil && info.Action == constant.TaskActionRemix {
			seconds = c.GetInt("origin_video_seconds")
		}
		if seconds < 1 || seconds > relaycommon.MaxTaskDurationSeconds {
			return hosttypes.PriceData{}, fmt.Errorf("valid video duration required for resolution pricing")
		}
		modelPrice, success, usePrice = price, true, true
		preserved := map[string]float64{}
		for key, value := range info.PriceData.OtherRatios() {
			if key == "channel_discount" || key == "n" {
				preserved[key] = value
			}
		}
		info.PriceData.ReplaceOtherRatios(preserved)
		info.PriceData.AddOtherRatio("seconds", float64(seconds))
		c.Set("video_resolution_pricing", true)
		c.Set("video_resolution", resolution)
		c.Set("video_seconds", seconds)
	}

	if !success {
		defaultPrice, ok := ratio_setting.GetDefaultModelPriceMap()[info.OriginModelName]
		if ok {
			modelPrice = defaultPrice
			usePrice = true
		} else {
			var ratioSuccess bool
			modelRatio, ratioSuccess, _ = ratio_setting.GetModelRatio(info.OriginModelName)
			acceptUnsetRatio := info.UserSetting.AcceptUnsetRatioModel || model.IsAdmin(info.UserId) || operation_setting.SelfUseModeEnabled
			if !ratioSuccess && !acceptUnsetRatio {
				modelRatio = 1.0
				ratioSuccess = true
			}
		}
	}

	var baseQuota float64
	freeModel := false

	if usePrice {
		baseQuota = modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio
		if groupRatioInfo.GroupRatio == 0 || modelPrice == 0 {
			baseQuota = 0
			freeModel = true
		}
	} else {
		// 按量计费：以模型倍率的一半作为预扣额度
		baseQuota = modelRatio / 2 * common.QuotaPerUnit * groupRatioInfo.GroupRatio
		modelPrice = -1
		if groupRatioInfo.GroupRatio == 0 || modelRatio == 0 {
			baseQuota = 0
			freeModel = true
		}
	}

	priceData := hosttypes.PriceData{
		FreeModel:        freeModel,
		ModelPrice:       modelPrice,
		ModelRatio:       modelRatio,
		UsePrice:         usePrice,
		PerCallBaseQuota: &baseQuota,
		GroupRatioInfo:   groupRatioInfo,
	}
	priceData.ReplaceOtherRatios(info.PriceData.OtherRatios())
	// Include every factor before converting: truncating the base first loses
	// fractional prices and can reject a large base that a discount makes valid.
	quota, err := common.QuotaFromFloatStrict(priceData.ApplyOtherRatiosToFloat(baseQuota))
	if err != nil {
		return hosttypes.PriceData{}, err
	}
	priceData.Quota = quota
	return priceData, nil
}

// GetChannelModelDiscount returns the optional per-channel price multiplier
// for a model (1.0 = no discount), using the same validated fallback lookup as
// the public pricing API.
func GetChannelModelDiscount(channel *model.Channel, modelName string) float64 {
	if channel == nil {
		return 1.0
	}
	return model.GetChannelModelPriceMultiplier(channel.ModelRatioOverride, modelName)
}

func HasModelBillingConfig(modelName string) bool {
	if _, ok := ratio_setting.GetModelPrice(modelName, false); ok {
		return true
	}
	if _, ok, _ := ratio_setting.GetModelRatio(modelName); ok {
		return true
	}
	if billing_setting.GetBillingMode(modelName) != billing_setting.BillingModeTieredExpr {
		return false
	}
	expr, ok := billing_setting.GetBillingExpr(modelName)
	return ok && strings.TrimSpace(expr) != ""
}

func modelPriceHelperTiered(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta, groupRatioInfo hosttypes.GroupRatioInfo) (hosttypes.PriceData, error) {
	exprStr, ok := billing_setting.GetBillingExpr(info.GetBillingModelName())
	if !ok {
		return hosttypes.PriceData{}, fmt.Errorf("model %s is configured as tiered_expr but has no billing expression", info.OriginModelName)
	}

	estimatedCompletionTokens := meta.MaxTokens
	if estimatedCompletionTokens == 0 && groupRatioInfo.GroupRatio != 0 {
		estimatedCompletionTokens = defaultTieredPreConsumeMaxTokens
	}

	requestInput, err := ResolveIncomingBillingExprRequestInput(c, info)
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	rawCost, trace, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{
		P:   float64(promptTokens),
		C:   float64(estimatedCompletionTokens),
		Len: float64(promptTokens),
	}, requestInput)
	if err != nil {
		return hosttypes.PriceData{}, fmt.Errorf("model %s tiered expr run failed: %w", info.OriginModelName, err)
	}

	// Expression coefficients are $/1M tokens prices; convert to quota the same way per-call billing does.
	quotaBeforeGroup := rawCost / 1_000_000 * common.QuotaPerUnit
	preConsumedQuota, err := billingexpr.QuotaRoundStrict(quotaBeforeGroup * groupRatioInfo.GroupRatio)
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	freeModel := false
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		}
	}

	exprHash := billingexpr.ExprHashString(exprStr)
	snapshot := &billingexpr.BillingSnapshot{
		BillingMode:               billing_setting.BillingModeTieredExpr,
		ModelName:                 info.OriginModelName,
		ExprString:                exprStr,
		ExprHash:                  exprHash,
		GroupRatio:                groupRatioInfo.GroupRatio,
		EstimatedPromptTokens:     promptTokens,
		EstimatedCompletionTokens: estimatedCompletionTokens,
		EstimatedQuotaBeforeGroup: quotaBeforeGroup,
		EstimatedQuotaAfterGroup:  preConsumedQuota,
		EstimatedTier:             trace.MatchedTier,
		QuotaPerUnit:              common.QuotaPerUnit,
		ExprVersion:               billingexpr.ExprVersion(exprStr),
	}
	info.TieredBillingSnapshot = snapshot
	info.BillingRequestInput = &requestInput

	priceData := hosttypes.PriceData{
		FreeModel:         freeModel,
		GroupRatioInfo:    groupRatioInfo,
		QuotaToPreConsume: preConsumedQuota,
	}

	logger.LogDebug(c, "model_price_helper_tiered result: model=%s preConsume=%d quotaBeforeGroup=%.2f groupRatio=%.2f tier=%s", info.OriginModelName, preConsumedQuota, quotaBeforeGroup, groupRatioInfo.GroupRatio, trace.MatchedTier)

	info.PriceData = priceData
	return priceData, nil
}
