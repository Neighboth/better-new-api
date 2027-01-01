package controller

import (
	"fmt"
	"io"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// promptModelRuntime tracks the first (system-prompted) phase of a prompt
// model. When the background model cannot serve the request, restore switches
// back to the original visible model without the system prompt so real
// channels for that model can still answer.
type promptModelRuntime struct {
	cfg             model.PromptModelConfig
	original        string
	originalBody    []byte
	originalRequest dto.Request
	active          bool
}

// Prepare before token estimation, reservations and pricing, while retaining
// the visible model's existing pricing identity. Activation changes routing,
// not the already selected price schedule.
func preparePromptModel(c *gin.Context, info *relaycommon.RelayInfo) (*promptModelRuntime, error) {
	if info == nil || c == nil || c.Request == nil {
		return nil, nil
	}
	cfg, ok := model.GetPromptModelConfig(info.OriginModelName)
	if !ok || cfg.Backend == "" || cfg.SystemPrompt == "" || cfg.Backend == cfg.ModelName {
		return nil, nil
	}
	if isModelBlockedForUser(cfg.Backend, info.UserSetting.BlockedModels) || !middleware.ModelAccessAllowed(c, cfg.Backend, false) {
		return nil, nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil || storage == nil {
		return nil, err
	}
	originalBody, err := storage.Bytes()
	if err != nil || len(originalBody) == 0 {
		return nil, err
	}
	originalBody = append([]byte(nil), originalBody...)
	rt := &promptModelRuntime{
		cfg:             cfg,
		original:        info.OriginModelName,
		originalBody:    originalBody,
		originalRequest: info.Request,
		active:          true,
	}
	if err := injectPromptModelSystemPrompt(c, info, cfg.SystemPrompt); err != nil {
		return nil, err
	}
	c.Set("prompt_model_prompt_applied", true)
	return rt, nil
}

func (p *promptModelRuntime) activate(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) error {
	if p == nil {
		return nil
	}
	if err := switchRelayModel(c, info, p.cfg.Backend); err != nil {
		return err
	}
	// Keep the response model and logs bound to the visible model the user chose.
	info.RequestedModelName = p.original
	c.Set("client_requested_model", p.original)
	c.Header("openai-model", p.original)
	// The distributor's bootstrap channel may belong to the visible model;
	// select again for the backend instead of sending it to that wrong provider.
	c.Set("prompt_model_routing", true)
	retryParam.ModelName = p.cfg.Backend
	return nil
}

func (p *promptModelRuntime) restoreWithInfo(
	c *gin.Context,
	info *relaycommon.RelayInfo,
	retryParam *service.RetryParam,
) bool {
	if p == nil || !p.active {
		return false
	}
	storage, err := common.CreateBodyStorage(p.originalBody)
	if err != nil {
		return false
	}
	if old, ok := c.Get(common.KeyBodyStorage); ok {
		if closer, ok := old.(io.Closer); ok {
			_ = closer.Close()
		}
	}
	c.Set(common.KeyBodyStorage, storage)
	c.Request.Body = io.NopCloser(storage)
	info.Request = p.originalRequest
	if err := switchRelayModel(c, info, p.original); err != nil {
		return false
	}
	p.active = false
	info.RequestedModelName = p.original
	c.Set("client_requested_model", p.original)
	c.Header("openai-model", p.original)
	retryParam.ModelName = p.original
	retryParam.SetRetry(0)
	retryParam.IgnoredChannelIds = nil
	retryParam.AttemptedKeys = nil
	return true
}

func composePromptModelSystemPrompt(existing, configured string) string {
	configured = strings.TrimSpace(configured)
	existing = strings.TrimSpace(existing)
	if existing == "" {
		return configured
	}
	return configured + "\n\n" + existing
}

func injectPromptModelSystemPrompt(c *gin.Context, info *relaycommon.RelayInfo, prompt string) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return err
	}
	rawBytes, err := storage.Bytes()
	if err != nil {
		return err
	}
	var raw map[string]interface{}
	if err := common.Unmarshal(rawBytes, &raw); err != nil {
		return fmt.Errorf("prompt model: decode request body: %w", err)
	}
	// Edit one protocol-correct body, then decode the typed request from that
	// same body. Never flatten client blocks (cache controls, signatures, tools)
	// or infer a protocol from the presence of a shared field like messages.
	var updatedRequest dto.Request
	switch req := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		messages, ok := raw["messages"].([]any)
		if !ok {
			return fmt.Errorf("prompt models require a chat messages request")
		}
		raw["messages"] = append([]any{map[string]any{"role": req.GetSystemRoleName(), "content": prompt}}, messages...)
		updatedRequest = &dto.GeneralOpenAIRequest{}
	case *dto.ClaudeRequest:
		if blocks, ok := raw["system"].([]any); ok {
			raw["system"] = append([]any{map[string]any{"type": "text", "text": prompt}}, blocks...)
		} else {
			existing, _ := raw["system"].(string)
			raw["system"] = composePromptModelSystemPrompt(existing, prompt)
		}
		updatedRequest = &dto.ClaudeRequest{}
	case *dto.OpenAIResponsesRequest:
		raw["instructions"] = composePromptModelSystemPrompt(extractRawSystemContent(raw["instructions"]), prompt)
		updatedRequest = &dto.OpenAIResponsesRequest{}
	case *dto.GeminiChatRequest:
		instruction, _ := raw["systemInstruction"].(map[string]any)
		if snake, ok := raw["system_instruction"].(map[string]any); ok {
			instruction = snake
		}
		if instruction == nil {
			instruction = map[string]any{}
		}
		parts, _ := instruction["parts"].([]any)
		instruction["parts"] = append([]any{map[string]any{"text": prompt}}, parts...)
		raw["systemInstruction"] = instruction
		delete(raw, "system_instruction")
		updatedRequest = &dto.GeminiChatRequest{}
	default:
		return fmt.Errorf("prompt models are not supported for this request format")
	}
	updated, err := common.Marshal(raw)
	if err != nil {
		return err
	}
	if err := common.Unmarshal(updated, updatedRequest); err != nil {
		return fmt.Errorf("prompt model: decode updated request: %w", err)
	}
	newStorage, err := common.CreateBodyStorage(updated)
	if err != nil {
		return err
	}
	_ = storage.Close()
	c.Set(common.KeyBodyStorage, newStorage)
	c.Request.Body = io.NopCloser(newStorage)
	info.Request = updatedRequest
	return nil
}
