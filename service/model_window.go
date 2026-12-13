package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

const WindowUsageKey = "model_window_usage"

func recordWindowUsage(c *gin.Context, usage *dto.Usage) {
	if c == nil || usage == nil || common.GetContextKeyBool(c, constant.ContextKeyLocalCountTokens) {
		return
	}
	input, output := max(usage.InputTokens, usage.PromptTokens), max(usage.OutputTokens, usage.CompletionTokens)
	if max(input, output, usage.TotalTokens) > 0 {
		c.Set(WindowUsageKey, &model.WindowUsage{Input: int64(input), Output: int64(output), Total: int64(usage.TotalTokens)})
	}
}
