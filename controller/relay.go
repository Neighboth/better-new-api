package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay"
	channelapi "github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/aepi"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func relayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		err = relay.ImageHelper(c, info)
	case relayconstant.RelayModeAudioSpeech:
		fallthrough
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err = relay.AudioHelper(c, info)
	case relayconstant.RelayModeRerank:
		err = relay.RerankHelper(c, info)
	case relayconstant.RelayModeEmbeddings:
		err = relay.EmbeddingHelper(c, info)
	case relayconstant.RelayModeResponses, relayconstant.RelayModeResponsesCompact:
		err = relay.ResponsesHelper(c, info)
	case relayconstant.RelayModeAlphaSearch:
		err = relay.AlphaSearchHelper(c, info)
	default:
		err = relay.TextHelper(c, info)
	}
	return err
}

func geminiRelayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	if strings.Contains(c.Request.URL.Path, "embed") {
		err = relay.GeminiEmbeddingHandler(c, info)
	} else {
		err = relay.GeminiHelper(c, info)
	}
	return err
}

func Relay(c *gin.Context, relayFormat types.RelayFormat) {
	// A reconnecting SSE client re-sends its original POST with Last-Event-ID.
	// Attach to the buffered stream instead of starting a second generation.
	if tryResumeStreamingRequest(c) {
		return
	}

	requestId := c.GetString(common.RequestIdKey)
	// Keep the caller's context separate from per-attempt upstream contexts.
	// An internal cancellation (moderation gate, proxy rotation, transport
	// cancellation) must never poison later channel/model fallback attempts,
	// while a real client disconnect still stops the relay.
	requestCtx := c.Request.Context()
	var finishAttempt = func() {}
	defer func() { finishAttempt() }()
	//group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	//originalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)

	var (
		newAPIError    *types.NewAPIError
		ws             *websocket.Conn
		moderation     *moderationGate
		payloadCapture *relayPayloadCapture
		capturedModel  string
	)

	if uid := c.GetInt("id"); uid > 0 {
		uname := c.GetString("username")
		clientIP := common.RealClientIP(c)
		ua := c.Request.UserAgent()
		tokenID := c.GetInt("token_id")
		go model.RecordUserIPAndDetect(uid, uname, clientIP, ua, "api")
		go model.ObserveAPIRequestForDeepRisk(uid, uname, tokenID, clientIP)
	}

	if relayFormat == types.RelayFormatOpenAIRealtime {
		// The connection of a realtime conversation may be opened before the
		// channel of the request is chosen.
		if value, ok := c.Get(middleware.ContextKeyRealtimeWs); ok {
			ws, _ = value.(*websocket.Conn)
		}
		if ws == nil {
			var err error
			ws, err = upgrader.Upgrade(c.Writer, c.Request, nil)
			if err != nil {
				helper.WssError(c, ws, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()).ToOpenAIError())
				return
			}
		}
		defer ws.Close()
	}

	defer func() {
		if newAPIError != nil {
			if uid := c.GetInt("id"); uid > 0 {
				go model.ObserveRelayClientErrorBurst(uid, c.GetString("username"), common.RealClientIP(c), newAPIError.StatusCode)
			}
			if uid := c.GetInt("id"); uid > 0 && (newAPIError.StatusCode == http.StatusTooManyRequests || newAPIError.StatusCode == http.StatusPaymentRequired || strings.Contains(strings.ToLower(newAPIError.Error()), "quota") || strings.Contains(strings.ToLower(newAPIError.Error()), "rate limit")) {
				reason := "rate_limit"
				if strings.Contains(strings.ToLower(newAPIError.Error()), "quota") || newAPIError.StatusCode == http.StatusPaymentRequired {
					reason = "quota_exhausted"
				}
				model.MarkUserRateLimitOrQuotaHit(uid, c.GetString("username"), common.RealClientIP(c), reason)
			}
			logger.LogError(c, fmt.Sprintf("relay error: %s", common.LocalLogPreview(newAPIError.Error())))
			newAPIError.SetMessage(common.MessageWithRequestId(newAPIError.Error(), requestId))
			// Streaming moderation may reject after an earlier chunk is already
			// committed. In that case the gate has stopped subsequent output, but
			// an HTTP error envelope cannot replace the bytes already delivered.
			suppressModerationError := moderation != nil &&
				moderation.blocked() && moderation.responseStarted()
			suppressCommittedError := c.Writer != nil && c.Writer.Written() && !c.GetBool("sse_ping_only")
			if !suppressModerationError && !suppressCommittedError {
				switch relayFormat {
				case types.RelayFormatOpenAIRealtime:
					helper.WssError(c, ws, newAPIError.ToOpenAIError())
				case types.RelayFormatClaude:
					c.JSON(newAPIError.StatusCode, gin.H{
						"type":  "error",
						"error": newAPIError.ToClaudeError(),
					})
				default:
					c.JSON(newAPIError.StatusCode, gin.H{
						"error": newAPIError.ToOpenAIError(),
					})
				}
			}
		}
		if payloadCapture != nil {
			if capturedModel == "" {
				capturedModel = c.GetString("client_requested_model")
			}
			payloadCapture.finish(capturedModel)
		}
	}()

	request, err := helper.GetAndValidateRequest(c, relayFormat)
	if err != nil {
		// Map "request body too large" to 413 so clients can handle it correctly
		if common.IsRequestBodyTooLargeError(err) || errors.Is(err, common.ErrRequestBodyTooLarge) {
			newAPIError = types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
		} else {
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest)
		}
		return
	}

	relayInfo, err := relaycommon.GenRelayInfo(c, relayFormat, request, ws)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGenRelayInfoFailed)
		return
	}

	if !middleware.ModelAccessAllowed(c, relayInfo.OriginModelName, true) {
		return
	}
	if relayFormat == types.RelayFormatOpenAIImage && !applyDiscordMediaClaim(c, relayInfo, "image") {
		return
	}
	if relayFormat != types.RelayFormatOpenAIRealtime && !websocket.IsWebSocketUpgrade(c.Request) {
		payloadCapture = beginRelayPayloadCapture(c, true)
	}
	// Resumable streaming: detach the generation from the client connection so
	// a dropped connection does not cancel the upstream, and buffer the SSE
	// frames for a reconnect. Only active when the client opted in.
	var resumableWriter *service.ResumableStreamWriter
	if relayInfo.IsStream && wantsStreamResume(c) && resumableRelayFormat(relayFormat) {
		if session := service.NewStreamSession(c.GetInt("id")); session != nil {
			detached, cancelStream := context.WithTimeout(
				context.WithoutCancel(c.Request.Context()),
				service.StreamResumeMaxLifetime,
			)
			c.Request = c.Request.WithContext(detached)
			requestCtx = detached
			resumableWriter = service.NewResumableStreamWriter(c.Writer, session, cancelStream)
			c.Writer = resumableWriter
			c.Header("X-Stream-Session", session.ID)
			defer func() {
				resumableWriter.Finish()
				cancelStream()
			}()
		}
	}

	tagRouting := applyModelTagRouting(c, relayInfo)
	if tagRouting.Online {
		if searchErr := applyOnlineSearch(c, relayInfo, tagRouting.Base); searchErr != nil {
			logger.LogWarn(c, fmt.Sprintf("online search skipped: %s", searchErr.Error()))
		}
	}

	// The model the client asked for is what every response must report, no
	// matter which channel, mapped name or fallback model ended up serving the
	// request. The relay handlers rewrite the `model` field of the body (and of
	// every stream chunk) from this value.
	if relayInfo.RequestedModelName == "" {
		relayInfo.RequestedModelName = relayInfo.OriginModelName
	}
	capturedModel = relayInfo.RequestedModelName
	common.SetContextKey(c, constant.ContextKeyOriginalModel, relayInfo.RequestedModelName)
	c.Set("client_requested_model", relayInfo.RequestedModelName)

	fbState := newFallbackState(relayInfo)
	promptRT, promptErr := preparePromptModel(c, relayInfo)
	if promptErr != nil {
		newAPIError = types.NewErrorWithStatusCode(promptErr, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		return
	}
	request = relayInfo.Request

	needSensitiveCheck := setting.ShouldCheckPromptSensitive()
	needCountToken := constant.CountToken
	windowRules := relayWindows(c, relayInfo)
	needWindowInput := false
	for _, rule := range windowRules {
		needWindowInput = needWindowInput || rule.Input > 0 || rule.Total > 0
	}
	// Internal platform calls (Studio optimizer, moderation classifiers) carry
	// the user's own text and must never be blocked by the keyword list; the
	// originating user request was already checked.
	if common.GetContextKeyBool(c, constant.ContextKeyFreeInternalRequest) {
		needSensitiveCheck = false
	}
	// Model-based moderation needs the actual prompt text, so it forces the
	// full metadata build even when token counting and the keyword filter are
	// both disabled.
	needModeration := setting.ModerationEnabled && len(setting.ModerationModels) > 0 &&
		!common.GetContextKeyBool(c, constant.ContextKeyFreeInternalRequest) &&
		!c.GetBool("internal_free_relay")
	if setting.IsSensitiveExempt(relayInfo.UserId, relayInfo.UserGroup, relayInfo.RequestedModelName) {
		needSensitiveCheck = false
	}
	if setting.IsModerationExempt(relayInfo.UserId, relayInfo.UserGroup, relayInfo.RequestedModelName) {
		needModeration = false
	}
	// Character pricing needs the full text even when monetary token
	// estimation is disabled. Other requests can keep the lightweight path.
	needBillingText := billing_setting.GetBillingMode(relayInfo.OriginModelName) == billing_setting.BillingModeCharacters
	var meta *types.TokenCountMeta
	if needSensitiveCheck || needCountToken || needModeration || needWindowInput || needBillingText {
		meta = request.GetTokenCountMeta()
	} else {
		meta = fastTokenCountMetaForPricing(request)
	}

	if needSensitiveCheck && meta != nil {
		contains, words := service.CheckSensitiveText(meta.CombineText)
		if contains {
			logger.LogWarn(c, fmt.Sprintf("user sensitive words detected: %s", strings.Join(words, ", ")))
			newAPIError = types.NewError(err, types.ErrorCodeSensitiveWordsDetected)
			return
		}
	}

	if needModeration && relayFormat == types.RelayFormatOpenAIRealtime && meta != nil && strings.TrimSpace(meta.CombineText) != "" {
		flagged, reason, unavailable := moderatePromptContent(c, c.GetInt("id"), c.GetString("group"), meta.CombineText)
		if unavailable {
			newAPIError = types.NewErrorWithStatusCode(
				errors.New("content moderation is temporarily unavailable"),
				types.ErrorCodeBadResponseStatusCode,
				http.StatusServiceUnavailable,
				types.ErrOptionWithSkipRetry(),
			)
			return
		}
		if flagged {
			logger.LogWarn(c, fmt.Sprintf("prompt rejected by moderation: %s", reason))
			newAPIError = types.NewErrorWithStatusCode(
				fmt.Errorf("prompt rejected by content moderation: %s", reason),
				types.ErrorCodeSensitiveWordsDetected,
				http.StatusBadRequest,
				types.ErrOptionWithSkipRetry(),
			)
			return
		}
	}

	tokens, err := service.EstimateRequestToken(c, meta, relayInfo)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeCountTokenFailed)
		return
	}

	relayInfo.SetEstimatePromptTokens(tokens)
	windowSuccess := false
	windowModel := relayInfo.OriginModelName
	windowVariant := ""
	var hold *model.ModelWindowHold
	defer func() { finishRelayWindows(c, hold, windowSuccess && newAPIError == nil) }()
	if len(windowRules) > 0 {
		input := tokens
		if needWindowInput && !needCountToken {
			input, err = service.EstimateModelWindowInput(c, meta, relayInfo)
			if err != nil {
				newAPIError = types.NewError(err, types.ErrorCodeCountTokenFailed)
				return
			}
		}
		hold, newAPIError = reserveRelayWindows(c, relayInfo, windowRules, nil, input)
		if newAPIError != nil {
			return
		}
	}

	priceData, err := helper.ModelPriceHelper(c, relayInfo, tokens, meta)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithStatusCode(http.StatusBadRequest))
		return
	}

	// :online searches are billed per search on top of tokens.
	if onlineCount := c.GetInt("online_search_count"); onlineCount > 0 {
		if s := operation_setting.GetOnlineSearchSetting(); s != nil && s.PricePerSearch > 0 {
			extraFloat := s.PricePerSearch * float64(onlineCount) * common.QuotaPerUnit * priceData.GroupRatioInfo.GroupRatio
			if extra, clamp := common.QuotaFromFloatChecked(extraFloat); clamp != nil {
				relayInfo.QuotaClamp = clamp
			} else if extra > 0 {
				priceData.QuotaToPreConsume += extra
				relayInfo.PriceData.QuotaToPreConsume = priceData.QuotaToPreConsume
			}
		}
	}

	// common.SetContextKey(c, constant.ContextKeyTokenCountMeta, meta)

	if priceData.FreeModel {
		logger.LogInfo(c, fmt.Sprintf("模型 %s 免费，跳过预扣费", relayInfo.OriginModelName))
	} else {
		newAPIError = service.PreConsumeBilling(c, priceData.QuotaToPreConsume, relayInfo)
		if newAPIError != nil {
			return
		}
	}

	defer func() {
		// Only return quota if downstream failed and quota was actually pre-consumed
		if newAPIError != nil {
			newAPIError = service.NormalizeViolationFeeError(newAPIError)
			if relayInfo.Billing != nil {
				relayInfo.Billing.Refund(c)
			}
			service.ChargeViolationFeeIfNeeded(c, relayInfo, newAPIError)
		}
	}()

	// Blocklist of the account, written by an administrator: a blocked channel
	// is never used (also not while the fallback chain walks other models) and
	// a blocked model is never requested on their behalf. The list is not a
	// preference of the user, so it is enforced unconditionally.
	blockedChannels := relayInfo.UserSetting.BlockedChannels
	blockedModels := relayInfo.UserSetting.BlockedModels
	if refSet := operation_setting.GetReferralSetting(); refSet != nil && len(refSet.ExcludedChannelIds) > 0 {
		// A request that (may) spend the referral reward balance may never
		// take the excluded channels, not even as a fallback.
		if refQuota, refErr := model.GetReferralQuota(relayInfo.UserId); refErr == nil && refQuota > 0 {
			blockedChannels = append(append([]int{}, blockedChannels...), refSet.ExcludedChannelIds...)
		}
	}
	if isModelBlockedForUser(relayInfo.RequestedModelName, blockedModels) {
		newAPIError = types.NewErrorWithStatusCode(
			fmt.Errorf("模型 %s 已被管理员禁止该账号使用", relayInfo.RequestedModelName),
			types.ErrorCodeInvalidRequest,
			http.StatusForbidden,
			types.ErrOptionWithSkipRetry(),
		)
		return
	}
	requiredContextTokens := channelRequiredContextTokens(tokens, meta)
	contextInputEstimated := needCountToken
	retryParam := &service.RetryParam{
		Ctx:                   c,
		TokenGroup:            relayInfo.TokenGroup,
		ModelName:             relayInfo.OriginModelName,
		RequestPath:           c.Request.URL.Path,
		Retry:                 common.GetPointer(0),
		BlockedChannelIds:     blockedChannels,
		RequiredContextTokens: requiredContextTokens,
	}
	if promptErr := promptRT.activate(c, relayInfo, retryParam); promptErr != nil {
		newAPIError = types.NewError(promptErr, types.ErrorCodeInvalidRequest)
		return
	}
	relayInfo.RetryIndex = 0
	relayInfo.LastError = nil
	contextExceededChannelID := 0
	contextExceededLimit := 0
	estimatedModel := relayInfo.OriginModelName
	estimatedRequest := request
	windowRequest := request
	combinedRT := &combinedModelRuntime{}
	multiKeyRT := &multiKeyRuntime{}

	for {
		finishAttempt()
		attemptCtx, cancelAttempt := context.WithCancel(context.WithoutCancel(requestCtx))
		stopAttempt := context.AfterFunc(requestCtx, cancelAttempt)
		finishAttempt = func() {
			stopAttempt()
			cancelAttempt()
		}
		c.Request = c.Request.WithContext(attemptCtx)
		if ctxErr := requestCtx.Err(); ctxErr != nil {
			// The client (or a reverse proxy in front of it) closed the
			// connection. Report that accurately instead of blaming request
			// body parsing or leaking an upstream transport cancellation.
			newAPIError = types.NewErrorWithStatusCode(
				errors.New("client request canceled"),
				types.ErrorCodeDoRequestFailed,
				499,
				types.ErrOptionWithSkipRetry(),
			)
			break
		}
		relayInfo.RetryIndex = retryParam.GetRetry()
		if estimatedModel != relayInfo.OriginModelName || estimatedRequest != relayInfo.Request {
			request = relayInfo.Request
			meta = request.GetTokenCountMeta()
			relayInfo.BillingCharacters = utf8.RuneCountInString(meta.CombineText)
			tokens, err = service.EstimateRequestToken(c, meta, relayInfo)
			if err != nil {
				newAPIError = types.NewError(err, types.ErrorCodeCountTokenFailed)
				return
			}
			relayInfo.SetEstimatePromptTokens(tokens)
			requiredContextTokens = channelRequiredContextTokens(tokens, meta)
			contextInputEstimated = needCountToken
			retryParam.RequiredContextTokens = requiredContextTokens
			estimatedModel, estimatedRequest = relayInfo.OriginModelName, request
			contextExceededChannelID, contextExceededLimit = 0, 0
		}
		relayInfo.SelectedVariantName = ""
		var channel *model.Channel
		var channelErr *types.NewAPIError
		if combinedRT.pending != nil && combinedRT.pendingModel == relayInfo.OriginModelName {
			channel = combinedRT.pending
			combinedRT.pending = nil
			fresh, cacheErr := model.CacheGetChannel(channel.Id)
			if cacheErr != nil || fresh == nil || fresh.Status != common.ChannelStatusEnabled || !model.ChannelSupportsSelection(fresh, retryParam.SelectionOptions()) {
				retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
				continue
			}
			channel = fresh
			var excluded []int
			if combinedRT.current != nil {
				excluded = combinedRT.current.attemptedKeys
			}
			channelErr = middleware.SetupContextForSelectedChannelWithKeyExclusions(c, channel, relayInfo.OriginModelName, excluded)
			if channelErr != nil {
				retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
				continue
			}
		} else if multiKeyRT.pending != nil && multiKeyRT.pendingModel == relayInfo.OriginModelName {
			channel = multiKeyRT.pending
			multiKeyRT.pending = nil
			fresh, cacheErr := model.CacheGetChannel(channel.Id)
			if cacheErr != nil || fresh == nil || fresh.Status != common.ChannelStatusEnabled || !model.ChannelSupportsSelection(fresh, retryParam.SelectionOptions()) {
				retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
				continue
			}
			channel = fresh
			channelErr = middleware.SetupContextForSelectedChannelWithKeyExclusions(c, channel, relayInfo.OriginModelName, multiKeyRT.excluded)
		} else {
			combinedRT.pending = nil
			multiKeyRT.pending = nil
			channel, channelErr = getChannel(c, relayInfo, retryParam)
		}
		if channelErr != nil {
			if contextExceededChannelID > 0 {
				if promptRT.restoreWithInfo(c, relayInfo, retryParam) {
					continue
				}
				newAPIError = types.NewErrorWithStatusCode(
					fmt.Errorf("request requires %d context tokens and exceeds the maximum context length of channel #%d (%d tokens)", requiredContextTokens, contextExceededChannelID, contextExceededLimit),
					types.ErrorCodeInvalidRequest,
					http.StatusBadRequest,
					types.ErrOptionWithSkipRetry(),
				)
				break
			}
			// A channel setup failure should not immediately switch models. The
			// selected channel is already excluded by IgnoredChannelIds, so reset
			// the retry counter and let selection try the next channel first. A
			// get-channel failure means that every channel for this model has been
			// exhausted; only then advance the configured model fallback chain.
			_, specificChannel := c.Get("specific_channel_id")
			if !specificChannel && channelErr.GetErrorCode() != types.ErrorCodeGetChannelFailed {
				retryParam.SetRetry(0)
				continue
			}
			if promptRT.restoreWithInfo(c, relayInfo, retryParam) {
				continue
			}
			if !advanceFallbackModel(c, relayInfo, retryParam, fbState, channelErr.Error()) {
				newAPIError = channelErr
				if relayInfo.LastError != nil {
					newAPIError = relayInfo.LastError
				}
				break
			}
			continue
		}
		if retryParam.IsChannelBlocked(channel.Id) {
			// A serverless deployment or a tagged pick can return a channel the
			// user blocked; exclude it and select again.
			retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
			retryParam.SetRetry(0)
			continue
		}
		limit := combinedModelContextLimit(channel, relayInfo.OriginModelName)
		if limit > 0 || channel.HasVariantContextLimits(relayInfo.OriginModelName) {
			// Context eligibility is a routing constraint, independent of the
			// administrator's monetary token-pre-estimation setting. Count only
			// when a limited channel is considered, using the current request.
			if !contextInputEstimated {
				meta = request.GetTokenCountMeta()
				input, countErr := service.EstimateModelWindowInput(c, meta, relayInfo)
				if countErr != nil {
					newAPIError = types.NewError(countErr, types.ErrorCodeCountTokenFailed)
					return
				}
				requiredContextTokens = channelRequiredContextTokens(input, meta)
				retryParam.RequiredContextTokens = requiredContextTokens
				contextInputEstimated = true
			}
			if limit > 0 && requiredContextTokens > limit {
				contextExceededChannelID = channel.Id
				contextExceededLimit = limit
				retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
				retryParam.SetRetry(0)
				continue
			}
		}
		if !combinedRT.selectVariant(c, relayInfo, channel, requiredContextTokens) {
			retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
			retryParam.SetRetry(0)
			continue
		}
		if windowModel != relayInfo.OriginModelName || windowRequest != request || windowVariant != relayInfo.SelectedVariantName {
			rules := fallbackWindows(c, relayInfo, windowRules)
			input := tokens
			if slices.ContainsFunc(rules, func(r setting.ModelWindowRule) bool { return r.Input > 0 || r.Total > 0 }) {
				input, err = service.EstimateModelWindowInput(c, meta, relayInfo)
				if err != nil {
					newAPIError = types.NewError(err, types.ErrorCodeCountTokenFailed)
					return
				}
			}
			next, limitErr := reserveRelayWindows(c, relayInfo, rules, hold, input)
			if limitErr != nil {
				if relayInfo.SelectedVariantName != "" && limitErr.GetErrorCode() == "model_window_exceeded" {
					relayInfo.LastError = limitErr
					if combinedRT.advance(relayInfo, channel) {
						continue
					}
					retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
					retryParam.SetRetry(0)
					continue
				}
				newAPIError = limitErr
				return
			}
			hold, windowModel = next, relayInfo.OriginModelName
			windowVariant = relayInfo.SelectedVariantName
			windowRequest = request
		}
		// All selection paths (including bootstrap, combined variants and key
		// retries) converge here. Always replace a previous attempt's multiplier,
		// including with 1, and price prompt backends by the visible billing model.
		relayInfo.PriceData.AddOtherRatio("channel_discount", helper.GetChannelModelDiscount(channel, relayInfo.GetBillingModelName()))
		addUsedChannel(c, channel.Id)
		if billingErr := service.PrepareTieredBillingForSelectedGroup(c, relayInfo); billingErr != nil {
			logger.LogWarn(c, fmt.Sprintf("prepare billing failed for model %s: %s", relayInfo.OriginModelName, billingErr.Error()))
			if advanceFallbackModel(c, relayInfo, retryParam, fbState, billingErr.Error()) {
				continue
			}
			newAPIError = billingErr
			break
		}

		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			// Ensure consistent 413 for oversized bodies even when error occurs later (e.g., retry path)
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
			} else {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)
		relayInfo.ResetFirstResponseTime()
		if moderation == nil && needModeration && relayFormat != types.RelayFormatOpenAIRealtime && meta != nil && strings.TrimSpace(meta.CombineText) != "" {
			// Start classification only after the first upstream channel is ready
			// to run. Streaming responses are released immediately; if moderation
			// later flags the prompt, already-sent bytes cannot be recalled, so the
			// gate cancels upstream and suppresses all remaining output.
			moderationCtx, cancelModeration := context.WithCancel(context.WithoutCancel(c.Request.Context()))
			c.Request = c.Request.WithContext(moderationCtx)
			moderation = newModerationGate(c.Writer, moderationCtx, cancelModeration, relayInfo.IsStream)
			headers := c.Writer.Header().Clone()
			c.Writer = moderation
			classifier := c.Copy()
			classifier.Request = c.Request.Clone(moderationCtx)
			classifier.Set("internal_relay_cancel_with_parent", true)
			userID, group, text := c.GetInt("id"), relayInfo.UserGroup, meta.CombineText
			go func() {
				flagged, reason, unavailable := moderatePromptContent(classifier, userID, group, text)
				moderation.resolve(moderationVerdict{Flagged: flagged, Reason: reason, Unavailable: unavailable})
			}()
			// Registered after billing cleanup so a rejected verdict is visible to
			// the existing refund path, even if upstream finishes without a body.
			defer func() {
				_ = moderation.wait()
				c.Writer = moderation.ResponseWriter
				if moderation.blocked() {
					for key := range c.Writer.Header() {
						c.Writer.Header().Del(key)
					}
					for key, values := range headers {
						c.Writer.Header()[key] = values
					}
					newAPIError = moderationBlockedError(moderation)
				}
				cancelModeration()
			}()
		}

		if hold != nil {
			c.Set(service.WindowUsageKey, nil)
			common.SetContextKey(c, constant.ContextKeyLocalCountTokens, false)
			relayInfo.FinalRequestRelayFormat = ""
			relayInfo.RequestConversionChain = []types.RelayFormat{relayFormat}
		}
		// Context flags describe the attempt that is about to run; never let a
		// previous channel's rate limit or proxy failure leak into this one.
		c.Header("Retry-After", "")
		c.Set(channelapi.ProviderRateLimited, false)
		c.Set(channelapi.ProxyUnavailable, "")
		switch relayFormat {
		case types.RelayFormatOpenAIRealtime:
			newAPIError = relay.WssHelper(c, relayInfo)
		case relaycommon.RelayFormatDeepgramNative:
			newAPIError = deepgramNativeRelay(c, relayInfo)
		case types.RelayFormatClaude:
			newAPIError = relay.ClaudeHelper(c, relayInfo)
		case types.RelayFormatGemini:
			newAPIError = geminiRelayHandler(c, relayInfo)
		default:
			newAPIError = relayHandler(c, relayInfo)
		}
		if newAPIError == nil {
			relayInfo.LastError = nil
			windowSuccess = true
			return
		}
		// Keep the real upstream error for the admin-only fallback chain before
		// the user-facing rewrites below hide provider details.
		fallbackError := newAPIError
		newAPIError, fallbackError = classifyRelayAttemptFailure(c, newAPIError, moderation)
		if requestCtx.Err() != nil {
			newAPIError = types.NewErrorWithStatusCode(errors.New("client request canceled"), types.ErrorCodeDoRequestFailed, 499, types.ErrOptionWithSkipRetry())
			break
		}
		if channelapi.DiscordRelay(c) && !channelapi.DiscordRelayMayFallBack(c, newAPIError.StatusCode) {
			break
		}

		newAPIError = service.NormalizeViolationFeeError(newAPIError)
		relayInfo.LastError = newAPIError

		servedModel := relayInfo.OriginModelName
		if relayInfo.SelectedVariantName != "" {
			servedModel = relayInfo.SelectedVariantName
		}
		relayInfo.AddFallbackAttempt(relaycommon.FallbackAttempt{
			Model:       servedModel,
			ChannelId:   channel.Id,
			ChannelName: channel.Name,
			ChannelType: channel.Type,
			Error:       common.LocalLogPreview(fallbackError.Error()),
			StatusCode:  fallbackError.StatusCode,
		})
		if moderation != nil && moderation.blocked() {
			break // A moderation rejection must never trigger channel/model retries.
		}
		chErr := *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan())
		logger.LogError(c, fmt.Sprintf("channel error (channel #%d, status code: %d, multi_key_index: %d): %s", chErr.ChannelId, newAPIError.StatusCode, common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex), common.LocalLogPreview(newAPIError.Error())))
		if chErr.IsMultiKey {
			// For a multi-key channel, disable the failing key SYNCHRONOUSLY so the
			// next attempt deterministically picks a fresh key; the channel itself
			// stays in the pool until every enabled key is gone.
			if service.ShouldDisableChannel(newAPIError, chErr.ChannelType) && chErr.AutoBan {
				model.UpdateChannelStatus(channel.Id, chErr.UsingKey, common.ChannelStatusAutoDisabled, newAPIError.ErrorWithStatusCode())
			}
		} else if service.ShouldDisableChannel(newAPIError, chErr.ChannelType) && chErr.AutoBan {
			gopool.Go(func() {
				service.DisableChannel(chErr, newAPIError.ErrorWithStatusCode())
			})
		}
		_, pinnedChannel := c.Get("specific_channel_id")
		if !pinnedChannel && relayInfo.SelectedVariantName == "" && !chErr.IsMultiKey {
			// non-multi-key channels, or a multi-key channel whose pool is
			// exhausted: exclude from further selection for this request.
			retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
		}

		// A failed channel must not make the whole request fail while another
		// channel can serve the same model. Channel selection already records the
		// failed id in IgnoredChannelIds, so reset the retry counter and continue;
		// once all channels are exhausted getChannel returns nil and the loop
		// advances to the configured fallback model. Specific-channel requests
		// intentionally retain their affinity and follow the normal retry policy.
		// A failed response that has already reached the client (for example a
		// partial stream) cannot be repaired by another channel or model.
		if c.Writer != nil && c.Writer.Written() && !c.GetBool("sse_ping_only") {
			break
		}
		// Request-local failures would be rejected by every channel and model
		// in the same way; stop instead of burning the fallback chain.
		if isTerminalRelayRequestError(newAPIError) {
			break
		}
		if relayInfo.SelectedVariantName != "" {
			if combinedRT.retryKey(c, relayInfo, channel) || combinedRT.advance(relayInfo, channel) {
				delete(retryParam.AttemptedKeys, channel.Id)
				retryParam.SetRetry(0)
				continue
			}
			retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
			if _, specific := c.Get("specific_channel_id"); specific {
				break
			}
		}
		if relayInfo.SelectedVariantName == "" && chErr.IsMultiKey {
			if multiKeyRT.retry(c, relayInfo.OriginModelName, channel, newAPIError) {
				continue
			}
			if pinnedChannel {
				break
			}
			retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
		}
		// If the client asked for one specific channel and it is not a model
		// fallback, follow the channel's own retry policy only.
		if _, specificChannel := c.Get("specific_channel_id"); specificChannel {
			if !shouldRetry(c, newAPIError, 1) {
				break
			}
			if retryParam.GetRetry() >= common.RetryTimes {
				break
			}
			retryParam.IncreaseRetry()
			continue
		}
		if newAPIError != nil && newAPIError.StatusCode == http.StatusBadRequest && relayInfo.RelayMode == relayconstant.RelayModeChatCompletions {
			if tryCrossModalityFallback(c, relayInfo) {
				windowSuccess = true
				newAPIError = nil
				return
			}
		}
		// Try every remaining channel of the same model before switching to a
		// fallback model. The failed channel was already added to
		// IgnoredChannelIds above; if no channel is left, the next getChannel
		// call fails with ErrorCodeGetChannelFailed and the loop advances the
		// fallback chain from there. This must also cover errors marked
		// skip-retry (upstream 400/404, affinity-pinned clients, rate limits
		// handled above, cancelled upstream attempts): skip-retry means the
		// same channel must not be retried, not that another configured channel
		// cannot serve the same model. Only when no channel can serve the model
		// does the configured model fallback get a chance.
		retryParam.SetRetry(0)
		continue
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}
	if newAPIError != nil {
		recordRelayErrorLog(c, relayInfo, newAPIError)
		// A downstream disconnect is an audit event, not an outage of the last provider.
		if newAPIError.StatusCode == 499 && requestCtx.Err() != nil {
			return
		}
		failureSample := perfmetrics.NewRelayFailureSample(relayInfo, time.Now())
		gopool.Go(func() {
			perfmetrics.Record(failureSample)
		})
	}
}

func isUserFacingNoRetryError(apiErr *types.NewAPIError) bool {
	if apiErr == nil {
		return false
	}
	switch apiErr.GetErrorCode() {
	case types.ErrorCodeReadRequestBodyFailed,
		types.ErrorCodeBadRequestBody,
		types.ErrorCodeConvertRequestFailed,
		types.ErrorCodeCountTokenFailed,
		types.ErrorCodeAccessDenied,
		types.ErrorCodeInvalidRequest,
		types.ErrorCodeSensitiveWordsDetected,
		types.ErrorCodeModelPriceError,
		types.ErrorCodeInsufficientUserQuota,
		types.ErrorCodePreConsumeTokenQuotaFailed,
		types.ErrorCodeGenRelayInfoFailed,
		types.ErrorCodeInvalidApiType:
		return true
	default:
		return false
	}
}

func shouldStopAnonymousRateLimit(c *gin.Context, apiErr *types.NewAPIError) bool {
	return false
}

func shouldRetryOtherChannel(c *gin.Context, apiErr *types.NewAPIError) bool {
	if apiErr == nil {
		return false
	}
	if _, specificChannel := c.Get("specific_channel_id"); specificChannel {
		return false
	}
	if c.Writer != nil && c.Writer.Written() {
		return false
	}
	return true
}

// isTerminalRelayRequestError reports failures produced by this gateway about
// the request or the caller's account. Sending the same payload to another
// channel or fallback model cannot change the outcome.
func isTerminalRelayRequestError(apiErr *types.NewAPIError) bool {
	if apiErr == nil {
		return false
	}
	// An upstream provider's 402 (payment required / insufficient quota)
	// belongs to that provider account/channel; another channel or fallback
	// model may still serve the request. Never let it terminate the chain.
	if apiErr.StatusCode == http.StatusPaymentRequired {
		return false
	}
	// A failure with the same code from an upstream API belongs to that channel
	// (for example a provider's own 402 "insufficient_user_quota") and must not
	// be mistaken for a terminal error of this gateway's billing. Only local
	// NewAPIError failures stop the channel/fallback chain.
	if apiErr.GetErrorType() != types.ErrorTypeNewAPIError {
		return false
	}
	switch apiErr.GetErrorCode() {
	case types.ErrorCodeReadRequestBodyFailed,
		types.ErrorCodeBadRequestBody,
		types.ErrorCodeCountTokenFailed,
		types.ErrorCodeSensitiveWordsDetected,
		types.ErrorCodeInsufficientUserQuota,
		types.ErrorCodePreConsumeTokenQuotaFailed,
		types.ErrorCodeGenRelayInfoFailed:
		return true
	default:
		return false
	}
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"realtime"}, // WS 握手支持的协议，如果有使用 Sec-WebSocket-Protocol，则必须在此声明对应的 Protocol TODO add other protocol
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域
	},
}

func addUsedChannel(c *gin.Context, channelId int) {
	useChannel := c.GetStringSlice("use_channel")
	useChannel = append(useChannel, fmt.Sprintf("%d", channelId))
	c.Set("use_channel", useChannel)
}

func fastTokenCountMetaForPricing(request dto.Request) *types.TokenCountMeta {
	if request == nil {
		return &types.TokenCountMeta{}
	}
	meta := &types.TokenCountMeta{
		TokenType: types.TokenTypeTokenizer,
	}
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		maxCompletionTokens := lo.FromPtrOr(r.MaxCompletionTokens, uint(0))
		maxTokens := lo.FromPtrOr(r.MaxTokens, uint(0))
		if maxCompletionTokens > maxTokens {
			meta.MaxTokens = int(maxCompletionTokens)
		} else {
			meta.MaxTokens = int(maxTokens)
		}
	case *dto.OpenAIResponsesRequest:
		meta.MaxTokens = int(lo.FromPtrOr(r.MaxOutputTokens, uint(0)))
	case *dto.ClaudeRequest:
		meta.MaxTokens = int(lo.FromPtr(r.MaxTokens))
	case *dto.ImageRequest:
		// Pricing for image requests depends on ImagePriceRatio; safe to compute even when CountToken is disabled.
		return r.GetTokenCountMeta()
	case *dto.AudioRequest:
		return r.GetTokenCountMeta()
	default:
		// Best-effort: leave CombineText empty to avoid large allocations.
	}
	return meta
}

func pickTaggedChannel(retryParam *service.RetryParam, modelName string, useFloor, useNitro bool) *model.Channel {
	candidates := model.GetSatisfiedChannelsWithOptions(retryParam.TokenGroup, modelName, retryParam.IgnoredChannelIds, retryParam.SelectionOptions())
	if len(candidates) == 0 {
		return nil
	}
	best := candidates[0]
	bestDiscount := helper.GetChannelModelDiscount(best, modelName)
	bestLatency := effectiveChannelLatency(best)
	for _, ch := range candidates[1:] {
		if useFloor {
			d := helper.GetChannelModelDiscount(ch, modelName)
			if d < bestDiscount || (d == bestDiscount && effectiveChannelLatency(ch) < bestLatency) {
				best, bestDiscount, bestLatency = ch, d, effectiveChannelLatency(ch)
			}
			continue
		}
		if useNitro {
			lat := effectiveChannelLatency(ch)
			if lat < bestLatency {
				best, bestDiscount, bestLatency = ch, helper.GetChannelModelDiscount(ch, modelName), lat
			}
		}
	}
	return best
}

// channelContextLimit returns the configured context ceiling of a channel, or
// zero when the channel has no ceiling configured.
func channelContextLimit(channel *model.Channel) int {
	if channel == nil {
		return 0
	}
	caps := channel.GetSetting().Capabilities
	if caps == nil || caps.MaxContextTokens <= 0 {
		return 0
	}
	return caps.MaxContextTokens
}

// channelRequiredContextTokens estimates the context budget a request needs:
// the counted prompt tokens plus the maximum output tokens requested. The sum
// is saturated to MaxChannelContextTokens to avoid overflow.
func channelRequiredContextTokens(promptTokens int, meta *types.TokenCountMeta) int {
	if promptTokens < 0 {
		promptTokens = 0
	}
	maxOutput := 0
	if meta != nil {
		maxOutput = meta.MaxTokens
	}
	if maxOutput < 0 {
		maxOutput = 0
	}
	if maxOutput > dto.MaxChannelContextTokens || promptTokens > dto.MaxChannelContextTokens-maxOutput {
		return dto.MaxChannelContextTokens
	}
	return promptTokens + maxOutput
}

func effectiveChannelLatency(ch *model.Channel) int {
	if ch == nil || ch.ResponseTime <= 0 {
		return 1 << 30
	}
	return ch.ResponseTime
}

func getChannel(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) (*model.Channel, *types.NewAPIError) {
	if _, pinned := c.Get("specific_channel_id"); pinned && (slices.Contains(retryParam.IgnoredChannelIds, c.GetInt("channel_id")) || retryParam.IsChannelBlocked(c.GetInt("channel_id"))) {
		return nil, types.NewError(errors.New("requested channel is not eligible for this request"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if info.ChannelMeta == nil && !c.GetBool("prompt_model_routing") {
		_, pinnedChannel := c.Get("specific_channel_id")
		if len(retryParam.IgnoredChannelIds) == 0 || pinnedChannel {
			autoBan := c.GetBool("auto_ban")
			autoBanInt := 1
			if !autoBan {
				autoBanInt = 0
			}
			contextChannel, cacheErr := model.CacheGetChannel(c.GetInt("channel_id"))
			if cacheErr != nil || contextChannel == nil {
				contextChannel = &model.Channel{
					Id:      c.GetInt("channel_id"),
					Type:    c.GetInt("channel_type"),
					Name:    c.GetString("channel_name"),
					AutoBan: &autoBanInt,
				}
			}
			opts := retryParam.SelectionOptions()
			// The bootstrap channel is checked below after lazy input counting,
			// so an all-limited request gets the accurate context error.
			opts.RequiredContextTokens = 0
			if model.ChannelSupportsSelection(contextChannel, opts) {
				return contextChannel, nil
			}
			if pinnedChannel {
				return nil, types.NewErrorWithStatusCode(
					fmt.Errorf("channel #%d does not support this request", contextChannel.Id),
					types.ErrorCodeInvalidRequest,
					http.StatusBadRequest,
					types.ErrOptionWithSkipRetry(),
				)
			}
			// The pre-selected channel no longer matches the request
			// (capabilities or context ceiling); fall through to selection.
			retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, contextChannel.Id)
		}
	}

	// 1. Get model priority from Serverless cache
	serverlessPriority := service.GetServerlessPriority(info.OriginModelName)

	// 2. Fetch serverless deployment (if any) from cache
	serverlessChannel := service.GetActiveServerlessChannel(info.OriginModelName)

	var channel *model.Channel
	var selectGroup string
	var err error

	useFloor := c.GetBool("model_tag_floor")
	useNitro := c.GetBool("model_tag_nitro")

	// 3. Routing logic based on Priority
	if !useFloor && !useNitro && serverlessPriority == 1 && serverlessChannel != nil {
		// Serverless First, and we have an active deployment
		channel = serverlessChannel
	} else {
		// Channels First (or Serverless First but no active deployment)
		channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(retryParam)
		if err != nil {
			return nil, types.NewError(fmt.Errorf("获取分组 %s 下模型 %s 的可用渠道失败（retry）: %s", selectGroup, info.OriginModelName, err.Error()), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}

		// If Channels First failed, and we have an active serverless deployment, failover to serverless
		if channel == nil && serverlessPriority == 0 && serverlessChannel != nil {
			channel = serverlessChannel
		} else if channel == nil {
			return nil, types.NewError(fmt.Errorf("分组 %s 下模型 %s 的可用渠道不存在（retry）", selectGroup, info.OriginModelName), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		// :floor = cheapest provider for this model (min channel discount).
		// :nitro = fastest provider for this model (min response time).
		// Only for direct groups; "auto" keeps the default weighted selection.
		if channel != nil && (useFloor || useNitro) && retryParam.TokenGroup != "auto" {
			if best := pickTaggedChannel(retryParam, info.OriginModelName, useFloor, useNitro); best != nil {
				channel = best
			}
		}
	}

	info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)

	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName)
	if newAPIError != nil {
		retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
		return nil, newAPIError
	}
	return channel, nil
}

// providerRateLimitedError is the public relay answer when an upstream answers
// 429 or the proxy pool is cooling down. It deliberately carries no channel
// name or ID: those are private routing details and previously leaked into
// client-visible errors and usage logs.
func providerRateLimitedError() *types.NewAPIError {
	return types.NewErrorWithStatusCode(
		errors.New("provider rate limited"),
		types.ErrorCodeBadResponseStatusCode,
		http.StatusTooManyRequests,
		types.ErrOptionWithSkipRetry(),
	)
}

// moderationBlockedError converts a moderation verdict into the API error the
// caller receives. The classifier cancels the in-flight upstream request when
// the verdict is flagged or unavailable, so the raw transport error would
// otherwise say "context canceled" and hide the actual reason.
func moderationBlockedError(gate *moderationGate) *types.NewAPIError {
	if gate.unavailable() {
		return types.NewErrorWithStatusCode(
			errors.New("content moderation is temporarily unavailable"),
			types.ErrorCodeBadResponseStatusCode,
			http.StatusServiceUnavailable,
			types.ErrOptionWithSkipRetry(),
		)
	}
	return types.NewErrorWithStatusCode(
		fmt.Errorf("prompt rejected by content moderation: %s", gate.blockReason()),
		types.ErrorCodeSensitiveWordsDetected,
		http.StatusBadRequest,
		types.ErrOptionWithSkipRetry(),
	)
}

// nvidiaFunctionAccessRe matches the upstream NVIDIA NIM 404 returned when the
// API key's organization has no "Public API Endpoints" entitlement for the
// requested model. The UUID is a provider-internal function ID, not a client
// tool name, so rewriting request tools cannot fix it.
var nvidiaFunctionAccessRe = regexp.MustCompile(`(?i)function\s+'[0-9a-f-]{36}'\s*:\s*not found for account`)

func isUpstreamModelEntitlementError(raw *types.NewAPIError) bool {
	return raw != nil && raw.StatusCode == http.StatusNotFound && nvidiaFunctionAccessRe.MatchString(raw.Error())
}

func withUpstreamModelEntitlementHint(message string) string {
	if !nvidiaFunctionAccessRe.MatchString(message) {
		return message
	}
	return message + " (NVIDIA NIM: enable Public API Endpoints / model access for the NVIDIA account that owns this API key, or use another channel.)"
}

// classifyRelayAttemptFailure separates the error returned to the caller from
// the admin-only detail recorded in the fallback chain:
//   - a rate-limited channel or proxy keeps its full upstream error in the
//     chain while the caller gets a safe message without channel identity;
//   - a moderation rejection reports the moderation reason instead of the
//     resulting transport cancellation;
//   - a busy or unhealthy pool proxy belongs to this channel only: the error
//     is kept, the sticky context flag is cleared, and the loop is allowed to
//     try another channel or configured fallback model (never direct egress
//     for the same channel, which was excluded for this request).
func classifyRelayAttemptFailure(c *gin.Context, raw *types.NewAPIError, moderation *moderationGate) (public *types.NewAPIError, chain *types.NewAPIError) {
	if raw == nil {
		return nil, nil
	}
	public, chain = raw, raw
	if c.GetBool(channelapi.ProviderRateLimited) || public.StatusCode == http.StatusTooManyRequests {
		public = providerRateLimitedError()
	}
	if isUpstreamModelEntitlementError(public) {
		// Channel/model-specific entitlement problem: show an actionable
		// message while keeping the exact upstream error in the fallback chain
		// and allowing the next channel or model to serve the request.
		public = types.NewErrorWithStatusCode(
			errors.New("The upstream provider account does not have access to this model; try another channel or enable model access on the provider side."),
			types.ErrorCodeBadResponseStatusCode,
			http.StatusNotFound,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if moderation != nil && moderation.blocked() {
		public = moderationBlockedError(moderation)
		chain = public
	}
	if reason := c.GetString(channelapi.ProxyUnavailable); reason != "" {
		public = types.NewErrorWithStatusCode(
			errors.New(reason),
			types.ErrorCodeDoRequestFailed,
			http.StatusServiceUnavailable,
			types.ErrOptionWithSkipRetry(),
		)
		chain = public
		c.Set(channelapi.ProxyUnavailable, "")
	}
	return public, chain
}

func shouldRetry(c *gin.Context, openaiErr *types.NewAPIError, retryTimes int) bool {
	if openaiErr == nil {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if types.IsChannelError(openaiErr) {
		return true
	}
	if types.IsSkipRetryError(openaiErr) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	code := openaiErr.StatusCode
	if code >= 200 && code < 300 {
		return false
	}
	if code < 100 || code > 599 {
		return true
	}
	if operation_setting.IsAlwaysSkipRetryCode(openaiErr.GetErrorCode()) {
		return false
	}
	return operation_setting.ShouldRetryByStatusCode(code)
}

func recordRelayErrorLog(c *gin.Context, relayInfo *relaycommon.RelayInfo, err *types.NewAPIError) {
	if !constant.ErrorLogEnabled || !types.IsRecordErrorLog(err) {
		return
	}
	userId := c.GetInt("id")
	tokenName := c.GetString("token_name")
	// Usage logs must identify the model the client chose, never the fallback
	// model that ended up serving the request (or its channel mapping).
	// RequestedModelName keeps the client-facing model across fallbacks; the
	// served model is still recorded separately in admin_info.
	modelName := ""
	if relayInfo != nil {
		modelName = strings.TrimSpace(relayInfo.RequestedModelName)
	}
	if modelName == "" {
		modelName = strings.TrimSpace(c.GetString("client_requested_model"))
	}
	if modelName == "" {
		modelName = c.GetString("original_model")
	}
	tokenId := c.GetInt("token_id")
	userGroup := c.GetString("group")
	channelId := c.GetInt("channel_id")
	other := make(map[string]interface{})
	other["error_type"] = err.GetErrorType()
	other["error_code"] = err.GetErrorCode()
	other["status_code"] = err.StatusCode
	other["channel_id"] = channelId
	other["channel_name"] = c.GetString("channel_name")
	other["channel_type"] = c.GetInt("channel_type")
	adminInfo := make(map[string]interface{})
	adminInfo["use_channel"] = c.GetStringSlice("use_channel")
	isMultiKey := common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey)
	if isMultiKey {
		adminInfo["is_multi_key"] = true
		adminInfo["multi_key_index"] = common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
	}
	service.AppendChannelAffinityAdminInfo(c, adminInfo)
	if relayInfo != nil {
		if relayInfo.RequestedModelName != "" {
			other["requested_model"] = relayInfo.RequestedModelName
			adminInfo["requested_model"] = relayInfo.RequestedModelName
		}
		if relayInfo.OriginModelName != "" {
			other["served_model"] = relayInfo.OriginModelName
			adminInfo["served_model"] = relayInfo.OriginModelName
		}
		if len(relayInfo.FallbackChain) > 0 {
			adminInfo["fallback_chain"] = relayInfo.FallbackChain
		}
	}
	other["admin_info"] = adminInfo
	service.AttachRequestOrigin(c, other)
	startTime := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
	if startTime.IsZero() {
		startTime = time.Now()
	}
	useTimeSeconds := int(time.Since(startTime).Seconds())
	model.RecordErrorLog(c, userId, channelId, modelName, tokenName, err.MaskSensitiveErrorWithStatusCode(), tokenId, useTimeSeconds, common.GetContextKeyBool(c, constant.ContextKeyIsStream), userGroup, other)
}

func processChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError) {
	logger.LogError(c, fmt.Sprintf("channel error (channel #%d, status code: %d): %s", channelError.ChannelId, err.StatusCode, common.LocalLogPreview(err.Error())))
	// 不要使用context获取渠道信息，异步处理时可能会出现渠道信息不一致的情况
	// do not use context to get channel info, there may be inconsistent channel info when processing asynchronously
	if service.ShouldDisableChannel(err, channelError.ChannelType) && channelError.AutoBan {
		gopool.Go(func() {
			service.DisableChannel(channelError, err.ErrorWithStatusCode())
		})
	}
	recordRelayErrorLog(c, nil, err)
}

func RelayMidjourney(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatMjProxy, nil, nil)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"description": fmt.Sprintf("failed to generate relay info: %s", err.Error()),
			"type":        "upstream_error",
			"code":        4,
		})
		return
	}

	var mjErr *taskdto.MidjourneyResponse
	switch relayInfo.RelayMode {
	case relayconstant.RelayModeMidjourneyNotify:
		mjErr = relay.RelayMidjourneyNotify(c)
	case relayconstant.RelayModeMidjourneyTaskFetch, relayconstant.RelayModeMidjourneyTaskFetchByCondition:
		mjErr = relay.RelayMidjourneyTask(c, relayInfo.RelayMode)
	case relayconstant.RelayModeMidjourneyTaskImageSeed:
		mjErr = relay.RelayMidjourneyTaskImageSeed(c)
	case relayconstant.RelayModeSwapFace:
		mjErr = relay.RelaySwapFace(c, relayInfo)
	default:
		mjErr = relay.RelayMidjourneySubmit(c, relayInfo)
	}
	//err = relayMidjourneySubmit(c, relayMode)
	log.Println(mjErr)
	if mjErr != nil {
		statusCode := http.StatusBadRequest
		if mjErr.Code == 30 {
			mjErr.Result = "当前分组负载已饱和，请稍后再试，或升级账户以提升服务质量。"
			statusCode = http.StatusTooManyRequests
		}
		c.JSON(statusCode, gin.H{
			"description": fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result),
			"type":        "upstream_error",
			"code":        mjErr.Code,
		})
		channelId := c.GetInt("channel_id")
		logger.LogError(c, fmt.Sprintf("relay error (channel #%d, status code %d): %s", channelId, statusCode, fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)))
	}
}

func RelayNotImplemented(c *gin.Context) {
	err := types.OpenAIError{
		Message: "API not implemented",
		Type:    "new_api_error",
		Param:   "",
		Code:    "api_not_implemented",
	}
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": err,
	})
}

func RelayNotFound(c *gin.Context) {
	err := types.OpenAIError{
		Message: fmt.Sprintf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path),
		Type:    "invalid_request_error",
		Param:   "",
		Code:    "",
	}
	c.JSON(http.StatusNotFound, gin.H{
		"error": err,
	})
}

func RelayTaskFetch(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if taskErr := relay.RelayTaskFetch(c, relayInfo.RelayMode); taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

func RelayTask(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}

	if taskErr := relay.ResolveOriginTask(c, relayInfo); taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}
	if !middleware.ModelAccessAllowed(c, relayInfo.OriginModelName, true) {
		return
	}
	if !applyDiscordMediaClaim(c, relayInfo, "video") {
		return
	}
	windowRules := relayWindows(c, relayInfo)
	var queuedWindows []model.ModelWindow
	queued, _ := common.GetContextKeyType[*model.Task](c, queuedAdmissionKey)
	var capture *relayPayloadCapture
	if queued == nil {
		capture = beginRelayPayloadCapture(c, false)
		if capture != nil {
			defer capture.finish(relayInfo.OriginModelName)
		}
	}
	// Aepi videos require a local copy. Providers serving content by ID do
	// not. Recheck before dispatch, including a previously queued submission.
	if (queued != nil || common.GetContextKeyInt(c, constant.ContextKeyChannelType) == constant.ChannelTypeAepi) && aepi.IsVideoModel(relayInfo.OriginModelName) {
		if quotaErr := service.CheckVideoStorageQuota(relayInfo.UserId); quotaErr != nil {
			if queued != nil {
				failQueuedAepiTask(queued.ID, quotaErr.Error())
			}
			respondTaskError(c, service.TaskErrorWrapperLocal(quotaErr, "video_storage_quota", quotaErr.StatusCode))
			return
		}
	}
	if queued != nil {
		// No distributor ran on the internal replay. Force getChannel to select
		// a configured channel instead of using an empty first-attempt context.
		relayInfo.InitChannelMeta(c)
		// Admission already consumed the public submission's request. Preserve
		// its original UTC window even when the queue crossed a reset.
		queuedWindows = queued.PrivateData.ModelWindows
		windowRules = nil
	}
	hold, limitErr := reserveRelayWindows(c, relayInfo, windowRules, nil, 0)
	if limitErr != nil {
		c.JSON(limitErr.StatusCode, gin.H{"error": limitErr.ToOpenAIError()})
		return
	}
	accepted := false
	defer func() { finishRelayWindows(c, hold, accepted) }()

	// Aepi's ten-concurrent-job ceiling: park the submission as a QUEUED task
	// and return the same public id the client will poll; a dispatcher admits
	// it FIFO when a slot frees.
	if enqueued, taskErr := relay.EnqueueAepiRelay(c, relayInfo, hold.Snapshot()); enqueued != nil {
		accepted = true
		if capture != nil {
			capture.request.VideoTaskID = enqueued.TaskID
		}
		logger.LogInfo(c, fmt.Sprintf("aepi queue: parked task %s for model %s (slots exhausted)", enqueued.TaskID, relayInfo.OriginModelName))
		c.JSON(http.StatusAccepted, enqueued)
		return
	} else if taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}

	var result *relay.TaskSubmitResult
	var taskErr *taskdto.TaskError
	// The last non-local (upstream or infrastructure) error seen by RelayTaskSubmit.
	// Kept so the final getChannel failure - which just means "the retry loop
	// consumed every candidate" - reports the real reason instead of the generic
	// "model has no available channel (retry)" wrapper.
	var previousTaskErr *taskdto.TaskError
	defer func() {
		if taskErr != nil && relayInfo.Billing != nil {
			relayInfo.Billing.Refund(c)
		}
	}()

	// Configured video fallback models, in order. When the current model
	// cannot serve (its channels are disabled, e.g. Aepi auto-disable) or
	// every attempt answered with a non-local upstream error, the relay
	// walks this list. The chat fallback's "every enabled model" sweep is
	// deliberately NOT applied here.
	fbState := newTaskVideoFallbackState(relayInfo)
	multiKeyRT := &multiKeyRuntime{}

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  relayInfo.TokenGroup,
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}

	for {
		// False when the current model exhausted its channels; drives the
		// fallback decision at the end of the pass.
		channelUnavailable := false
		for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
			if c.Request.Context().Err() != nil {
				taskErr = service.TaskErrorWrapperLocal(errors.New("client request canceled"), "request_canceled", 499)
				break
			}
			var channel *model.Channel

			if multiKeyRT.pending != nil && multiKeyRT.pendingModel == relayInfo.OriginModelName {
				channel = multiKeyRT.pending
				multiKeyRT.pending = nil
				fresh, cacheErr := model.CacheGetChannel(channel.Id)
				if cacheErr != nil || fresh == nil || fresh.Status != common.ChannelStatusEnabled || !model.ChannelSupportsSelection(fresh, retryParam.SelectionOptions()) {
					retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
					retryParam.SetRetry(-1)
					continue
				}
				channel = fresh
				if setupErr := middleware.SetupContextForSelectedChannelWithKeyExclusions(c, channel, relayInfo.OriginModelName, multiKeyRT.excluded); setupErr != nil {
					taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_channel_failed", http.StatusServiceUnavailable)
					break
				}
			} else if lockedCh, ok := relayInfo.LockedChannel.(*model.Channel); ok && lockedCh != nil {
				channel = lockedCh
				if retryParam.GetRetry() > 0 {
					if setupErr := middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName); setupErr != nil {
						taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_locked_channel_failed", http.StatusInternalServerError)
						break
					}
				}
			} else {
				var channelErr *types.NewAPIError
				channel, channelErr = getChannel(c, relayInfo, retryParam)
				if channelErr != nil {
					channelUnavailable = true
					logger.LogError(c, channelErr.Error())
					if previousTaskErr != nil {
						// Every channel with an upstream answer was skipped while
						// retrying, so the pool looks "empty" now. The informative
						// error is the previous task error, not this wrapper.
						logger.LogError(c, fmt.Sprintf("task submit failed after exhausting channels (retries=%d): %s", retryParam.GetRetry(), previousTaskErr.Error))
						taskErr = previousTaskErr
						break
					}
					taskErr = service.TaskErrorWrapperLocal(channelErr.Err, "get_channel_failed", http.StatusInternalServerError)
					break
				}
			}

			relayInfo.PriceData.AddOtherRatio("channel_discount", helper.GetChannelModelDiscount(channel, relayInfo.GetBillingModelName()))
			addUsedChannel(c, channel.Id)
			bodyStorage, bodyErr := common.GetBodyStorage(c)
			if bodyErr != nil {
				if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
					taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusRequestEntityTooLarge)
				} else {
					taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusBadRequest)
				}
				break
			}
			c.Request.Body = io.NopCloser(bodyStorage)

			result, taskErr = relay.RelayTaskSubmit(c, relayInfo)
			if taskErr == nil {
				break
			}
			if c.Request.Context().Err() != nil {
				taskErr = service.TaskErrorWrapperLocal(errors.New("client request canceled"), "request_canceled", 499)
				break
			}
			if c.GetBool(channelapi.ProviderRateLimited) || taskErr.StatusCode == http.StatusTooManyRequests || taskErr.UpstreamStatusCode == http.StatusTooManyRequests {
				// A 429 belongs to one channel (or proxy exit). Surface a safe
				// message without channel identity and let the shared task
				// failure path exclude the channel and try the next one or the
				// configured fallback model.
				taskErr = &taskdto.TaskError{
					Code:               "rate_limited",
					Message:            "provider rate limited",
					StatusCode:         http.StatusTooManyRequests,
					Error:              errors.New("provider rate limited"),
					UpstreamStatusCode: http.StatusTooManyRequests,
				}
			} else if reason := c.GetString(channelapi.ProxyUnavailable); reason != "" {
				taskErr = service.TaskErrorWrapperLocal(errors.New(reason), "proxy_unavailable", http.StatusServiceUnavailable)
				respondTaskError(c, taskErr)
				return
			} else if channelapi.DiscordRelay(c) && !channelapi.DiscordRelayMayFallBack(c, taskErr.StatusCode) {
				respondTaskError(c, taskErr)
				return
			}

			channelIgnored := false
			if !taskErr.LocalError {
				previousTaskErr = taskErr
				if constant.ErrorLogEnabled {
					// Upstream task failures were previously invisible: the final
					// getChannel exhaustion masked the real reason, so nothing
					// reached the error log. Record them like chat relay errors.
					recordRelayErrorLog(c, relayInfo, types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode))
				}
				chTaskErr := *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey,
					common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan())
				if chTaskErr.IsMultiKey {
					if service.ShouldDisableChannel(types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode), chTaskErr.ChannelType) && chTaskErr.AutoBan {
						model.UpdateChannelStatus(channel.Id, chTaskErr.UsingKey, common.ChannelStatusAutoDisabled, types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode).ErrorWithStatusCode())
					}
				} else if service.ShouldDisableChannel(types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode), chTaskErr.ChannelType) && chTaskErr.AutoBan {
					processChannelError(c,
						chTaskErr,
						types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode))
				}
				if chTaskErr.IsMultiKey && multiKeyRT.retry(c, relayInfo.OriginModelName, channel, types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode)) {
					retryParam.SetRetry(-1)
					continue
				}
				retryParam.IgnoredChannelIds = append(retryParam.IgnoredChannelIds, channel.Id)
				channelIgnored = true
			}

			if channelIgnored {
				if relayInfo.LockedChannel != nil {
					break // A remix cannot move to another channel after key exhaustion.
				}
				// The failed channel is excluded for this request; reset the
				// retry counter so the next channel of the same model is tried
				// before giving up on the model. The post statement increments
				// -1 back to 0.
				retryParam.SetRetry(-1)
				continue
			}
			if !shouldRetryTaskRelay(c, channel.Id, taskErr, common.RetryTimes-retryParam.GetRetry()) {
				break
			}
		}

		if taskErr == nil {
			break
		}
		// The current model cannot serve; walk the configured fallback
		// models in order before surfacing the error.
		if advanceTaskVideoFallback(c, relayInfo, retryParam, fbState, channelUnavailable, previousTaskErr, taskErr) {
			rules := fallbackWindows(c, relayInfo, windowRules)
			rules = slices.DeleteFunc(rules, func(rule setting.ModelWindowRule) bool {
				return slices.ContainsFunc(queuedWindows, func(held model.ModelWindow) bool { return held.RuleID == rule.ID })
			})
			next, limitErr := reserveRelayWindows(c, relayInfo, rules, hold, 0)
			if limitErr != nil {
				c.JSON(limitErr.StatusCode, gin.H{"error": limitErr.ToOpenAIError()})
				return
			}
			hold = next
			continue
		}
		break
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}

	// ── 成功：结算 + 日志 + 插入任务 ──
	if taskErr == nil {
		accepted = true
		// The request's durable hold transfers to the async task. Retain it
		// even if submission accounting or task insertion fails.
		c.Set(common.WalletTransferHoldRetainContextKey, true)
		settlementNeedsReview := false
		if settleErr := service.SettleBilling(c, relayInfo, result.Quota); settleErr != nil {
			settlementNeedsReview = true
			common.SysError("settle task billing error: " + settleErr.Error())
		}
		service.LogTaskConsumption(c, relayInfo)

		task := model.InitTask(result.Platform, relayInfo)
		task.PrivateData.DiscordMediaID = c.GetString(discordMediaIDContextKey)
		task.PrivateData.ModelWindows = append(slices.Clone(queuedWindows), hold.Snapshot()...)
		task.PrivateData.WalletHoldID = c.GetString(common.WalletTransferHoldContextKey)
		task.PrivateData.WalletHoldNeedsReview = settlementNeedsReview
		task.PrivateData.UpstreamTaskID = result.UpstreamTaskID
		task.PrivateData.BillingSource = relayInfo.BillingSource
		task.PrivateData.SubscriptionId = relayInfo.SubscriptionId
		if relayInfo.Billing != nil {
			task.PrivateData.ReferralQuota = relayInfo.Billing.ReferralConsumedQuota()
		}
		task.PrivateData.TokenId = relayInfo.TokenId
		task.PrivateData.NodeName = common.NodeName
		if bs, ok := relayInfo.Billing.(*service.BillingSession); ok {
			task.PrivateData.ReferralQuota = bs.ReferralConsumedQuota()
			task.PrivateData.ReferralDisplay = bs.ReferralConsumedDisplay()
		}
		task.PrivateData.BillingContext = &model.TaskBillingContext{
			VideoResolution: c.GetString("video_resolution"),
			VideoSeconds:    c.GetInt("video_seconds"),
			ModelPrice:      relayInfo.PriceData.ModelPrice,
			GroupRatio:      relayInfo.PriceData.GroupRatioInfo.GroupRatio,
			ModelRatio:      relayInfo.PriceData.ModelRatio,
			OtherRatios:     relayInfo.PriceData.OtherRatios(),
			OriginModelName: relayInfo.OriginModelName,
			PerCallBilling:  common.StringsContains(constant.TaskPricePatches, relayInfo.OriginModelName) || relayInfo.PriceData.UsePrice,
		}
		task.Quota = result.Quota
		task.Data = result.TaskData
		task.Action = relayInfo.Action
		if queued != nil {
			if err := queued.AdmitTask(task); err != nil {
				common.SysError(fmt.Sprintf("record admitted task %d: %v", queued.ID, err))
			}
		} else if insertErr := task.Insert(); insertErr != nil {
			common.SysError("insert task error: " + insertErr.Error())
		} else if capture != nil {
			capture.request.VideoTaskID = task.TaskID
		}
	}

	if taskErr != nil {
		// Aepi storm: upstream keeps answering 5xx after every inline
		// retry is exhausted. Park the submission in the queue and keep
		// trying for fifteen minutes instead of failing the user.
		if parked := relay.TryParkAepiUpstreamFailure(c, relayInfo, taskErr, append(slices.Clone(queuedWindows), hold.Snapshot()...)); parked != nil {
			accepted = true
			if capture != nil {
				capture.request.VideoTaskID = parked.TaskID
			}
			c.JSON(http.StatusAccepted, parked)
			return
		}
		respondTaskError(c, taskErr)
	}
}

// respondTaskError 统一输出 Task 错误响应（含 429 限流提示改写）
func respondTaskError(c *gin.Context, taskErr *taskdto.TaskError) {
	if taskErr.StatusCode == http.StatusTooManyRequests {
		taskErr.Message = "The upstream for this group is saturated right now - please try again in a little while."
	}
	c.JSON(taskErr.StatusCode, taskErr)
}

func shouldRetryTaskRelay(c *gin.Context, channelId int, taskErr *taskdto.TaskError, retryTimes int) bool {
	if taskErr == nil || taskErr.LocalError {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	if taskErr.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if taskErr.StatusCode == 307 {
		return true
	}
	if taskErr.StatusCode/100 == 5 {
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			return false
		}
		return true
	}
	if taskErr.StatusCode == http.StatusBadRequest {
		return false
	}
	if taskErr.StatusCode == 408 {
		// azure处理超时不重试
		return false
	}
	if taskErr.LocalError {
		return false
	}
	if taskErr.StatusCode/100 == 2 {
		return false
	}
	return true
}
