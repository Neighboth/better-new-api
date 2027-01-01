package service

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

var ErrAgentClientRequired = errors.New("the available channel requires an agent client; enable agent tools in Playground or use a supported coding agent")

type RetryParam struct {
	Ctx               *gin.Context
	TokenGroup        string
	ModelName         string
	RequestPath       string
	Retry             *int
	resetNextTry      bool
	IgnoredChannelIds []int
	// AttemptedKeys tracks how many distinct keys of a multi-key channel
	// have been tried in the current request, so a multi-key channel can
	// stay in the rotation until either every key fails or its pool
	// is exhausted.
	AttemptedKeys map[int]int
	// BlockedChannelIds are the channels the user blocked in the profile
	// settings; they are excluded exactly like the channels that already
	// failed in this request.
	BlockedChannelIds []int
	// IsAgentClient marks a request from a known agent/CLI client so
	// agent-only channels become eligible.
	IsAgentClient bool
	// StreamRequest marks a streaming client request.
	StreamRequest bool
	// RequiredContextTokens is the estimated prompt plus requested output
	// tokens used to enforce per-channel context ceilings. Zero skips it.
	RequiredContextTokens int
}

// SelectionOptions builds channel selection options from the retry parameters
// and the current request context.
func (p *RetryParam) SelectionOptions() model.ChannelSelectionOptions {
	opts := model.ChannelSelectionOptions{
		RequestPath:           p.RequestPath,
		Model:                 p.ModelName,
		IsAgentClient:         p.IsAgentClient,
		StreamRequest:         p.StreamRequest,
		RequiredContextTokens: p.RequiredContextTokens,
	}
	if p.Ctx != nil {
		opts.AllowChatToResponses = p.RequestPath == "/pg/chat/completions"
		opts.IsAgentClient = opts.IsAgentClient || p.Ctx.GetBool("playground_agent_request")
		if p.Ctx.Request != nil && !opts.IsAgentClient {
			opts.IsAgentClient = model.IsAgentRequest(p.Ctx.Request)
		}
		if isStream, ok := p.Ctx.Get(string(constant.ContextKeyIsStream)); ok {
			if streamVal, ok := isStream.(bool); ok && streamVal {
				opts.StreamRequest = true
			}
		}
	}
	return opts
}

// ignoredChannelIds returns the failed channels plus the channels the user
// blocked. Selection never routes a request through one of them.
func (p *RetryParam) ignoredChannelIds() []int {
	if len(p.BlockedChannelIds) == 0 {
		return p.IgnoredChannelIds
	}
	merged := make([]int, 0, len(p.IgnoredChannelIds)+len(p.BlockedChannelIds))
	merged = append(merged, p.IgnoredChannelIds...)
	merged = append(merged, p.BlockedChannelIds...)
	return merged
}

// IsChannelBlocked reports whether the user blocked this channel.
func (p *RetryParam) IsChannelBlocked(channelId int) bool {
	for _, id := range p.BlockedChannelIds {
		if id == channelId {
			return true
		}
	}
	return false
}

func (p *RetryParam) GetRetry() int {
	if p.Retry == nil {
		return 0
	}
	return *p.Retry
}

func (p *RetryParam) SetRetry(retry int) {
	p.Retry = &retry
}

func (p *RetryParam) IncreaseRetry() {
	if p.resetNextTry {
		p.resetNextTry = false
		return
	}
	if p.Retry == nil {
		p.Retry = new(int)
	}
	*p.Retry++
}

func (p *RetryParam) ResetRetryNextTry() {
	p.resetNextTry = true
}

// CacheGetRandomSatisfiedChannel tries to get a random channel that satisfies the requirements.
// 尝试获取一个满足要求的随机渠道。
//
// For "auto" tokenGroup with cross-group Retry enabled:
// 对于启用了跨分组重试的 "auto" tokenGroup：
//
//   - Each group will exhaust all its priorities before moving to the next group.
//     每个分组会用完所有优先级后才会切换到下一个分组。
//
//   - Uses ContextKeyAutoGroupIndex to track current group index.
//     使用 ContextKeyAutoGroupIndex 跟踪当前分组索引。
//
//   - Uses ContextKeyAutoGroupRetryIndex to track the global Retry count when current group started.
//     使用 ContextKeyAutoGroupRetryIndex 跟踪当前分组开始时的全局重试次数。
//
//   - priorityRetry = Retry - startRetryIndex, represents the priority level within current group.
//     priorityRetry = Retry - startRetryIndex，表示当前分组内的优先级级别。
//
//   - When GetRandomSatisfiedChannel returns nil (priorities exhausted), moves to next group.
//     当 GetRandomSatisfiedChannel 返回 nil（优先级用完）时，切换到下一个分组。
//
// Example flow (2 groups, each with 2 priorities, RetryTimes=3):
// 示例流程（2个分组，每个有2个优先级，RetryTimes=3）：
//
//	Retry=0: GroupA, priority0 (startRetryIndex=0, priorityRetry=0)
//	         分组A, 优先级0
//
//	Retry=1: GroupA, priority1 (startRetryIndex=0, priorityRetry=1)
//	         分组A, 优先级1
//
//	Retry=2: GroupA exhausted → GroupB, priority0 (startRetryIndex=2, priorityRetry=0)
//	         分组A用完 → 分组B, 优先级0
//
//	Retry=3: GroupB, priority1 (startRetryIndex=2, priorityRetry=1)
//	         分组B, 优先级1
func CacheGetRandomSatisfiedChannel(param *RetryParam) (*model.Channel, string, error) {
	var channel *model.Channel
	var err error
	selectGroup := param.TokenGroup
	userGroup := common.GetContextKeyString(param.Ctx, constant.ContextKeyUserGroup)

	if param.TokenGroup == "auto" {
		autoGroups := GetRequestAutoGroups(param.Ctx, userGroup)
		if len(autoGroups) == 0 {
			return nil, selectGroup, errors.New("auto groups is not enabled")
		}

		// startGroupIndex: the group index to start searching from
		// startGroupIndex: 开始搜索的分组索引
		startGroupIndex := 0
		// crossGroupRetry := common.GetContextKeyBool(param.Ctx, constant.ContextKeyTokenCrossGroupRetry) // Unused now since we exhaust naturally

		if lastGroupIndex, exists := common.GetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex); exists {
			if idx, ok := lastGroupIndex.(int); ok {
				startGroupIndex = idx
			}
		}

		for i := startGroupIndex; i < len(autoGroups); i++ {
			autoGroup := autoGroups[i]

			logger.LogDebug(param.Ctx, "Auto selecting group: %s, ignored channels: %v", autoGroup, param.IgnoredChannelIds)

			channel, _ = model.GetRandomSatisfiedChannelWithOptions(autoGroup, param.ModelName, param.ignoredChannelIds(), param.SelectionOptions())
			if channel == nil {
				// Current group has no available channel for this model, try next group
				// 当前分组没有该模型的可用渠道，尝试下一个分组
				logger.LogDebug(param.Ctx, "No available channel in group %s for model %s, trying next group", autoGroup, param.ModelName)
				// 重置状态以尝试下一个分组
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupRetryIndex, 0)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				continue
			}
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, autoGroup)
			selectGroup = autoGroup
			logger.LogDebug(param.Ctx, "Auto selected group: %s", autoGroup)

			// Stay in current group, save current state
			// 保持在当前分组，保存当前状态
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i)

			break
		}
	} else {
		channel, err = model.GetRandomSatisfiedChannelWithOptions(param.TokenGroup, param.ModelName, param.ignoredChannelIds(), param.SelectionOptions())
		if err != nil {
			return nil, param.TokenGroup, err
		}
	}
	if channel == nil && !param.SelectionOptions().IsAgentClient {
		groups := []string{param.TokenGroup}
		if param.TokenGroup == "auto" {
			groups = GetRequestAutoGroups(param.Ctx, userGroup)
		}
		opts := param.SelectionOptions()
		opts.IsAgentClient = true
		for _, group := range groups {
			candidate, checkErr := model.GetRandomSatisfiedChannelWithOptions(group, param.ModelName, param.ignoredChannelIds(), opts)
			if checkErr != nil {
				return nil, selectGroup, checkErr
			}
			if candidate != nil {
				return nil, group, ErrAgentClientRequired
			}
		}
	}
	return channel, selectGroup, nil
}
