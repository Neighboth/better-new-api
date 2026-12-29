package controller

import (
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

// combinedModelRuntime advances only within one selected channel. Once its
// variants are exhausted, the ordinary same-model channel loop resumes.
type combinedModelRuntime struct {
	pending      *model.Channel
	pendingModel string
	states       map[int]map[string]*combinedVariantState
	current      *combinedVariantState
}

type combinedVariantState struct {
	index         int
	attemptedKeys []int
}

func (s *combinedModelRuntime) selectVariant(c *gin.Context, info *relaycommon.RelayInfo, channel *model.Channel, contextTokens int) bool {
	info.SelectedVariantName = ""
	s.current = nil
	config, combined := channel.GetSetting().CombinedModels[info.OriginModelName]
	if !combined {
		return true
	}
	if s.states == nil {
		s.states = make(map[int]map[string]*combinedVariantState)
	}
	if s.states[channel.Id] == nil {
		s.states[channel.Id] = make(map[string]*combinedVariantState)
	}
	state := s.states[channel.Id][info.OriginModelName]
	if state == nil {
		state = &combinedVariantState{}
		s.states[channel.Id][info.OriginModelName] = state
	}
	for index := state.index; index < len(config.Variants); index++ {
		variant := config.Variants[index]
		if variant.MaxContextTokens > 0 && contextTokens > variant.MaxContextTokens {
			continue
		}
		if isModelBlockedForUser(variant.Model, userBlockedModels(info)) || !middleware.ModelAccessAllowed(c, variant.Model, false) {
			continue
		}
		if state.index != index {
			state.attemptedKeys = nil
		}
		state.index = index
		s.current = state
		info.SelectedVariantName = variant.Model
		return true
	}
	return false
}

func (s *combinedModelRuntime) advance(info *relaycommon.RelayInfo, channel *model.Channel) bool {
	config, combined := channel.GetSetting().CombinedModels[info.OriginModelName]
	if !combined || s.current == nil || s.current.index+1 >= len(config.Variants) {
		return false
	}
	s.current.index++
	s.current.attemptedKeys = nil
	s.pending = channel
	s.pendingModel = info.OriginModelName
	return true
}

// Exhaust each enabled key for this variant before advancing to the next one.
func (s *combinedModelRuntime) retryKey(c *gin.Context, info *relaycommon.RelayInfo, channel *model.Channel) bool {
	if s.current == nil || !channel.ChannelInfo.IsMultiKey {
		return false
	}
	s.current.attemptedKeys = append(s.current.attemptedKeys, common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex))
	for index := range channel.GetKeys() {
		status, set := channel.ChannelInfo.MultiKeyStatusList[index]
		if (!set || status == common.ChannelStatusEnabled) && !slices.Contains(s.current.attemptedKeys, index) {
			s.pending = channel
			s.pendingModel = info.OriginModelName
			return true
		}
	}
	return false
}

// Context limits also apply when an optionally exposed variant is requested
// directly. A channel-wide ceiling is always an additional constraint.
func combinedModelContextLimit(channel *model.Channel, name string) int {
	limit := 0
	for _, variant := range channel.ModelVariants(name) {
		if variant.MaxContextTokens == 0 {
			limit = 0
			break
		}
		limit = max(limit, variant.MaxContextTokens)
	}
	if ceiling := channelContextLimit(channel); ceiling > 0 && (limit == 0 || ceiling < limit) {
		limit = ceiling
	}
	return limit
}
