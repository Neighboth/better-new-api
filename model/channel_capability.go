package model

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/model_setting"
)

// ChannelSelectionOptions carries request properties that participate in
// channel eligibility on top of the group/model/ignore lists.
type ChannelSelectionOptions struct {
	RequestPath           string
	Model                 string
	IsAgentClient         bool
	StreamRequest         bool
	RequiredContextTokens int
	AllowChatToResponses  bool
}

// normalizeSelectionRequestPath strips query/fragment and a trailing slash so
// path matching works for both relay and test-synthesized requests.
func normalizeSelectionRequestPath(path string) string {
	p := strings.TrimSpace(path)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// IsChatCompletionsRequestPath reports whether the path targets a chat-style
// completions endpoint (OpenAI chat, Playground chat or Claude messages).
func IsChatCompletionsRequestPath(path string) bool {
	p := normalizeSelectionRequestPath(path)
	if p == "" {
		return false
	}
	switch p {
	case "/v1/chat/completions", "/pg/chat/completions", "/v1/messages":
		return true
	}
	return strings.HasSuffix(p, "/chat/completions") || strings.HasSuffix(p, "/messages")
}

// IsResponsesRequestPath reports whether the path targets the OpenAI Responses API.
func IsResponsesRequestPath(path string) bool {
	p := normalizeSelectionRequestPath(path)
	if p == "" {
		return false
	}
	return p == "/v1/responses" || strings.HasPrefix(p, "/v1/responses/")
}

// IsGeminiGenerateContentRequestPath reports whether the path targets a native
// Gemini text generation endpoint (":generateContent" or
// ":streamGenerateContent"). Embedding, token counting and prediction
// endpoints are deliberately excluded.
func IsGeminiGenerateContentRequestPath(path string) bool {
	p := normalizeSelectionRequestPath(path)
	if p == "" {
		return false
	}
	return strings.HasSuffix(p, ":generateContent") || strings.HasSuffix(p, ":streamGenerateContent")
}

var agentClientUserAgentTokens = []string{
	"deepseek-harness/",
	"codex",
	"claude-code",
	"claude code",
	"claude_cli", "claude-cli", "kilo/", "roo code", "kilo code", "openclaw",
	"opencode",
	"open-code",
	"opencode_ai",
	"cline",
	"roo-code",
	"roocode",
	"kilo-code",
	"kilocode",
	"cursor",
	"windsurf",
	"aider",
	"continue.dev",
	"continue-cli",
	"gemini-cli",
	"qwen-code",
	"zed",
	"goose",
	"crush",
	"factory-cli",
	"droid",
	"amp-cli",
	"ampcode",
	"amp-code",
	"iflow",
}

// IsAgentClientUserAgent reports whether a User-Agent identifies a coding agent
// or CLI client. Regular browser and SDK callers return false.
func IsAgentClientUserAgent(userAgent string) bool {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	if ua == "" {
		return false
	}
	for _, token := range agentClientUserAgentTokens {
		if strings.Contains(ua, token) {
			return true
		}
	}
	return false
}

// channelCanAggregateStream reports whether a non-stream client request for
// requestPath can be served by forcing a stream upstream and buffering the SSE
// events into one response. OpenAI-compatible adaptors aggregate chat
// completions; Codex channels aggregate both chat completions and Responses
// API; the Anthropic adaptor aggregates Claude messages; the Gemini adaptor
// aggregates chat completions, Responses API and native generateContent.
func channelCanAggregateStream(channel *Channel, requestPath string) bool {
	if channel == nil {
		return false
	}
	if channel.Type == constant.ChannelTypeCodex {
		return IsChatCompletionsRequestPath(requestPath) || IsResponsesRequestPath(requestPath)
	}
	apiType, _ := common.ChannelType2APIType(channel.Type)
	switch apiType {
	case constant.APITypeOpenAI, constant.APITypeNewAPI, constant.APITypeSub2API, constant.APITypeAnthropic:
		return IsChatCompletionsRequestPath(requestPath)
	case constant.APITypeGemini:
		return IsChatCompletionsRequestPath(requestPath) ||
			IsResponsesRequestPath(requestPath) ||
			IsGeminiGenerateContentRequestPath(requestPath)
	default:
		return false
	}
}

// ChannelSupportsSelection reports whether a channel's configured capabilities
// permit the given request.
func ChannelSupportsSelection(channel *Channel, opts ChannelSelectionOptions) bool {
	if channel == nil {
		return false
	}
	if opts.Model != "" {
		eligible := false
		for _, variant := range channel.ModelVariants(opts.Model) {
			if variant.MaxContextTokens == 0 || opts.RequiredContextTokens <= variant.MaxContextTokens {
				eligible = true
				break
			}
		}
		if !eligible {
			return false
		}
	}
	if channel.Type == constant.ChannelTypeAdvancedCustom {
		config := channel.GetOtherSettings().AdvancedCustom
		if config == nil || !config.SupportsPathForModel(opts.RequestPath, opts.Model) {
			return false
		}
	}
	caps := channel.GetSetting().Capabilities
	if caps == nil {
		return true
	}
	if opts.RequestPath != "" {
		mode := caps.NormalizedEndpointMode()
		switch mode {
		case dto.ChannelEndpointModeChatOnly:
			if !IsChatCompletionsRequestPath(opts.RequestPath) {
				return false
			}
		case dto.ChannelEndpointModeResponsesOnly:
			apiType, _ := common.ChannelType2APIType(channel.Type)
			compatibleResponses := apiType == constant.APITypeOpenAI || apiType == constant.APITypeNewAPI || apiType == constant.APITypeSub2API
			canConvert := opts.AllowChatToResponses && compatibleResponses && !channel.GetSetting().PassThroughBodyEnabled && !model_setting.GetGlobalSettings().PassThroughRequestEnabled
			if !IsResponsesRequestPath(opts.RequestPath) && !(canConvert && IsChatCompletionsRequestPath(opts.RequestPath)) {
				return false
			}
		}
	}
	if caps.AgentOnly && !opts.IsAgentClient {
		return false
	}
	if caps.StreamOnly {
		if opts.RequestPath != "" {
			apiType, _ := common.ChannelType2APIType(channel.Type)
			nativeGeminiText := apiType == constant.APITypeGemini && IsGeminiGenerateContentRequestPath(opts.RequestPath)
			if !nativeGeminiText &&
				!IsChatCompletionsRequestPath(opts.RequestPath) &&
				!IsResponsesRequestPath(opts.RequestPath) {
				return false
			}
		}
		if !opts.StreamRequest &&
			!channelCanAggregateStream(channel, opts.RequestPath) {
			return false
		}
	}
	if caps.MaxContextTokens > 0 && opts.RequiredContextTokens > caps.MaxContextTokens {
		return false
	}
	return true
}

// IsAgentRequest is a routing hint, not authentication. SDK-based agents
// can identify the product through a title or originator instead of the SDK UA.
func IsAgentRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, name := range []string{"User-Agent", "X-Title", "X-Client-Name", "Originator", "X-App-Name"} {
		if IsAgentClientUserAgent(r.Header.Get(name)) {
			return true
		}
	}
	return false
}
