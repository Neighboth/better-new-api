package service

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

const (
	logPayloadDir             = "uploads/log_payloads"
	maxCapturedPayloadBytes   = 512 * 1024 // 512 KB cap per request/response
	LogPayloadInlineMaxChars  = 4000
	LogPayloadInlineMaxLines  = 120
)

type LogPayloadMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type StoredLogPayload struct {
	RequestID    string                 `json:"request_id"`
	Model        string                 `json:"model"`
	SystemPrompt string                 `json:"system_prompt,omitempty"`
	Parameters   map[string]interface{} `json:"parameters,omitempty"`
	Messages     []LogPayloadMessage    `json:"messages,omitempty"`
	Prompt       string                 `json:"prompt,omitempty"`
	Response     string                 `json:"response,omitempty"`
	Reasoning    string                 `json:"reasoning,omitempty"`
	StatusCode   int                    `json:"status_code,omitempty"`
	CapturedAt   int64                  `json:"captured_at"`
}

// LogPayloadResponseWriter tees HTTP response bytes into a bounded buffer so
// Usage Logs can display or download the exact prompt & response for both
// streaming (SSE) and non-streaming requests without touching upstream adaptors.
type LogPayloadResponseWriter struct {
	gin.ResponseWriter
	buf       bytes.Buffer
	truncated bool
}

func NewLogPayloadResponseWriter(w gin.ResponseWriter) *LogPayloadResponseWriter {
	return &LogPayloadResponseWriter{ResponseWriter: w}
}

func (w *LogPayloadResponseWriter) Write(p []byte) (int, error) {
	if len(p) > 0 && w.buf.Len() < maxCapturedPayloadBytes {
		remain := maxCapturedPayloadBytes - w.buf.Len()
		if len(p) <= remain {
			_, _ = w.buf.Write(p)
		} else {
			_, _ = w.buf.Write(p[:remain])
			w.truncated = true
		}
	} else if len(p) > 0 {
		w.truncated = true
	}
	return w.ResponseWriter.Write(p)
}

func (w *LogPayloadResponseWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *LogPayloadResponseWriter) CapturedBytes() []byte {
	return w.buf.Bytes()
}

var base64DataURLRe = regexp.MustCompile(`data:[a-zA-Z0-9.+/-]+;base64,[A-Za-z0-9+/=]{120,}`)

func sanitizePayloadText(s string) string {
	s = base64DataURLRe.ReplaceAllString(s, "[base64 media omitted]")
	return s
}

func sanitizeRequestIDFilename(requestID string) string {
	clean := strings.TrimSpace(requestID)
	if clean == "" {
		return ""
	}
	var sb strings.Builder
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			sb.WriteRune(r)
		}
	}
	out := sb.String()
	if out == "" || out == "." || out == ".." {
		return ""
	}
	if len(out) > 128 {
		out = out[:128]
	}
	return out
}

func logPayloadPath(requestID string) string {
	safe := sanitizeRequestIDFilename(requestID)
	if safe == "" {
		return ""
	}
	return filepath.Join(logPayloadDir, safe+".json")
}

func extractContentString(v interface{}) string {
	switch val := v.(type) {
	case string:
		return sanitizePayloadText(val)
	case []interface{}:
		var parts []string
		for _, item := range val {
			if m, ok := item.(map[string]interface{}); ok {
				t, _ := m["type"].(string)
				if txt, ok := m["text"].(string); ok && txt != "" {
					parts = append(parts, sanitizePayloadText(txt))
				} else if t == "image_url" || t == "image" {
					parts = append(parts, "[image]")
				} else if t == "input_audio" || t == "audio" {
					parts = append(parts, "[audio]")
				} else if t != "" {
					parts = append(parts, "["+t+"]")
				}
			} else if s, ok := item.(string); ok {
				parts = append(parts, sanitizePayloadText(s))
			}
		}
		return strings.Join(parts, "\n")
	default:
		if v == nil {
			return ""
		}
		if b, err := common.Marshal(v); err == nil {
			return sanitizePayloadText(string(b))
		}
		return ""
	}
}

func extractResponseTextAndReasoning(raw []byte) (string, string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", ""
	}
	// Check SSE stream (lines starting with "data:")
	if bytes.Contains(trimmed, []byte("data:")) {
		var contentBuf strings.Builder
		var reasonBuf strings.Builder
		for _, line := range strings.Split(string(trimmed), "\n") {
			l := strings.TrimSpace(line)
			if !strings.HasPrefix(l, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(l, "data:"))
			if data == "" || data == "[DONE]" {
				continue
			}
			var obj map[string]interface{}
			if err := common.UnmarshalJsonStr(data, &obj); err != nil {
				continue
			}
			// OpenAI chat/completion delta
			if choices, ok := obj["choices"].([]interface{}); ok && len(choices) > 0 {
				if ch, ok := choices[0].(map[string]interface{}); ok {
					if delta, ok := ch["delta"].(map[string]interface{}); ok {
						if rc, ok := delta["reasoning_content"].(string); ok {
							reasonBuf.WriteString(rc)
						}
						if c, ok := delta["content"].(string); ok {
							contentBuf.WriteString(c)
						}
					} else if txt, ok := ch["text"].(string); ok {
						contentBuf.WriteString(txt)
					}
				}
			}
			// OpenAI Responses API delta
			if typ, _ := obj["type"].(string); typ == "response.output_text.delta" {
				if d, ok := obj["delta"].(string); ok {
					contentBuf.WriteString(d)
				}
			}
			// Claude SSE content_block_delta
			if delta, ok := obj["delta"].(map[string]interface{}); ok {
				if txt, ok := delta["text"].(string); ok {
					contentBuf.WriteString(txt)
				}
				if th, ok := delta["thinking"].(string); ok {
					reasonBuf.WriteString(th)
				}
			}
			// Gemini SSE candidates
			if cands, ok := obj["candidates"].([]interface{}); ok && len(cands) > 0 {
				if c0, ok := cands[0].(map[string]interface{}); ok {
					if content, ok := c0["content"].(map[string]interface{}); ok {
						if parts, ok := content["parts"].([]interface{}); ok {
							for _, p := range parts {
								if pm, ok := p.(map[string]interface{}); ok {
									if txt, ok := pm["text"].(string); ok {
										contentBuf.WriteString(txt)
									}
								}
							}
						}
					}
				}
			}
		}
		if contentBuf.Len() > 0 || reasonBuf.Len() > 0 {
			return sanitizePayloadText(contentBuf.String()), sanitizePayloadText(reasonBuf.String())
		}
	}

	// Non-streaming JSON response
	var obj map[string]interface{}
	if err := common.Unmarshal(trimmed, &obj); err == nil {
		var reason string
		// OpenAI Chat Completions
		if choices, ok := obj["choices"].([]interface{}); ok && len(choices) > 0 {
			if ch, ok := choices[0].(map[string]interface{}); ok {
				if msg, ok := ch["message"].(map[string]interface{}); ok {
					if rc, ok := msg["reasoning_content"].(string); ok {
						reason = sanitizePayloadText(rc)
					}
					return extractContentString(msg["content"]), reason
				}
				if txt, ok := ch["text"].(string); ok {
					return sanitizePayloadText(txt), ""
				}
			}
		}
		// Claude Messages
		if contentArr, ok := obj["content"].([]interface{}); ok {
			var parts []string
			var reasonParts []string
			for _, item := range contentArr {
				if m, ok := item.(map[string]interface{}); ok {
					if m["type"] == "thinking" {
						if th, ok := m["thinking"].(string); ok {
							reasonParts = append(reasonParts, th)
						}
					} else if txt, ok := m["text"].(string); ok {
						parts = append(parts, txt)
					}
				}
			}
			if len(parts) > 0 || len(reasonParts) > 0 {
				return sanitizePayloadText(strings.Join(parts, "\n")), sanitizePayloadText(strings.Join(reasonParts, "\n"))
			}
		}
		// Gemini candidates
		if cands, ok := obj["candidates"].([]interface{}); ok && len(cands) > 0 {
			if c0, ok := cands[0].(map[string]interface{}); ok {
				if content, ok := c0["content"].(map[string]interface{}); ok {
					if parts, ok := content["parts"].([]interface{}); ok {
						var txts []string
						for _, p := range parts {
							if pm, ok := p.(map[string]interface{}); ok {
								if txt, ok := pm["text"].(string); ok {
									txts = append(txts, txt)
								}
							}
						}
						if len(txts) > 0 {
							return sanitizePayloadText(strings.Join(txts, "\n")), ""
						}
					}
				}
			}
		}
		// OpenAI Responses API output_text
		if outTxt, ok := obj["output_text"].(string); ok && outTxt != "" {
			return sanitizePayloadText(outTxt), ""
		}
	}

	rawStr := string(trimmed)
	if len(rawStr) > 16000 {
		rawStr = rawStr[:16000] + "\n...[truncated]"
	}
	return sanitizePayloadText(rawStr), ""
}

// SaveRelayLogPayload parses the request & captured response and stores it
// asynchronously on disk keyed by request_id so Usage Logs can inspect or download it.
func SaveRelayLogPayload(requestID string, modelName string, reqBody []byte, respBody []byte, statusCode int) {
	dst := logPayloadPath(requestID)
	if dst == "" {
		return
	}
	payload := StoredLogPayload{
		RequestID:  requestID,
		Model:      modelName,
		Parameters: map[string]interface{}{},
		StatusCode: statusCode,
		CapturedAt: time.Now().Unix(),
	}

	if len(reqBody) > 0 {
		var reqObj map[string]interface{}
		if err := common.Unmarshal(reqBody, &reqObj); err == nil {
			if m, ok := reqObj["model"].(string); ok && m != "" && payload.Model == "" {
				payload.Model = m
			}
			// Extract parameters
			for _, key := range []string{
				"temperature", "top_p", "top_k", "max_tokens", "max_completion_tokens",
				"max_output_tokens", "presence_penalty", "frequency_penalty", "seed",
				"reasoning_effort", "stream", "n", "stop", "response_format",
			} {
				if v, ok := reqObj[key]; ok && v != nil {
					payload.Parameters[key] = v
				}
			}
			// Claude / Responses top-level system or instructions
			if sysStr := extractContentString(reqObj["system"]); sysStr != "" {
				payload.SystemPrompt = sysStr
			} else if instStr := extractContentString(reqObj["instructions"]); instStr != "" {
				payload.SystemPrompt = instStr
			}
			// OpenAI / Claude messages array
			if msgs, ok := reqObj["messages"].([]interface{}); ok {
				for _, m := range msgs {
					mm, ok := m.(map[string]interface{})
					if !ok {
						continue
					}
					role, _ := mm["role"].(string)
					content := extractContentString(mm["content"])
					if (role == "system" || role == "developer") && payload.SystemPrompt == "" {
						payload.SystemPrompt = content
					}
					payload.Messages = append(payload.Messages, LogPayloadMessage{
						Role:    role,
						Content: content,
					})
				}
			}
			// Gemini contents array
			if contents, ok := reqObj["contents"].([]interface{}); ok && len(payload.Messages) == 0 {
				for _, c := range contents {
					cm, ok := c.(map[string]interface{})
					if !ok {
						continue
					}
					role, _ := cm["role"].(string)
					if role == "" {
						role = "user"
					}
					content := extractContentString(cm["parts"])
					payload.Messages = append(payload.Messages, LogPayloadMessage{
						Role:    role,
						Content: content,
					})
				}
			}
			// Prompt / Input fallback (completions, embeddings, responses, images)
			if p := extractContentString(reqObj["prompt"]); p != "" {
				payload.Prompt = p
			} else if inp := extractContentString(reqObj["input"]); inp != "" && len(payload.Messages) == 0 {
				payload.Prompt = inp
			}
		}
	}

	payload.Response, payload.Reasoning = extractResponseTextAndReasoning(respBody)
	if payload.SystemPrompt == "" && len(payload.Messages) == 0 && payload.Prompt == "" && payload.Response == "" {
		return
	}

	encoded, err := common.Marshal(payload)
	if err != nil {
		return
	}
	if err := os.MkdirAll(logPayloadDir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(dst, encoded, 0o644)
}

func LoadRelayLogPayload(requestID string) (*StoredLogPayload, error) {
	src := logPayloadPath(requestID)
	if src == "" {
		return nil, os.ErrNotExist
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	var out StoredLogPayload
	if err := common.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func ComputeLogPayloadMetrics(p *StoredLogPayload) (totalChars int, totalLines int, inlineAllowed bool) {
	if p == nil {
		return 0, 0, true
	}
	var sb strings.Builder
	if p.SystemPrompt != "" {
		sb.WriteString(p.SystemPrompt)
		sb.WriteString("\n")
	}
	for _, m := range p.Messages {
		sb.WriteString(m.Role)
		sb.WriteString(": ")
		sb.WriteString(m.Content)
		sb.WriteString("\n")
	}
	if p.Prompt != "" {
		sb.WriteString(p.Prompt)
		sb.WriteString("\n")
	}
	if p.Reasoning != "" {
		sb.WriteString(p.Reasoning)
		sb.WriteString("\n")
	}
	if p.Response != "" {
		sb.WriteString(p.Response)
		sb.WriteString("\n")
	}
	combined := sb.String()
	totalChars = len(combined)
	totalLines = strings.Count(combined, "\n") + 1
	inlineAllowed = totalChars <= LogPayloadInlineMaxChars && totalLines <= LogPayloadInlineMaxLines
	return totalChars, totalLines, inlineAllowed
}

func FormatLogPayloadAsText(p *StoredLogPayload) string {
	if p == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Request ID: %s\n", p.RequestID))
	sb.WriteString(fmt.Sprintf("Model: %s\n", p.Model))
	if p.CapturedAt > 0 {
		sb.WriteString(fmt.Sprintf("Captured At: %s\n", time.Unix(p.CapturedAt, 0).UTC().Format(time.RFC3339)))
	}
	if len(p.Parameters) > 0 {
		if b, err := common.Marshal(p.Parameters); err == nil {
			sb.WriteString(fmt.Sprintf("Parameters: %s\n", string(b)))
		}
	}
	sb.WriteString("\n================ SYSTEM PROMPT ================\n")
	if p.SystemPrompt != "" {
		sb.WriteString(p.SystemPrompt + "\n")
	} else {
		sb.WriteString("(none)\n")
	}
	sb.WriteString("\n================ MESSAGES / PROMPT ================\n")
	if len(p.Messages) > 0 {
		for i, m := range p.Messages {
			sb.WriteString(fmt.Sprintf("[%d] %s:\n%s\n\n", i+1, strings.ToUpper(m.Role), m.Content))
		}
	} else if p.Prompt != "" {
		sb.WriteString(p.Prompt + "\n")
	} else {
		sb.WriteString("(none)\n")
	}
	if p.Reasoning != "" {
		sb.WriteString("\n================ REASONING ================\n")
		sb.WriteString(p.Reasoning + "\n")
	}
	sb.WriteString("\n================ RESPONSE ================\n")
	if p.Response != "" {
		sb.WriteString(p.Response + "\n")
	} else {
		sb.WriteString("(empty)\n")
	}
	return sb.String()
}
