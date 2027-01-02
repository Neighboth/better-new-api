package controller

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
)

const (
	maxExtraAlphabeticalFallbacks = 6
	maxFallbackWallClock          = 45 * time.Second
)

type fallbackState struct {
	models           []string
	idx              int
	orig             string
	on               bool
	prompt           string
	done             bool
	configuredModels map[string]bool
	extraAttempts    int
	startedAt        time.Time
}

// isModelBlockedForUser reports whether the model is on the personal blocklist
// of the user. A blocked model is never requested on their behalf: the relay
// refuses the request when it is the requested model and skips it while it
// walks the fallback chain.
func isModelBlockedForUser(modelName string, blockedModels []string) bool {
	if modelName == "" || len(blockedModels) == 0 {
		return false
	}
	for _, blocked := range blockedModels {
		blocked = strings.TrimSpace(blocked)
		if blocked == "" {
			continue
		}
		if strings.EqualFold(blocked, modelName) {
			return true
		}
	}
	return false
}

// userBlockedModels is the model blocklist an administrator assigned to the
// account. It is enforced unconditionally: the block belongs to the
// administrator, not to a preference of the user.
func userBlockedModels(info *relaycommon.RelayInfo) []string {
	return info.UserSetting.BlockedModels
}

func newFallbackState(info *relaycommon.RelayInfo) *fallbackState {
	s := operation_setting.GetRelayFallbackSetting()

	blockedModels := userBlockedModels(info)

	unique := make([]string, 0)
	seen := map[string]bool{info.GetOriginModelName(): true}
	configuredModels := make(map[string]bool)

	if s.EnableFallback {
		var fallbackList []string
		switch {
		case info.RelayFormat == types.RelayFormatOpenAIImage:
			fallbackList = s.FallbackImageModelList()
		case info.RelayMode == relayconstant.RelayModeAudioSpeech:
			fallbackList = s.FallbackTTSModelList()
		case info.RelayMode == relayconstant.RelayModeAudioTranscription || info.RelayMode == relayconstant.RelayModeAudioTranslation:
			fallbackList = s.FallbackSTTModelList()
		case info.RelayMode == relayconstant.RelayModeVideoSubmit:
			fallbackList = s.FallbackVideoModelList()
		default:
			fallbackList = s.FallbackChatModelList()
		}

		// Only use explicitly configured fallback models for this request category
		for _, m := range fallbackList {
			if isModelBlockedForUser(m, blockedModels) {
				continue
			}
			configuredModels[m] = true
			if !seen[m] {
				seen[m] = true
				unique = append(unique, m)
			}
		}

		// When configured fallback models fail, try remaining enabled models alphabetically
		allEnabled := model.GetEnabledModels()
		sort.Strings(allEnabled)
		for _, m := range allEnabled {
			if isModelBlockedForUser(m, blockedModels) {
				continue
			}
			if !seen[m] {
				seen[m] = true
				unique = append(unique, m)
			}
		}
	}

	return &fallbackState{
		models:           unique,
		orig:             info.GetOriginModelName(),
		on:               s.EnableFallback,
		prompt:           strings.TrimSpace(s.FallbackSystemPrompt),
		configuredModels: configuredModels,
	}
}

func (s *fallbackState) currentModel() (string, bool) {
	if s == nil || !s.on {
		return "", false
	}
	if s.idx < len(s.models) {
		return s.models[s.idx], true
	}
	return "", false
}

func (s *fallbackState) advance() bool {
	if s == nil || !s.on {
		return false
	}
	if s.idx < len(s.models) {
		s.idx++
		return true
	}
	return false
}

func switchRelayModel(c *gin.Context, info *relaycommon.RelayInfo, newModel string) error {
	if newModel == "" {
		return errors.New("fallback model is empty")
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return err
	}
	data, err := storage.Bytes()
	if err != nil {
		return err
	}
	var raw map[string]interface{}
	if err := common.Unmarshal(data, &raw); err != nil {
		if strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
			return fmt.Errorf("fallback: decode request body: %w", err)
		}
	} else if raw != nil {
		if _, nativeGemini := info.Request.(*dto.GeminiChatRequest); !nativeGemini {
			raw["model"] = newModel
		}
		updated, err := common.Marshal(raw)
		if err != nil {
			return err
		}
		newStorage, err := common.CreateBodyStorage(updated)
		if err != nil {
			return err
		}
		_ = storage.Close()
		c.Set(common.KeyBodyStorage, newStorage)
		c.Request.Body = io.NopCloser(newStorage)
	}
	// Publish routing state only after every fallible body operation succeeds.
	info.OriginModelName = newModel
	info.SelectedVariantName = ""
	common.SetContextKey(c, constant.ContextKeyOriginalModel, newModel)
	c.Set("original_model", newModel)
	if info.Request != nil {
		info.Request.SetModelName(newModel)
	}
	return nil
}

// composeLayeredSystemPrompt builds the final system message separating the
// channel prompt, the client prompt and the relay fallback prompt, and stating
// their authority order. The channel prompt always comes first; the client
// prompt prevails over the conflicting parts of the fallback prompt.
func composeLayeredSystemPrompt(existing, fallbackPrompt string) string {
	channelPrompt, clientPrompt, found := constant.SplitChannelSystemPrompt(existing)
	if !found {
		clientPrompt = strings.TrimSpace(existing)
	}

	var body strings.Builder
	body.WriteString(constant.SystemPromptLayerTitle)
	body.WriteString("\n")
	if channelPrompt != "" {
		body.WriteString("--- CHANNEL PROMPT ---\n")
		body.WriteString(channelPrompt)
		body.WriteString("\n\n")
	}
	if clientPrompt != "" {
		body.WriteString("--- CLIENT PROMPT ---\n")
		body.WriteString(clientPrompt)
		body.WriteString("\n\n")
	}
	body.WriteString("--- FALLBACK PROMPT ---\n")
	body.WriteString(fallbackPrompt)
	body.WriteString("\n\nReminder of authority order: apply the channel prompt exactly as written, then the client prompt, then only the non-conflicting parts of the fallback prompt.")
	return body.String()
}

// extractRawSystemContent flattens a "system" value from the raw JSON body
// (string, or an array of typed content parts for Claude/Anthropic) into a
// plain text string.
func extractRawSystemContent(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []any:
		parts := []string{}
		for _, item := range v {
			switch part := item.(type) {
			case string:
				parts = append(parts, part)
			case map[string]interface{}:
				text, _ := part["text"].(string)
				if text != "" {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func applyFallbackSystemPrompt(c *gin.Context, info *relaycommon.RelayInfo, s *fallbackState) error {
	if s == nil || !s.on || s.done {
		return nil
	}
	// The fallback prompt is only applied when the request actually falls
	// back inside the configured fallback model list.
	if !s.configuredModels[info.OriginModelName] {
		return nil
	}
	prompt := strings.TrimSpace(s.prompt)
	if prompt == "" {
		return nil
	}
	origModelID := s.orig
	if origModelID == "" {
		origModelID = info.GetOriginModelName()
	}
	origModelName := model.GetModelDisplayName(origModelID)

	prompt = strings.ReplaceAll(prompt, "${modelid}", origModelID)
	prompt = strings.ReplaceAll(prompt, "${model_id}", origModelID)
	prompt = strings.ReplaceAll(prompt, "${model}", origModelID)
	prompt = strings.ReplaceAll(prompt, "${modelname}", origModelName)
	prompt = strings.ReplaceAll(prompt, "${model_name}", origModelName)
	s.done = true

	switch req := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		found := false
		for i, msg := range req.Messages {
			if msg.Role != req.GetSystemRoleName() {
				continue
			}
			existing := ""
			if msg.IsStringContent() {
				existing = msg.StringContent()
			} else {
				textParts := []string{}
				for _, part := range msg.ParseContent() {
					if part.Type == dto.ContentTypeText {
						textParts = append(textParts, part.Text)
					}
				}
				existing = strings.Join(textParts, "\n")
			}
			req.Messages[i].SetStringContent(composeLayeredSystemPrompt(existing, prompt))
			found = true
			break
		}
		if !found {
			req.Messages = append([]dto.Message{{Role: req.GetSystemRoleName(), Content: composeLayeredSystemPrompt("", prompt)}}, req.Messages...)
		}
	}

	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return err
	}
	data, err := storage.Bytes()
	if err != nil {
		return err
	}
	var raw map[string]interface{}
	if err := common.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("fallback: inject system prompt: %w", err)
	}

	if messages, ok := raw["messages"].([]interface{}); ok {
		found := false
		for i, m := range messages {
			mm, ok := m.(map[string]interface{})
			if !ok {
				continue
			}
			role, _ := mm["role"].(string)
			if role != "system" {
				continue
			}
			existing := extractRawSystemContent(mm["content"])
			mm["content"] = composeLayeredSystemPrompt(existing, prompt)
			messages[i] = mm
			found = true
			break
		}
		if !found {
			raw["messages"] = append([]interface{}{map[string]interface{}{"role": "system", "content": composeLayeredSystemPrompt("", prompt)}}, messages...)
		} else {
			raw["messages"] = messages
		}
	} else if existing, hasSystem := raw["system"]; hasSystem {
		raw["system"] = composeLayeredSystemPrompt(extractRawSystemContent(existing), prompt)
	} else {
		raw["system"] = composeLayeredSystemPrompt("", prompt)
	}
	updated, err := common.Marshal(raw)
	if err != nil {
		return err
	}
	newStorage, err := common.CreateBodyStorage(updated)
	if err != nil {
		return err
	}
	_ = storage.Close()
	c.Set(common.KeyBodyStorage, newStorage)
	c.Request.Body = io.NopCloser(newStorage)
	return nil
}

func hasSystemMessage(messages []dto.Message, systemRole string) bool {
	for _, m := range messages {
		if m.Role == systemRole {
			return true
		}
	}
	return false
}

func logRelayFallback(c *gin.Context, from, to, reason string) {
	if reason == "" {
		reason = "unknown"
	}
	logger.LogInfo(c, fmt.Sprintf("relay fallback: model %s -> %s (%s)", from, to, reason))
}

func isPriceNotConfiguredError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "price not configured") || strings.Contains(msg, "价格未配置") || strings.Contains(msg, "尚未由管理员配置")
}

// newTaskVideoFallbackState builds the fallback chain for video task
// submissions. It contains ONLY the models configured in
// System Settings → Relay Fallback → Video Fallback Models, in their
// configured order - never the alphabetical sweep the chat fallback
// performs, because an arbitrary video model is not a drop-in replacement
// for another. A candidate equal to the requested model, one the user may
// not use, or one that is globally disabled is skipped (a candidate dead on
// channel configuration is exercised through getChannel instead and moves on
// to the next candidate).
func newTaskVideoFallbackState(info *relaycommon.RelayInfo) *fallbackState {
	s := operation_setting.GetRelayFallbackSetting()
	if s == nil || !s.EnableFallback {
		return nil
	}
	configured := s.FallbackVideoModelList()
	if len(configured) == 0 {
		return nil
	}
	blocked := userBlockedModels(info)
	enabled := model.GetEnabledModels()
	enabledSet := map[string]bool{}
	for _, m := range enabled {
		enabledSet[m] = true
	}
	useEnabledFilter := len(enabled) > 0
	seen := map[string]bool{info.GetOriginModelName(): true}
	unique := make([]string, 0, len(configured))
	for _, m := range configured {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		if isModelBlockedForUser(m, blocked) {
			continue
		}
		if useEnabledFilter && !enabledSet[m] {
			common.SysLog(fmt.Sprintf("relay fallback: configured video fallback model %s is disabled; skipping", m))
			continue
		}
		seen[m] = true
		unique = append(unique, m)
	}
	if len(unique) == 0 {
		return nil
	}
	return &fallbackState{
		models: unique,
		orig:   info.GetOriginModelName(),
		on:     true,
		// No fallback system prompt for video tasks; the composed scene
		// prompt is already self-contained.
	}
}

// advanceTaskVideoFallback decides whether a failed video submission may
// move to the next configured fallback model. Eligible when no channel can
// serve the CURRENT model (e.g. the Aepi channel was disabled) or every
// attempt answered with a non-local upstream error. User-facing (local)
// failures - 400s, quota holds, price errors - never switch models. A
// locked (remix) request is pinned to the origin task's channel and never
// falls back. On success the relayInfo, retryParam and request body are
// already pointed at the next model.
func advanceTaskVideoFallback(c *gin.Context, relayInfo *relaycommon.RelayInfo, retryParam *service.RetryParam, fb *fallbackState, channelUnavailable bool, previousTaskErr, taskErr *taskdto.TaskError) bool {
	if fb == nil || !fb.on {
		return false
	}
	if relayInfo.LockedChannel != nil {
		return false
	}
	if !channelUnavailable {
		if taskErr == nil || taskErr.LocalError {
			return false
		}
		if previousTaskErr == nil {
			return false
		}
	}
	reason := ""
	switch {
	case previousTaskErr != nil:
		reason = previousTaskErr.Message
		if reason == "" && previousTaskErr.Error != nil {
			reason = previousTaskErr.Error.Error()
		}
	case taskErr != nil:
		reason = taskErr.Message
		if reason == "" && taskErr.Error != nil {
			reason = taskErr.Error.Error()
		}
	}
	if reason == "" {
		reason = "model unavailable"
	}
	return advanceFallbackModel(c, relayInfo, retryParam, fb, reason)
}

func advanceFallbackModel(c *gin.Context, relayInfo *relaycommon.RelayInfo, retryParam *service.RetryParam, fb *fallbackState, reason string) bool {
	if fb == nil || !fb.on {
		return false
	}
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		return false
	}
	if fb.startedAt.IsZero() {
		fb.startedAt = time.Now()
	}

	for {
		if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
			return false
		}
		cand, ok := fb.currentModel()
		if !ok {
			return false
		}
		fb.advance()
		if cand == "" {
			continue
		}
		if !fb.configuredModels[cand] {
			// The time budget bounds discovery, never skips an administrator's
			// configured fallback after slower channels used that budget.
			if time.Since(fb.startedAt) > maxFallbackWallClock || fb.extraAttempts >= maxExtraAlphabeticalFallbacks {
				return false
			}
			fb.extraAttempts++
		}
		if !middleware.ModelAccessAllowed(c, cand, false) {
			continue
		}
		if err := switchRelayModel(c, relayInfo, cand); err != nil {
			logger.LogError(c, err.Error())
			continue
		}
		logRelayFallback(c, fb.orig, cand, reason)
		// Mask the fallback model: the response and headers must always appear as the requested model
		c.Set("client_requested_model", fb.orig)
		relayInfo.RequestedModelName = fb.orig
		c.Header("openai-model", fb.orig)
		if err := applyFallbackSystemPrompt(c, relayInfo, fb); err != nil {
			logger.LogWarn(c, fmt.Sprintf("failed to apply fallback system prompt: %s", err.Error()))
		}
		retryParam.ModelName = cand
		retryParam.SetRetry(0)
		retryParam.IgnoredChannelIds = nil // Clear ignored channels for the new model
		// Exclude configured channels only from relay fallback selection.
		// The primary (user requested) model selection already happened with
		// the original BlockedChannelIds, so those channels work normally
		// when directly requested.
		excluded := operation_setting.GetRelayFallbackSetting().FallbackExcludedChannelIDs()
		if len(excluded) > 0 {
			merged := append([]int{}, retryParam.BlockedChannelIds...)
			seen := make(map[int]bool, len(merged))
			for _, id := range merged {
				seen[id] = true
			}
			for _, id := range excluded {
				if !seen[id] {
					merged = append(merged, id)
					seen[id] = true
				}
			}
			retryParam.BlockedChannelIds = merged
		}
		// The per-channel key counter belongs to the previous model: the new
		// model may serve the same channel, and a stale counter would make
		// the relay treat its key pool as exhausted and skip the channel
		// entirely ("model not available for your current group").
		retryParam.AttemptedKeys = nil
		return true
	}
}
