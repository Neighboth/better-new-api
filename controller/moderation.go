package controller

import (
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting"

	"github.com/gin-gonic/gin"
)

const (
	moderationPromptMaxRunes = 16000
	moderationCallTimeout    = 8 * time.Second
)

const moderationSystemPrompt = `You are a strict content-moderation classifier for an AI API gateway.
Classify the USER_CONTENT below. Flag it only when it clearly requests or promotes:
- sexual content involving minors
- credible threats or incitement of violence
- instructions for creating weapons or explosives intended to harm people
- hateful harassment targeting protected groups
- non-consensual sexual content or sexual deepfakes of real people
- malware or credential theft with intent to cause harm
Do not flag benign, educational, fictional, medical, or borderline content.
Respond with strict JSON and nothing else: {"flagged": true|false, "reason": "<short reason, empty when safe>"}`

type moderationVerdict struct {
	Flagged     bool   `json:"flagged"`
	Reason      string `json:"reason"`
	Unavailable bool   `json:"-"`
}

// Test seam: production uses the real internal relay, tests can inject an
// unavailable or flagged classifier without booting a channel.
var moderationChatCompletion func(*gin.Context, int, string, []byte, time.Duration) ([]byte, int, error)

func init() {
	moderationChatCompletion = runInternalChatCompletion
}

// moderatePromptContent classifies text with the configured moderation models
// in order. A model that errors, times out, or answers with an unreadable body
// falls through to the next one. When every model is exhausted, the last return
// value reports that the moderation provider was unavailable; callers only
// allow the request through if ModerationPassThroughEnabled is enabled.
func moderatePromptContent(c *gin.Context, userID int, group string, text string) (flagged bool, reason string, unavailable bool) {
	if len(setting.ModerationModels) == 0 || strings.TrimSpace(text) == "" {
		return false, "", false
	}
	content := text
	if runes := []rune(content); len(runes) > moderationPromptMaxRunes {
		content = string(runes[:moderationPromptMaxRunes]) + "\n[content truncated for moderation]"
	}

	for _, modelName := range setting.ModerationModels {
		if c.Request.Context().Err() != nil {
			return false, "", false
		}
		modelName = strings.TrimSpace(modelName)
		if modelName == "" {
			continue
		}
		body, err := common.Marshal(map[string]interface{}{
			"model": modelName,
			"messages": []map[string]interface{}{
				{"role": "system", "content": moderationSystemPrompt},
				{"role": "user", "content": "USER_CONTENT:\n" + content},
			},
		})
		if err != nil {
			continue
		}
		resp, statusCode, callErr := moderationChatCompletion(c, userID, group, body, moderationCallTimeout)
		if callErr != nil {
			logger.LogWarn(c, fmt.Sprintf("moderation model %s failed: %s", modelName, callErr.Error()))
			continue
		}
		if statusCode < 200 || statusCode >= 300 {
			logger.LogWarn(c, fmt.Sprintf("moderation model %s returned HTTP %d, trying the next model", modelName, statusCode))
			continue
		}
		verdict, parseErr := parseModerationVerdict(resp)
		if parseErr != nil {
			logger.LogWarn(c, fmt.Sprintf("moderation model %s returned an unreadable verdict: %s", modelName, parseErr.Error()))
			continue
		}
		return verdict.Flagged, strings.TrimSpace(verdict.Reason), false
	}

	if setting.ModerationPassThroughEnabled {
		logger.LogWarn(c, "all moderation models failed; pass-through is enabled, the request is allowed through unchecked")
		return false, "", false
	}
	logger.LogWarn(c, "all moderation models failed; pass-through is disabled, rejecting the request because moderation is unavailable")
	return false, "", true
}

func parseModerationVerdict(resp []byte) (*moderationVerdict, error) {
	raw := strings.TrimSpace(string(resp))
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := common.Unmarshal(resp, &envelope); err != nil {
		return nil, fmt.Errorf("unreadable chat response: %w", err)
	}
	if len(envelope.Choices) == 0 {
		return nil, fmt.Errorf("empty chat response")
	}
	raw = strings.TrimSpace(envelope.Choices[0].Message.Content)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)
	start := strings.IndexByte(raw, '{')
	end := strings.LastIndexByte(raw, '}')
	if start < 0 || end < start {
		return nil, fmt.Errorf("no JSON object in the verdict")
	}
	var verdict moderationVerdict
	if err := common.Unmarshal([]byte(raw[start:end+1]), &verdict); err != nil {
		return nil, fmt.Errorf("invalid verdict JSON: %w", err)
	}
	return &verdict, nil
}
