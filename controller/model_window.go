package controller

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

func relayWindows(c *gin.Context, info *relaycommon.RelayInfo) []setting.ModelWindowRule {
	if common.GetContextKeyBool(c, constant.ContextKeyFreeInternalRequest) {
		return nil
	}
	rules := setting.ModelWindowsFor(info.UserGroup, service.ParseModelTags(info.OriginModelName).Base)
	if info.SelectedVariantName != "" && info.SelectedVariantName != info.OriginModelName {
		rules = append(rules, setting.ModelWindowsFor(info.UserGroup, info.SelectedVariantName)...)
	}
	return rules
}

// Keep the requested model's rules on fallback, but charge a shared selector
// only once. A failed intermediate model must not spend a third budget.
func fallbackWindows(c *gin.Context, info *relaycommon.RelayInfo, original []setting.ModelWindowRule) []setting.ModelWindowRule {
	rules := append(slices.Clone(original), relayWindows(c, info)...)
	slices.SortFunc(rules, func(a, b setting.ModelWindowRule) int { return strings.Compare(a.ID, b.ID) })
	return slices.CompactFunc(rules, func(a, b setting.ModelWindowRule) bool { return a.ID == b.ID })
}

func reserveRelayWindows(c *gin.Context, info *relaycommon.RelayInfo, rules []setting.ModelWindowRule, previous *model.ModelWindowHold, input int) (*model.ModelWindowHold, *types.NewAPIError) {
	if len(rules) == 0 && previous == nil {
		return nil, nil
	}
	if info.RelayFormat == relaycommon.RelayFormatDeepgramNative {
		hold, err := model.ReserveTaskWindows(previous, info.UserId, rules, time.Now().Unix())
		if err == nil {
			info.WindowOutputBudget = hold.OutputBudget
			return hold, nil
		}
		var hit *model.WindowLimitError
		if errors.As(err, &hit) {
			c.Header("Retry-After", strconv.FormatInt(hit.RetryAfter, 10))
			return nil, types.NewErrorWithStatusCode(hit, "model_window_exceeded", http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
		}
		logger.LogError(c, "model window reservation: "+err.Error())
		return nil, types.NewErrorWithStatusCode(errors.New("model quota unavailable"), "model_window_unavailable", http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	choices, output := 1, 0
	switch req := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		choices = lo.FromPtrOr(req.N, 1)
		output = int(max(lo.FromPtr(req.MaxCompletionTokens), lo.FromPtr(req.MaxTokens)))
	case *dto.GeminiChatRequest:
		choices = lo.FromPtrOr(req.GenerationConfig.CandidateCount, 1)
		output = int(lo.FromPtr(req.GenerationConfig.MaxOutputTokens))
	case *dto.ClaudeRequest:
		output = int(max(lo.FromPtr(req.MaxTokens), lo.FromPtr(req.MaxTokensToSample)))
	case *dto.OpenAIResponsesRequest:
		output = int(lo.FromPtr(req.MaxOutputTokens))
	}
	if choices < 1 || choices > helper.MaxTokensLimit || output < 0 || output > helper.MaxTokensLimit/choices {
		return nil, types.NewErrorWithStatusCode(errors.New("invalid candidate count or combined output limit"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	var hold *model.ModelWindowHold
	var err error
	if info.TaskRelayInfo != nil && info.Request == nil {
		hold, err = model.ReserveTaskWindows(previous, info.UserId, rules, time.Now().Unix())
	} else {
		hold, err = model.ReplaceModelWindows(previous, info.UserId, rules, input, output, choices, time.Now().Unix())
	}
	if err == nil {
		info.WindowOutputBudget = hold.OutputBudget
		return hold, nil
	}
	var hit *model.WindowLimitError
	if errors.As(err, &hit) {
		c.Header("Retry-After", strconv.FormatInt(hit.RetryAfter, 10))
		return nil, types.NewErrorWithStatusCode(hit, "model_window_exceeded", http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
	}
	logger.LogError(c, "model window reservation: "+err.Error())
	return nil, types.NewErrorWithStatusCode(errors.New("model quota unavailable"), "model_window_unavailable", http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
}

func finishRelayWindows(c *gin.Context, hold *model.ModelWindowHold, success bool) {
	if hold == nil {
		return
	}
	value, _ := c.Get(service.WindowUsageKey)
	usage, _ := value.(*model.WindowUsage)
	if err := hold.Finish(success, usage); err != nil {
		logger.LogError(c, "model window settlement: "+err.Error())
	}
}
