package helper

import (
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
)

const DeepgramNativeAgentMaxSettings = 2 << 20

var deepgramAgentAllowedClientTypes = map[string]struct{}{
	"Settings":                  {},
	"UpdateListen":              {},
	"UpdateThink":               {},
	"UpdateThink_Live":          {},
	"UpdateSpeak":               {},
	"InjectUserMessage":         {},
	"InjectAgentMessage":        {},
	"InjectDynamicAgentMessage": {},
	"SendFunctionCallResponse":  {},
	"KeepAlive":                 {},
	"UpdatePrompt":              {},
	"ForceEndTurn":              {},
	"CustomToThinkProvider":     {},
}

var deepgramAgentBlockedKeys = map[string]struct{}{
	"endpoint":          {},
	"headers":           {},
	"credentials":       {},
	"api_key":           {},
	"secret_access_key": {},
	"session_token":     {},
	"access_key_id":     {},
}

// ValidateDeepgramAgentClientMessage enforces the gateway's fail-closed
// Voice Agent boundary. It does not implement Deepgram's protocol; it only
// rejects client-controlled external endpoints, credentials and unsupported
// message shapes before bytes are forwarded.
func ValidateDeepgramAgentClientMessage(data []byte, firstSettings bool) error {
	if len(data) == 0 {
		return fmt.Errorf("empty Voice Agent message")
	}
	if len(data) > DeepgramNativeAgentMaxSettings {
		return fmt.Errorf("Voice Agent control message exceeds %d bytes", DeepgramNativeAgentMaxSettings)
	}
	if !gjson.ValidBytes(data) {
		return fmt.Errorf("Voice Agent text frame must be valid JSON")
	}

	msgType := gjson.GetBytes(data, "type").String()
	if msgType == "" {
		return fmt.Errorf("Voice Agent message type is required")
	}
	if _, allowed := deepgramAgentAllowedClientTypes[msgType]; !allowed {
		return fmt.Errorf("unsupported Voice Agent message type: %s", msgType)
	}
	if firstSettings && msgType != "Settings" {
		return fmt.Errorf("the first Voice Agent message must be Settings")
	}
	if msgType == "Settings" {
		if gjson.GetBytes(data, "audio").Type != gjson.JSON {
			return fmt.Errorf("Voice Agent Settings requires audio")
		}
		if gjson.GetBytes(data, "agent").Type != gjson.JSON {
			return fmt.Errorf("Voice Agent Settings requires agent")
		}
		if gjson.GetBytes(data, "experimental").Bool() {
			return fmt.Errorf("experimental Voice Agent settings are not enabled by this gateway")
		}
	}
	if blocked := deepgramAgentFindBlockedKey(gjson.ParseBytes(data)); blocked != "" {
		return fmt.Errorf("Voice Agent field %s is not allowed by the gateway", blocked)
	}
	return nil
}

func deepgramAgentFindBlockedKey(result gjson.Result) string {
	var blocked string
	var walk func(gjson.Result)
	walk = func(value gjson.Result) {
		if blocked != "" {
			return
		}
		if value.IsObject() {
			value.ForEach(func(key, child gjson.Result) bool {
				name := strings.ToLower(key.String())
				if _, forbidden := deepgramAgentBlockedKeys[name]; forbidden {
					blocked = name
					return false
				}
				walk(child)
				return blocked == ""
			})
			return
		}
		if value.IsArray() {
			value.ForEach(func(_, child gjson.Result) bool {
				walk(child)
				return blocked == ""
			})
		}
	}
	walk(result)
	return blocked
}
