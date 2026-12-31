package service

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

var payloadBearerRE = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]+`)
var payloadSecretRE = regexp.MustCompile(`(?i)(["']?(?:authorization|proxy-authorization|api[_-]?key|access[_-]?token|refresh[_-]?token|password|client[_-]?secret|secret[_-]?key|cookie|set-cookie)["']?\s*[:=]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\s,;}]+)`)
var payloadURLRE = regexp.MustCompile(`https?://[^\s<>"'\\]+`)
var payloadKeyRE = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}`)

func isPayloadCredentialKey(key string) bool {
	key = strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(key))
	switch key {
	case "authorization", "proxyauthorization", "apikey", "xapikey", "accesskey", "accesstoken", "refreshtoken", "password", "passwd", "clientsecret", "secretkey", "cookie", "setcookie", "credential", "credentials", "signature", "sig", "token", "key":
		return true
	}
	return strings.HasPrefix(key, "xamz") || strings.HasPrefix(key, "xgoog")
}

func redactPayloadCredentials(text string) string {
	// Tool arguments and tool results can themselves contain serialized JSON.
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var value interface{}
		if common.Unmarshal([]byte(trimmed), &value) == nil {
			if encoded, err := common.Marshal(sanitizePayloadJSONValue(value)); err == nil {
				return string(encoded)
			}
		}
	}
	text = payloadURLRE.ReplaceAllStringFunc(text, func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			return "[redacted URL]"
		}
		u.User = nil
		query := u.Query()
		for key := range query {
			if isPayloadCredentialKey(key) {
				query.Set(key, "[redacted]")
			}
		}
		u.RawQuery = query.Encode()
		u.Fragment = ""
		return u.String()
	})
	text = payloadBearerRE.ReplaceAllString(text, "$1 [redacted]")
	text = payloadSecretRE.ReplaceAllString(text, `${1}"[redacted]"`)
	return payloadKeyRE.ReplaceAllString(text, "[redacted]")
}

func sanitizeStoredLogPayload(payload *StoredLogPayload) {
	payload.Model = sanitizePayloadText(payload.Model)
	payload.SystemPrompt = sanitizePayloadText(payload.SystemPrompt)
	payload.Prompt = sanitizePayloadText(payload.Prompt)
	payload.Response = sanitizePayloadText(payload.Response)
	payload.Reasoning = sanitizePayloadText(payload.Reasoning)
	for i := range payload.Messages {
		payload.Messages[i].Content = sanitizePayloadText(payload.Messages[i].Content)
	}
	if payload.Parameters != nil {
		payload.Parameters, _ = sanitizePayloadJSONValue(payload.Parameters).(map[string]interface{})
	}
	for _, raw := range []*[]byte{(*[]byte)(&payload.Tools), (*[]byte)(&payload.RawRequest)} {
		if len(*raw) == 0 {
			continue
		}
		var value interface{}
		if common.Unmarshal(*raw, &value) != nil {
			*raw = nil // Malformed legacy JSON cannot be safely redacted by key.
			continue
		}
		*raw, _ = common.Marshal(sanitizePayloadJSONValue(value))
	}
}
