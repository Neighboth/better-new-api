package setting

import "strings"

var CheckSensitiveEnabled = true

// CheckSensitiveOnPromptEnabled is retained for reading legacy installations.
// Prompt keyword scanning now follows CheckSensitiveEnabled directly.
var CheckSensitiveOnPromptEnabled = true

//var CheckSensitiveOnCompletionEnabled = true

// StopOnSensitiveEnabled 如果检测到敏感词，是否立刻停止生成，否则替换敏感词
var StopOnSensitiveEnabled = true

// StreamCacheQueueLength 流模式缓存队列长度，0表示无缓存
var StreamCacheQueueLength = 0

// ModerationEnabled turns on model-based prompt moderation in the request
// pipeline. It is independent from the keyword filter so an administrator can
// use classifier models without maintaining a word list.
var ModerationEnabled = false

// ModerationModels is the ordered list of model ids used to classify prompts.
// Each entry is tried in order; a failing model (429/5xx/timeout/unreadable
// answer) falls through to the next one. When every entry fails,
// ModerationPassThroughEnabled decides whether the request is allowed through
// unchecked or rejected as moderation unavailable.
var ModerationModels = []string{}

// ModerationPassThroughEnabled allows the request to proceed unchecked when
// every moderation model fails with an upstream/transport error. A content
// verdict flagging the prompt is always blocked regardless of this switch.
var ModerationPassThroughEnabled = true

var ModerationExemptModels = []string{}
var ModerationExemptGroups = []string{}
var ModerationExemptUsers = []int{}

// SensitiveExempt* are intentionally separate from ModerationExempt*. A site
// may trust a model for keyword filtering without bypassing the classifier, or
// bypass the classifier for a model while still blocking configured keywords.
var SensitiveExemptModels = []string{}
var SensitiveExemptGroups = []string{}
var SensitiveExemptUsers = []int{}

// IsModerationExempt applies only to model-based moderation.
func IsModerationExempt(userID int, group, modelName string) bool {
	return matchesExemption(userID, group, modelName, ModerationExemptUsers, ModerationExemptGroups, ModerationExemptModels)
}

// IsSensitiveExempt applies only to the sensitive-keyword filter.
func IsSensitiveExempt(userID int, group, modelName string) bool {
	return matchesExemption(userID, group, modelName, SensitiveExemptUsers, SensitiveExemptGroups, SensitiveExemptModels)
}

func matchesExemption(userID int, group, modelName string, users []int, groups, models []string) bool {
	for _, id := range users {
		if id > 0 && id == userID {
			return true
		}
	}
	for _, exempt := range groups {
		if strings.TrimSpace(exempt) != "" && strings.EqualFold(strings.TrimSpace(exempt), strings.TrimSpace(group)) {
			return true
		}
	}
	for _, exempt := range models {
		if strings.TrimSpace(exempt) != "" && strings.EqualFold(strings.TrimSpace(exempt), strings.TrimSpace(modelName)) {
			return true
		}
	}
	return false
}

func ModerationModelsToString() string {
	return strings.Join(ModerationModels, "\n")
}

func ModerationModelsFromString(s string) {
	ModerationModels = []string{}
	for _, model := range strings.Split(s, "\n") {
		model = strings.TrimSpace(model)
		if model != "" {
			ModerationModels = append(ModerationModels, model)
		}
	}
}

// SensitiveWords 敏感词
// var SensitiveWords []string
var SensitiveWords = []string{
	"test_sensitive",
}

func SensitiveWordsToString() string {
	return strings.Join(SensitiveWords, "\n")
}

func SensitiveWordsFromString(s string) {
	SensitiveWords = []string{}
	sw := strings.Split(s, "\n")
	for _, w := range sw {
		w = strings.TrimSpace(w)
		if w != "" {
			SensitiveWords = append(SensitiveWords, w)
		}
	}
}

func ShouldCheckPromptSensitive() bool {
	return CheckSensitiveEnabled
}

//func ShouldCheckCompletionSensitive() bool {
//	return CheckSensitiveEnabled && CheckSensitiveOnCompletionEnabled
//}
