package operation_setting

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/setting/config"
)

// RelayFallbackSetting lets an admin define an ordered fallback model list and a
// system prompt that is applied to every relay attempt. When the originally
// requested model fails on every eligible channel, the gateway walks down
// the fallback list (still trying all channels per model) and finally tries
// arbitrary enabled models so the user still gets an answer.
type RelayFallbackSetting struct {
	// Ordered comma-separated fallback model names attempted after the original model.
	FallbackModels      string `json:"fallback_models"`
	FallbackChatModels  string `json:"fallback_chat_models"`
	FallbackImageModels string `json:"fallback_image_models"`
	FallbackTTSModels   string `json:"fallback_tts_models"`
	FallbackSTTModels   string `json:"fallback_stt_models"`
	FallbackVideoModels string `json:"fallback_video_models"`
	// System prompt text prepended to every attempt (original + fallback).
	FallbackSystemPrompt string `json:"fallback_system_prompt"`
	// EnableFallback toggles whether the relay fallback chain is active at all.
	EnableFallback bool `json:"enable_fallback"`
	// FirstTokenTimeoutSeconds bounds how long a streaming response may stay
	// silent before its attempt is stopped. 0 disables the first-token timer.
	FirstTokenTimeoutSeconds int `json:"first_token_timeout_seconds"`
	// FallbackExcludedChannels lists channel IDs (comma-separated) that must be
	// skipped whenever relay fallback selects a channel. A direct request to
	// the model on one of these channels still uses it normally.
	FallbackExcludedChannels string `json:"fallback_excluded_channels"`
}

// 默认配置
var relayFallbackSetting = RelayFallbackSetting{
	EnableFallback:           false,
	FallbackModels:           "",
	FallbackChatModels:       "",
	FallbackImageModels:      "",
	FallbackTTSModels:        "",
	FallbackSTTModels:        "",
	FallbackVideoModels:      "",
	FallbackSystemPrompt:     "",
	FirstTokenTimeoutSeconds: 10,
	FallbackExcludedChannels: "",
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("relay_fallback_setting", &relayFallbackSetting)
}

func GetRelayFallbackSetting() *RelayFallbackSetting {
	return &relayFallbackSetting
}

func parseModelList(raw string) []string {
	var models []string
	for _, m := range strings.Split(raw, ",") {
		m = strings.TrimSpace(m)
		if m != "" {
			models = append(models, m)
		}
	}
	return models
}

// FallbackModelList returns the trimmed non-empty ordered model list for general/chat models.
func (s *RelayFallbackSetting) FallbackModelList() []string {
	if s == nil {
		return nil
	}
	if s.FallbackChatModels != "" {
		return parseModelList(s.FallbackChatModels)
	}
	return parseModelList(s.FallbackModels)
}

func (s *RelayFallbackSetting) FallbackChatModelList() []string {
	return s.FallbackModelList()
}

func (s *RelayFallbackSetting) FallbackImageModelList() []string {
	if s == nil {
		return nil
	}
	return parseModelList(s.FallbackImageModels)
}

func (s *RelayFallbackSetting) FallbackTTSModelList() []string {
	if s == nil {
		return nil
	}
	return parseModelList(s.FallbackTTSModels)
}

func (s *RelayFallbackSetting) FallbackSTTModelList() []string {
	if s == nil {
		return nil
	}
	return parseModelList(s.FallbackSTTModels)
}

func (s *RelayFallbackSetting) FallbackVideoModelList() []string {
	if s == nil {
		return nil
	}
	return parseModelList(s.FallbackVideoModels)
}

// FallbackExcludedChannelIDs returns the channel IDs excluded from relay
// fallback model selection.
func (s *RelayFallbackSetting) FallbackExcludedChannelIDs() []int {
	if s == nil {
		return nil
	}
	ids := make([]int, 0)
	seen := make(map[int]bool)
	for _, raw := range parseModelList(s.FallbackExcludedChannels) {
		id, err := strconv.Atoi(raw)
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}
