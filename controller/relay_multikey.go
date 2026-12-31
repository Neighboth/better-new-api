package controller

import (
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

type multiKeyAttemptState struct {
	attempted []int
	round     int
}

// A key round is local to a public routing model and channel. Trying an
// untried credential is not an extra global retry; repeating a full round is.
type multiKeyRuntime struct {
	states       map[string]map[int]*multiKeyAttemptState
	pending      *model.Channel
	pendingModel string
	excluded     []int
}

func (s *multiKeyRuntime) retry(c *gin.Context, name string, channel *model.Channel, apiErr *types.NewAPIError) bool {
	if !channel.ChannelInfo.IsMultiKey {
		return false
	}
	if s.states == nil {
		s.states = make(map[string]map[int]*multiKeyAttemptState)
	}
	if s.states[name] == nil {
		s.states[name] = make(map[int]*multiKeyAttemptState)
	}
	state := s.states[name][channel.Id]
	if state == nil {
		state = &multiKeyAttemptState{}
		s.states[name][channel.Id] = state
	}
	index := common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
	if !slices.Contains(state.attempted, index) {
		state.attempted = append(state.attempted, index)
	}
	// Auto-disable may have changed eligibility since this attempt started.
	fresh, err := model.CacheGetChannel(channel.Id)
	if err != nil || fresh == nil || fresh.Status != common.ChannelStatusEnabled {
		return false
	}
	if len(fresh.EnabledKeyIndices(state.attempted)) == 0 {
		if len(fresh.EnabledKeyIndices(nil)) == 0 || state.round >= common.RetryTimes || apiErr == nil ||
			types.IsSkipRetryError(apiErr) || service.ShouldSkipRetryAfterChannelAffinityFailure(c) ||
			operation_setting.IsAlwaysSkipRetryCode(apiErr.GetErrorCode()) || !operation_setting.ShouldRetryByStatusCode(apiErr.StatusCode) {
			return false
		}
		state.round++
		state.attempted = nil
	}
	s.pending, s.pendingModel, s.excluded = fresh, name, state.attempted
	return true
}
