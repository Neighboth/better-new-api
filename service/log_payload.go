package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	logPayloadDir            = "uploads/log_payloads"
	maxCapturedPayloadBytes  = 8 << 20
	logPayloadStoredMaxBytes = 64 << 20
	LogPayloadInlineMaxChars = 4000
	LogPayloadInlineMaxLines = 120
)

type LogPayloadMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type StoredLogPayload struct {
	RequestID      string                 `json:"request_id"`
	Model          string                 `json:"model"`
	SystemPrompt   string                 `json:"system_prompt,omitempty"`
	Parameters     map[string]interface{} `json:"parameters,omitempty"`
	Messages       []LogPayloadMessage    `json:"messages,omitempty"`
	Prompt         string                 `json:"prompt,omitempty"`
	Tools          json.RawMessage        `json:"tools,omitempty"`
	RawRequest     json.RawMessage        `json:"raw_request,omitempty"`
	Response       string                 `json:"response,omitempty"`
	Reasoning      string                 `json:"reasoning,omitempty"`
	StatusCode     int                    `json:"status_code,omitempty"`
	CapturedAt     int64                  `json:"captured_at"`
	Media          []LogPayloadMedia      `json:"media,omitempty"`
	Notices        []string               `json:"notices,omitempty"`
	CaptureVersion int                    `json:"capture_version,omitempty"`
	// Set only by the submission handler, never extracted from a request or
	// provider response. Resolve the current result when the log is opened.
	VideoTaskID string `json:"video_task_id,omitempty"`
}

type LogPayloadStorageStats struct {
	FileCount  int64 `json:"file_count"`
	TotalBytes int64 `json:"total_bytes"`
	OldestAt   int64 `json:"oldest_at"`
	NewestAt   int64 `json:"newest_at"`
}

type LogPayloadCleanupResult struct {
	DeletedFiles int64 `json:"deleted_files"`
	FreedBytes   int64 `json:"freed_bytes"`
}

// LogPayloadResponseWriter tees HTTP response bytes into a bounded buffer so
// Usage Logs can display or download the exact prompt & response for both
// streaming (SSE) and non-streaming requests without touching upstream adaptors.
type LogPayloadResponseWriter struct {
	gin.ResponseWriter
	mu        sync.Mutex
	buf       bytes.Buffer
	truncated bool
}

func NewLogPayloadResponseWriter(w gin.ResponseWriter) *LogPayloadResponseWriter {
	return &LogPayloadResponseWriter{ResponseWriter: w}
}

func (w *LogPayloadResponseWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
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

// Unwrap lets http.NewResponseController reach the real writer (write
// deadlines, flushing) through the payload tee.
func (w *LogPayloadResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *LogPayloadResponseWriter) CapturedBytes() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.buf.Bytes()...)
}

// TakeCapturedResponse detaches the completed tee. The queue makes its own
// tight copy only after admission so a dropped response needs no second buffer.
func (w *LogPayloadResponseWriter) TakeCapturedResponse() ([]byte, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	data, truncated := w.buf.Bytes(), w.truncated
	w.buf = bytes.Buffer{}
	w.truncated = false
	return data, truncated
}

func (w *LogPayloadResponseWriter) Truncated() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.truncated
}

var base64DataURLRe = regexp.MustCompile(`data:[a-zA-Z0-9.+/-]+;base64,[A-Za-z0-9+/=]+`)

// RedactedFallbackMarker replaces the gateway's private fallback prompt layer
// in captured payloads. It is language-neutral; the console replaces it with
// a translated label for the reader's language when the payload is displayed.
const RedactedFallbackMarker = "[hidden]"

func sanitizePayloadText(s string) string {
	// Only the gateway's marked fallback layer is private. Keep the client's
	// own system instructions and the other layers visible. Also fail closed
	// when capture was truncated before the closing authority reminder.
	const startMarker = "--- FALLBACK PROMPT ---"
	const endMarker = "\n\nReminder of authority order:"
	if start := strings.Index(s, startMarker); start >= 0 {
		start += len(startMarker)
		end := strings.Index(s[start:], endMarker)
		if end < 0 {
			s = s[:start] + "\n" + RedactedFallbackMarker
		} else {
			s = s[:start] + "\n" + RedactedFallbackMarker + s[start+end:]
		}
	}
	s = base64DataURLRe.ReplaceAllString(s, "[base64 media omitted]")
	return redactPayloadCredentials(s)
}

// sanitizePayloadJSONValue applies sanitizePayloadText to every string inside a
// decoded JSON value, so complete request bodies can be stored and exported
// without leaking the gateway's private fallback prompt or inline base64 media.
func sanitizePayloadJSONValue(v interface{}) interface{} {
	switch val := v.(type) {
	case string:
		return sanitizePayloadText(val)
	case []interface{}:
		out := make([]interface{}, len(val))
		for i, item := range val {
			out[i] = sanitizePayloadJSONValue(item)
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(val))
		for key, item := range val {
			if isPayloadCredentialKey(key) {
				out[key] = "[redacted]"
			} else {
				out[key] = sanitizePayloadJSONValue(item)
			}
		}
		return out
	default:
		return v
	}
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

func derivePayloadDateBucket(safeID string, ts int64) string {
	if len(safeID) >= 8 {
		allDigits := true
		for i := 0; i < 8; i++ {
			if safeID[i] < '0' || safeID[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			y, m, d := safeID[0:4], safeID[4:6], safeID[6:8]
			if y >= "2020" && y <= "2099" && m >= "01" && m <= "12" && d >= "01" && d <= "31" {
				return y + "-" + m + "-" + d
			}
		}
	}
	if ts > 0 {
		return time.Unix(ts, 0).UTC().Format("2006-01-02")
	}
	return time.Now().UTC().Format("2006-01-02")
}

func payloadHashShard(safeID string) string {
	sum := sha256.Sum256([]byte(safeID))
	return hex.EncodeToString(sum[:1])
}

// shardedLogPayloadPath stores payloads in uploads/log_payloads/YYYY-MM-DD/<2hex>/<id>.json
// so no single directory ever accumulates tens of thousands of flat files.
func shardedLogPayloadPath(requestID string, ts int64) string {
	safe := sanitizeRequestIDFilename(requestID)
	if safe == "" {
		return ""
	}
	dateDir := derivePayloadDateBucket(safe, ts)
	shard := payloadHashShard(safe)
	return filepath.Join(logPayloadDir, dateDir, shard, safe+".json")
}

func legacyLogPayloadPath(requestID string) string {
	safe := sanitizeRequestIDFilename(requestID)
	if safe == "" {
		return ""
	}
	return filepath.Join(logPayloadDir, safe+".json")
}

// ResolveLogPayloadFilePath locates an existing payload file across both the new
// date+hash sharded tree and legacy flat uploads/log_payloads/<id>.json paths.
func ResolveLogPayloadFilePath(requestID string) string {
	safe := sanitizeRequestIDFilename(requestID)
	if safe == "" {
		return ""
	}
	// 1. Deterministic sharded path (derived from YYYYMMDD prefix or today)
	sharded := shardedLogPayloadPath(safe, 0)
	if _, err := os.Stat(sharded); err == nil {
		return sharded
	}
	// 2. Legacy flat path
	legacy := legacyLogPayloadPath(safe)
	if _, err := os.Stat(legacy); err == nil {
		return legacy
	}
	// 3. Fallback scan across date buckets using the deterministic 2-hex shard
	shard := payloadHashShard(safe)
	entries, err := os.ReadDir(logPayloadDir)
	if err != nil {
		return ""
	}
	for i := len(entries) - 1; i >= 0; i-- {
		ent := entries[i]
		if !ent.IsDir() {
			continue
		}
		candidate := filepath.Join(logPayloadDir, ent.Name(), shard, safe+".json")
		if _, statErr := os.Stat(candidate); statErr == nil {
			return candidate
		}
	}
	return ""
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
				} else if txt, ok := m["input_text"].(string); ok && txt != "" {
					parts = append(parts, sanitizePayloadText(txt))
				} else if txt, ok := m["output_text"].(string); ok && txt != "" {
					parts = append(parts, sanitizePayloadText(txt))
				} else if t == "tool_use" {
					name, _ := m["name"].(string)
					inp, _ := common.Marshal(m["input"])
					parts = append(parts, fmt.Sprintf("[tool_use: %s] %s", name, sanitizePayloadText(string(inp))))
				} else if t == "tool_result" {
					parts = append(parts, "[tool_result] "+extractContentString(m["content"]))
				} else if call, ok := m["functionCall"].(map[string]interface{}); ok {
					name, _ := call["name"].(string)
					args, _ := common.Marshal(call["args"])
					parts = append(parts, fmt.Sprintf("[Tool Call: %s]\n%s", name, sanitizePayloadText(string(args))))
				} else if result, ok := m["functionResponse"].(map[string]interface{}); ok {
					name, _ := result["name"].(string)
					response, _ := common.Marshal(result["response"])
					parts = append(parts, fmt.Sprintf("[Tool Result: %s]\n%s", name, sanitizePayloadText(string(response))))
				} else if t == "image_url" || t == "image" || t == "input_image" {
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
	case map[string]interface{}:
		if parts, ok := val["parts"].([]interface{}); ok {
			return extractContentString(parts)
		}
		if txt, ok := val["text"].(string); ok && txt != "" {
			return sanitizePayloadText(txt)
		}
		if b, err := common.Marshal(val); err == nil {
			return sanitizePayloadText(string(b))
		}
		return ""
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

type assembledToolCall struct {
	Index int
	ID    string
	Name  string
	Args  strings.Builder
}

func formatAssembledToolCalls(calls map[int]*assembledToolCall) string {
	if len(calls) == 0 {
		return ""
	}
	indices := make([]int, 0, len(calls))
	for idx := range calls {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	var parts []string
	for _, idx := range indices {
		tc := calls[idx]
		name := strings.TrimSpace(tc.Name)
		if name == "" {
			name = "tool"
		}
		args := strings.TrimSpace(tc.Args.String())
		if args != "" {
			parts = append(parts, fmt.Sprintf("[Tool Call: %s]\n%s", name, sanitizePayloadText(args)))
		} else {
			parts = append(parts, fmt.Sprintf("[Tool Call: %s]", name))
		}
	}
	return strings.Join(parts, "\n\n")
}

func formatJSONToolCalls(raw interface{}) string {
	arr, ok := raw.([]interface{})
	if !ok || len(arr) == 0 {
		return ""
	}
	var parts []string
	for _, item := range arr {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		args := ""
		if fn, ok := m["function"].(map[string]interface{}); ok {
			if n, ok := fn["name"].(string); ok && n != "" {
				name = n
			}
			if a, ok := fn["arguments"].(string); ok {
				args = a
			} else if fn["arguments"] != nil {
				if b, err := common.Marshal(fn["arguments"]); err == nil {
					args = string(b)
				}
			}
		} else if a, ok := m["arguments"].(string); ok {
			args = a
		}
		if name == "" {
			name = "tool"
		}
		if strings.TrimSpace(args) != "" {
			parts = append(parts, fmt.Sprintf("[Tool Call: %s]\n%s", name, sanitizePayloadText(args)))
		} else {
			parts = append(parts, fmt.Sprintf("[Tool Call: %s]", name))
		}
	}
	return strings.Join(parts, "\n\n")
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
		var errParts []string
		toolCalls := map[int]*assembledToolCall{}
		nextUnnamedIdx := 0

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
			// SSE error envelope (e.g. {"error": {"message": "...", "code": 400}})
			if errObj, ok := obj["error"]; ok && errObj != nil {
				if em, ok := errObj.(map[string]interface{}); ok {
					msg, _ := em["message"].(string)
					typ, _ := em["type"].(string)
					if msg != "" {
						if typ != "" {
							errParts = append(errParts, fmt.Sprintf("[Error: %s] %s", typ, msg))
						} else {
							errParts = append(errParts, "[Error] "+msg)
						}
					} else if b, mErr := common.Marshal(em); mErr == nil {
						errParts = append(errParts, "[Error] "+string(b))
					}
				} else {
					errParts = append(errParts, fmt.Sprintf("[Error] %v", errObj))
				}
			}
			// OpenAI chat/completion delta
			if choices, ok := obj["choices"].([]interface{}); ok && len(choices) > 0 {
				if ch, ok := choices[0].(map[string]interface{}); ok {
					if delta, ok := ch["delta"].(map[string]interface{}); ok {
						if rc, ok := delta["reasoning_content"].(string); ok {
							reasonBuf.WriteString(rc)
						} else if rc, ok := delta["reasoning"].(string); ok {
							reasonBuf.WriteString(rc)
						}
						if c, ok := delta["content"].(string); ok {
							contentBuf.WriteString(c)
						}
						if tcs, ok := delta["tool_calls"].([]interface{}); ok {
							for _, item := range tcs {
								tcm, ok := item.(map[string]interface{})
								if !ok {
									continue
								}
								idx := nextUnnamedIdx
								if rawIdx, ok := tcm["index"].(float64); ok {
									idx = int(rawIdx)
								} else {
									nextUnnamedIdx++
								}
								tc := toolCalls[idx]
								if tc == nil {
									tc = &assembledToolCall{Index: idx}
									toolCalls[idx] = tc
								}
								if idStr, ok := tcm["id"].(string); ok && idStr != "" {
									tc.ID = idStr
								}
								if fn, ok := tcm["function"].(map[string]interface{}); ok {
									if name, ok := fn["name"].(string); ok && name != "" {
										tc.Name = name
									}
									if argChunk, ok := fn["arguments"].(string); ok && argChunk != "" {
										tc.Args.WriteString(argChunk)
									}
								}
							}
						}
					} else if txt, ok := ch["text"].(string); ok {
						contentBuf.WriteString(txt)
					}
				}
			}
			// OpenAI Responses API deltas
			if typ, _ := obj["type"].(string); typ != "" {
				switch typ {
				case "response.output_text.delta":
					if d, ok := obj["delta"].(string); ok {
						contentBuf.WriteString(d)
					}
				case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
					if d, ok := obj["delta"].(string); ok {
						reasonBuf.WriteString(d)
					}
				case "response.function_call_arguments.delta":
					if d, ok := obj["delta"].(string); ok {
						tc := toolCalls[0]
						if tc == nil {
							tc = &assembledToolCall{Index: 0}
							toolCalls[0] = tc
						}
						tc.Args.WriteString(d)
					}
				}
			}
			// Claude SSE content_block_delta & content_block_start
			if cb, ok := obj["content_block"].(map[string]interface{}); ok {
				if cb["type"] == "tool_use" {
					idx := 0
					if rawIdx, ok := obj["index"].(float64); ok {
						idx = int(rawIdx)
					}
					tc := toolCalls[idx]
					if tc == nil {
						tc = &assembledToolCall{Index: idx}
						toolCalls[idx] = tc
					}
					if name, ok := cb["name"].(string); ok {
						tc.Name = name
					}
				}
			}
			if delta, ok := obj["delta"].(map[string]interface{}); ok {
				if txt, ok := delta["text"].(string); ok {
					contentBuf.WriteString(txt)
				}
				if th, ok := delta["thinking"].(string); ok {
					reasonBuf.WriteString(th)
				}
				if pj, ok := delta["partial_json"].(string); ok && pj != "" {
					idx := 0
					if rawIdx, ok := obj["index"].(float64); ok {
						idx = int(rawIdx)
					}
					tc := toolCalls[idx]
					if tc == nil {
						tc = &assembledToolCall{Index: idx}
						toolCalls[idx] = tc
					}
					tc.Args.WriteString(pj)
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
										if thought, _ := pm["thought"].(bool); thought {
											reasonBuf.WriteString(txt)
										} else {
											contentBuf.WriteString(txt)
										}
									}
								}
							}
						}
					}
				}
			}
		}

		finalContent := strings.TrimSpace(contentBuf.String())
		if tcStr := formatAssembledToolCalls(toolCalls); tcStr != "" {
			if finalContent != "" {
				finalContent += "\n\n" + tcStr
			} else {
				finalContent = tcStr
			}
		}
		if len(errParts) > 0 {
			errBlock := strings.Join(errParts, "\n")
			if finalContent != "" {
				finalContent += "\n\n" + errBlock
			} else {
				finalContent = errBlock
			}
		}
		if finalContent != "" || reasonBuf.Len() > 0 {
			return sanitizePayloadText(finalContent), sanitizePayloadText(reasonBuf.String())
		}
	}

	// Non-streaming JSON response
	var obj map[string]interface{}
	if err := common.Unmarshal(trimmed, &obj); err == nil {
		// Error envelope
		if errObj, ok := obj["error"]; ok && errObj != nil {
			if em, ok := errObj.(map[string]interface{}); ok {
				if msg, ok := em["message"].(string); ok && msg != "" {
					typ, _ := em["type"].(string)
					if typ != "" {
						return sanitizePayloadText(fmt.Sprintf("[Error: %s] %s", typ, msg)), ""
					}
					return sanitizePayloadText("[Error] " + msg), ""
				}
			}
		}
		var reason string
		// OpenAI Chat Completions
		if choices, ok := obj["choices"].([]interface{}); ok && len(choices) > 0 {
			if ch, ok := choices[0].(map[string]interface{}); ok {
				if msg, ok := ch["message"].(map[string]interface{}); ok {
					if rc, ok := msg["reasoning_content"].(string); ok {
						reason = sanitizePayloadText(rc)
					} else if rc, ok := msg["reasoning"].(string); ok {
						reason = sanitizePayloadText(rc)
					}
					body := strings.TrimSpace(extractContentString(msg["content"]))
					if tcStr := formatJSONToolCalls(msg["tool_calls"]); tcStr != "" {
						if body != "" {
							body += "\n\n" + tcStr
						} else {
							body = tcStr
						}
					}
					return body, reason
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
					switch m["type"] {
					case "thinking":
						if th, ok := m["thinking"].(string); ok {
							reasonParts = append(reasonParts, th)
						}
					case "tool_use":
						name, _ := m["name"].(string)
						inp, _ := common.Marshal(m["input"])
						parts = append(parts, fmt.Sprintf("[Tool Call: %s]\n%s", name, string(inp)))
					default:
						if txt, ok := m["text"].(string); ok {
							parts = append(parts, txt)
						}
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
						var reasonTxts []string
						for _, p := range parts {
							if pm, ok := p.(map[string]interface{}); ok {
								if txt, ok := pm["text"].(string); ok {
									if thought, _ := pm["thought"].(bool); thought {
										reasonTxts = append(reasonTxts, txt)
									} else {
										txts = append(txts, txt)
									}
								}
							}
						}
						if len(txts) > 0 || len(reasonTxts) > 0 {
							return sanitizePayloadText(strings.Join(txts, "\n")), sanitizePayloadText(strings.Join(reasonTxts, "\n"))
						}
					}
				}
			}
		}
		// OpenAI Responses API output_text / output items
		if outTxt, ok := obj["output_text"].(string); ok && outTxt != "" {
			return sanitizePayloadText(outTxt), ""
		}
		if outputArr, ok := obj["output"].([]interface{}); ok && len(outputArr) > 0 {
			var parts []string
			var reasonParts []string
			for _, item := range outputArr {
				m, ok := item.(map[string]interface{})
				if !ok {
					continue
				}
				switch m["type"] {
				case "reasoning":
					if s := extractContentString(m["summary"]); s != "" {
						reasonParts = append(reasonParts, s)
					}
				case "function_call":
					name, _ := m["name"].(string)
					args, _ := m["arguments"].(string)
					parts = append(parts, fmt.Sprintf("[Tool Call: %s]\n%s", name, args))
				case "message":
					if s := extractContentString(m["content"]); s != "" {
						parts = append(parts, s)
					}
				}
			}
			if len(parts) > 0 || len(reasonParts) > 0 {
				return sanitizePayloadText(strings.Join(parts, "\n\n")), sanitizePayloadText(strings.Join(reasonParts, "\n"))
			}
		}
	}

	return sanitizePayloadText(string(trimmed)), ""
}

// SaveRelayLogPayload parses the request & captured response and stores it
// asynchronously in a date+hash sharded directory keyed by request_id.
func SaveRelayLogPayload(requestID string, modelName string, reqBody []byte, respBody []byte, statusCode int) {
	capture := CaptureRelayLogRequest(requestID, 0, "application/json", bytes.NewReader(reqBody))
	SaveCapturedRelayLogPayload(requestID, modelName, capture, respBody, "", false, statusCode)
}

func buildRelayLogPayload(requestID string, modelName string, reqBody []byte, respBody []byte, statusCode int) *StoredLogPayload {
	now := time.Now().Unix()
	payload := StoredLogPayload{
		RequestID:  requestID,
		Model:      modelName,
		Parameters: map[string]interface{}{},
		StatusCode: statusCode,
		CapturedAt: now,
	}

	if len(reqBody) > 0 {
		var reqObj map[string]interface{}
		if err := common.Unmarshal(reqBody, &reqObj); err == nil {
			reqObj, _ = sanitizePayloadJSONValue(reqObj).(map[string]interface{})
			if m, ok := reqObj["model"].(string); ok && m != "" && payload.Model == "" {
				payload.Model = m
			}
			// Extract parameters
			for _, key := range []string{
				"temperature", "top_p", "top_k", "max_tokens", "max_completion_tokens",
				"max_output_tokens", "presence_penalty", "frequency_penalty", "seed",
				"reasoning_effort", "stream", "n", "stop", "response_format", "tool_choice",
			} {
				if v, ok := reqObj[key]; ok && v != nil {
					payload.Parameters[key] = v
				}
			}
			if tools, ok := reqObj["tools"].([]interface{}); ok && len(tools) > 0 {
				payload.Parameters["tools_count"] = len(tools)
			}
			// Claude / Responses / Gemini top-level system or instructions
			if sysStr := extractContentString(reqObj["system"]); sysStr != "" {
				payload.SystemPrompt = sysStr
			} else if instStr := extractContentString(reqObj["instructions"]); instStr != "" {
				payload.SystemPrompt = instStr
			} else if sysInst := extractContentString(reqObj["systemInstruction"]); sysInst != "" {
				payload.SystemPrompt = sysInst
			} else if sysInst := extractContentString(reqObj["system_instruction"]); sysInst != "" {
				payload.SystemPrompt = sysInst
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
					if tcStr := formatJSONToolCalls(mm["tool_calls"]); tcStr != "" {
						if content != "" {
							content += "\n\n" + tcStr
						} else {
							content = tcStr
						}
					}
					if (role == "system" || role == "developer") && payload.SystemPrompt == "" {
						payload.SystemPrompt = content
					}
					payload.Messages = append(payload.Messages, LogPayloadMessage{
						Role:    role,
						Content: content,
					})
				}
			}
			// OpenAI Responses API structured input array
			if inpArr, ok := reqObj["input"].([]interface{}); ok && len(payload.Messages) == 0 {
				for _, item := range inpArr {
					im, ok := item.(map[string]interface{})
					if !ok {
						if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
							payload.Messages = append(payload.Messages, LogPayloadMessage{
								Role:    "user",
								Content: sanitizePayloadText(s),
							})
						}
						continue
					}
					role, _ := im["role"].(string)
					if role == "" {
						if typ, _ := im["type"].(string); typ != "" {
							role = typ
						} else {
							role = "user"
						}
					}
					content := extractContentString(im["content"])
					if content == "" {
						if out, ok := im["output"].(string); ok {
							content = sanitizePayloadText(out)
						} else if args, ok := im["arguments"].(string); ok {
							name, _ := im["name"].(string)
							content = fmt.Sprintf("[Tool Call: %s]\n%s", name, sanitizePayloadText(args))
						}
					}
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
			// Prompt / Input string fallback (completions, embeddings, responses, images)
			if p := extractContentString(reqObj["prompt"]); p != "" {
				payload.Prompt = p
			} else if inp, ok := reqObj["input"].(string); ok && strings.TrimSpace(inp) != "" && len(payload.Messages) == 0 {
				payload.Prompt = sanitizePayloadText(inp)
			}
			// Keep the complete request (messages, tools, tool_choice and every
			// other parameter the client sent) so user archive exports can show
			// the exact request content instead of only the extracted preview.
			if tools, ok := reqObj["tools"]; ok && tools != nil {
				if rawTools, err := common.Marshal(sanitizePayloadJSONValue(tools)); err == nil {
					payload.Tools = rawTools
				}
			}
			if rawReq, err := common.Marshal(sanitizePayloadJSONValue(reqObj)); err == nil {
				payload.RawRequest = rawReq
			}
		} else {
			// Request body wasn't JSON (e.g. multipart audio/image upload); keep safe text preview if printable.
			if rawText := strings.TrimSpace(string(reqBody)); rawText != "" && len(rawText) < 4096 && !bytes.Contains(reqBody, []byte{0}) {
				payload.Prompt = sanitizePayloadText(rawText)
			}
		}
	}

	payload.Response, payload.Reasoning = extractResponseTextAndReasoning(respBody)
	sanitizeStoredLogPayload(&payload)
	if payload.SystemPrompt == "" && len(payload.Messages) == 0 && payload.Prompt == "" && len(payload.Tools) == 0 && len(payload.RawRequest) == 0 && payload.Response == "" && payload.Reasoning == "" {
		return nil
	}
	return &payload
}

func persistRelayLogPayload(payload *StoredLogPayload) bool {
	dst := shardedLogPayloadPath(payload.RequestID, payload.CapturedAt)
	if dst == "" {
		return false
	}
	encoded, err := common.Marshal(payload)
	if err != nil {
		return false
	}
	fileErr := writeLogPayloadJSON(dst, encoded)
	if fileErr != nil {
		common.SysError("failed to write log payload cache")
	}
	// Durable copy: survives container restarts and is visible to every node
	// sharing the database. The file above is only a fast local cache.
	durable := model.SaveLogPayloadRecord(payload.RequestID, string(encoded), payload.CapturedAt)
	return fileErr == nil || durable
}

func LoadRelayLogPayload(requestID string) (*StoredLogPayload, error) {
	var data []byte
	fromDatabase := false
	if src := ResolveLogPayloadFilePath(requestID); src != "" {
		if root, err := openLogPayloadRoot(false); err == nil {
			relative, _ := filepath.Rel(logPayloadDir, src)
			file, err := root.Open(relative)
			if err == nil {
				info, statErr := file.Stat()
				if statErr == nil && info.Mode().IsRegular() && info.Size() <= logPayloadStoredMaxBytes {
					data, _ = io.ReadAll(io.LimitReader(file, logPayloadStoredMaxBytes+1))
				}
				file.Close()
			}
			root.Close()
		}
	}
	if data == nil {
		if raw, ok := model.GetLogPayloadRecord(requestID); ok {
			data = []byte(raw)
			fromDatabase = true
		}
	}
	if data == nil || len(data) > logPayloadStoredMaxBytes {
		return nil, os.ErrNotExist
	}
	var out StoredLogPayload
	if err := common.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if out.RequestID != requestID {
		return nil, os.ErrNotExist
	}
	sanitizeStoredLogPayload(&out)
	for i, asset := range out.Media {
		if asset.Status != "retained" {
			continue
		}
		file, err := OpenLogPayloadMedia(requestID, asset)
		if err == nil {
			file.Close()
			continue
		}
		out.Media[i].Status = "unavailable"
		found := false
		for _, notice := range out.Notices {
			if notice == "media_unavailable" {
				found = true
				break
			}
		}
		if !found {
			out.Notices = append(out.Notices, "media_unavailable")
		}
	}
	if fromDatabase {
		// A DB read happens only on a local miss. Restore the sanitized file
		// cache so repeated inspector opens do not keep querying the database.
		if dst := shardedLogPayloadPath(requestID, out.CapturedAt); dst != "" {
			if encoded, err := common.Marshal(out); err == nil {
				if err := writeLogPayloadJSON(dst, encoded); err != nil {
					common.SysError("failed to cache log payload")
				}
			}
		}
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

func truncatePreviewSection(s string, maxChars int, maxLines int) (string, bool) {
	if s == "" {
		return "", false
	}
	truncated := false
	lines := strings.Split(s, "\n")
	if len(lines) > maxLines {
		s = strings.Join(lines[:maxLines], "\n")
		truncated = true
	}
	if len(s) > maxChars {
		runes := []rune(s)
		if len(runes) > maxChars {
			s = string(runes[:maxChars])
			truncated = true
		}
	}
	if truncated {
		s = strings.TrimRight(s, "\n ") + "\n..."
	}
	return s, truncated
}

// BuildLogPayloadPreview produces structured boxed preview fields even when a
// payload is massive, so the UI always displays System Prompt, Messages,
// Reasoning, and Response in clean individual cards with first-N-line previews.
func BuildLogPayloadPreview(p *StoredLogPayload) (sysPrompt string, msgs []LogPayloadMessage, prompt string, reasoning string, response string, truncated bool) {
	if p == nil {
		return "", nil, "", "", "", false
	}
	var t bool
	sysPrompt, t = truncatePreviewSection(sanitizePayloadText(p.SystemPrompt), 1200, 14)
	if t {
		truncated = true
	}
	prompt, t = truncatePreviewSection(p.Prompt, 1200, 14)
	if t {
		truncated = true
	}
	reasoning, t = truncatePreviewSection(p.Reasoning, 1200, 14)
	if t {
		truncated = true
	}
	response, t = truncatePreviewSection(p.Response, 1800, 18)
	if t {
		truncated = true
	}
	if len(p.Messages) > 0 {
		msgs = make([]LogPayloadMessage, 0, len(p.Messages))
		for _, m := range p.Messages {
			c, mt := truncatePreviewSection(sanitizePayloadText(m.Content), 1000, 12)
			if mt {
				truncated = true
			}
			msgs = append(msgs, LogPayloadMessage{Role: m.Role, Content: c})
		}
	}
	return sysPrompt, msgs, prompt, reasoning, response, truncated
}

func FormatLogPayloadAsText(p *StoredLogPayload) string {
	if p == nil {
		return ""
	}
	copy := *p
	copy.Messages = append([]LogPayloadMessage(nil), p.Messages...)
	sanitizeStoredLogPayload(&copy)
	p = &copy
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Request ID: %s\n", p.RequestID))
	sb.WriteString(fmt.Sprintf("Model: %s\n", p.Model))
	sb.WriteString(fmt.Sprintf("Status Code: %d\n", p.StatusCode))
	if p.CapturedAt > 0 {
		sb.WriteString(fmt.Sprintf("Captured At: %s\n", time.Unix(p.CapturedAt, 0).UTC().Format(time.RFC3339)))
	}
	if len(p.Notices) > 0 {
		sb.WriteString("Capture notices: " + strings.Join(p.Notices, ", ") + "\n")
	}
	if p.CaptureVersion < 2 {
		sb.WriteString("Historical capture: earlier size limits or omitted media may apply. Missing content cannot be reconstructed.\n")
	}
	for _, asset := range p.Media {
		sb.WriteString(fmt.Sprintf("Media: %s | %s | %s | %s | %d bytes | %s\n", asset.ID, asset.Direction, asset.Kind, asset.Name, asset.Size, asset.Status))
	}
	if len(p.Parameters) > 0 {
		if b, err := common.Marshal(p.Parameters); err == nil {
			sb.WriteString(fmt.Sprintf("Parameters: %s\n", string(b)))
		}
	}
	sb.WriteString("\n================ SYSTEM PROMPT ================\n")
	if p.SystemPrompt != "" {
		sb.WriteString(sanitizePayloadText(p.SystemPrompt) + "\n")
	} else {
		sb.WriteString("(none)\n")
	}
	sb.WriteString("\n================ MESSAGES / PROMPT ================\n")
	if len(p.Messages) > 0 {
		for i, m := range p.Messages {
			sb.WriteString(fmt.Sprintf("[%d] %s:\n%s\n\n", i+1, strings.ToUpper(m.Role), sanitizePayloadText(m.Content)))
		}
	} else if p.Prompt != "" {
		sb.WriteString(p.Prompt + "\n")
	} else {
		sb.WriteString("(none)\n")
	}
	if len(p.Tools) > 0 {
		sb.WriteString("\n================ CLIENT TOOLS (RETAINED JSON) ================\n")
		sb.Write(p.Tools)
		sb.WriteByte('\n')
	}
	if len(p.RawRequest) > 0 {
		sb.WriteString("\n================ FULL RETAINED REQUEST JSON ================\n")
		sb.Write(p.RawRequest)
		sb.WriteByte('\n')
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

// GetLogPayloadStorageStats scans uploads/log_payloads (both sharded and legacy
// files) and returns current file count and total disk bytes.
func GetLogPayloadStorageStats() (*LogPayloadStorageStats, error) {
	stats := &LogPayloadStorageStats{}
	root, err := openLogPayloadRoot(false)
	if os.IsNotExist(err) {
		return stats, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(_ string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !isLogPayloadStorageFile(entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		stats.FileCount++
		stats.TotalBytes += info.Size()
		mod := info.ModTime().Unix()
		if stats.OldestAt == 0 || mod < stats.OldestAt {
			stats.OldestAt = mod
		}
		if mod > stats.NewestAt {
			stats.NewestAt = mod
		}
		return nil
	})
	return stats, err
}

type relayLogPayloadJob struct {
	requestID           string
	modelName           string
	capture             *RelayLogPayloadCapture
	respBody            []byte
	responseContentType string
	responseTruncated   bool
	statusCode          int
	bytes               int64
}

var (
	relayLogPayloadOnce sync.Once
	relayLogPayloadJobs *relayLogPayloadQueue
)

type relayLogPayloadQueue struct {
	mu       sync.Mutex
	jobs     chan relayLogPayloadJob
	bytes    int64
	maxBytes int64
}

func (queue *relayLogPayloadQueue) enqueue(job relayLogPayloadJob) bool {
	if job.capture == nil || job.requestID == "" || job.capture.requestID != job.requestID {
		discardLogPayloadCapture(job.capture)
		return false
	}
	if len(job.respBody) > maxCapturedPayloadBytes {
		job.respBody = job.respBody[:maxCapturedPayloadBytes]
		job.responseTruncated = true
	}
	job.bytes = int64(len(job.capture.Body) + len(job.respBody))
	for _, pending := range job.capture.remote {
		job.bytes += int64(len(pending.url))
	}
	queue.mu.Lock()
	defer queue.mu.Unlock()
	if job.bytes > queue.maxBytes-queue.bytes || len(queue.jobs) == cap(queue.jobs) {
		discardLogPayloadCapture(job.capture)
		return false
	}
	// Request snapshots are transferred to the queue. Response writers may be
	// reused or released as soon as enqueue returns, so the tee is copied here.
	job.respBody = append([]byte(nil), job.respBody...)
	queue.bytes += job.bytes
	queue.jobs <- job
	return true
}

func (queue *relayLogPayloadQueue) persist(job relayLogPayloadJob) {
	defer func() {
		queue.mu.Lock()
		queue.bytes -= job.bytes
		queue.mu.Unlock()
	}()
	SaveCapturedRelayLogPayload(job.requestID, job.modelName, job.capture, job.respBody, job.responseContentType, job.responseTruncated, job.statusCode)
}

// EnqueueSaveCapturedRelayLogPayload takes ownership of capture, including its
// private assets. A dropped job deletes them. Two workers, eight pending jobs
// and 32 MiB of queued+in-flight input buffers bound asynchronous persistence.
func EnqueueSaveCapturedRelayLogPayload(requestID, modelName string, capture *RelayLogPayloadCapture, response []byte, responseContentType string, responseTruncated bool, status int) bool {
	relayLogPayloadOnce.Do(func() {
		relayLogPayloadJobs = &relayLogPayloadQueue{jobs: make(chan relayLogPayloadJob, 8), maxBytes: 32 << 20}
		for i := 0; i < 2; i++ {
			go func() {
				for job := range relayLogPayloadJobs.jobs {
					relayLogPayloadJobs.persist(job)
				}
			}()
		}
	})
	return relayLogPayloadJobs.enqueue(relayLogPayloadJob{requestID: requestID, modelName: modelName, capture: capture, respBody: response, responseContentType: responseContentType, responseTruncated: responseTruncated, statusCode: status})
}

// EnqueueSaveRelayLogPayload is the legacy JSON-only integration. New relay
// hooks should snapshot an independent BodyStorage reader with its content type.
func EnqueueSaveRelayLogPayload(requestID string, modelName string, reqBody []byte, respBody []byte, statusCode int) {
	capture := CaptureRelayLogRequest(requestID, 0, "application/json", bytes.NewReader(reqBody))
	EnqueueSaveCapturedRelayLogPayload(requestID, modelName, capture, respBody, "", false, statusCode)
}

// CleanupLogPayloads removes payload files older than keepDays (or ALL files if
// keepDays <= 0) and prunes empty date/hash subdirectories. The durable
// database copy is pruned on the same schedule.
func CleanupLogPayloads(keepDays int) (*LogPayloadCleanupResult, error) {
	res, err := cleanupLogPayloadsInDir(logPayloadDir, keepDays, 0)
	if keepDays > 0 {
		_, _ = model.DeleteLogPayloadRecordsBefore(time.Now().AddDate(0, 0, -keepDays).Unix())
	} else {
		_, _ = model.DeleteLogPayloadRecordsBefore(time.Now().Unix() + 1)
	}
	return res, err
}

type logPayloadFileMeta struct {
	path    string
	size    int64
	modTime int64
}

func cleanupLogPayloadsInDir(root string, keepDays int, maxBytes int64) (*LogPayloadCleanupResult, error) {
	res := &LogPayloadCleanupResult{}
	info, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return res, nil
	}
	if err != nil {
		return res, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return res, fmt.Errorf("unsafe payload directory")
	}
	storage, err := os.OpenRoot(root)
	if err != nil {
		return res, err
	}
	defer storage.Close()
	var cutoff time.Time
	if keepDays > 0 {
		cutoff = time.Now().Add(-time.Duration(keepDays) * 24 * time.Hour)
	}
	var dirs []string
	var kept []logPayloadFileMeta
	var keptBytes int64
	err = fs.WalkDir(storage.FS(), ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() {
			if path != "." {
				dirs = append(dirs, path)
			}
			return nil
		}
		if !isLogPayloadStorageFile(entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		size := info.Size()
		if keepDays <= 0 || info.ModTime().Before(cutoff) {
			if rmErr := storage.Remove(path); rmErr == nil {
				res.DeletedFiles++
				res.FreedBytes += size
			}
			return nil
		}
		if maxBytes > 0 {
			kept = append(kept, logPayloadFileMeta{
				path:    path,
				size:    size,
				modTime: info.ModTime().UnixNano(),
			})
			keptBytes += size
		}
		return nil
	})
	if maxBytes > 0 && keptBytes > maxBytes {
		sort.Slice(kept, func(i, j int) bool { return kept[i].modTime < kept[j].modTime })
		for _, f := range kept {
			if keptBytes <= maxBytes {
				break
			}
			if rmErr := storage.Remove(f.path); rmErr == nil {
				keptBytes -= f.size
				res.DeletedFiles++
				res.FreedBytes += f.size
			}
		}
	}
	// Prune empty directories bottom-up
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = storage.Remove(d)
	}
	return res, err
}

func isLogPayloadStorageFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".json" || ext == ".bin" || ext == ".tmp"
}

var logPayloadRetentionOnce sync.Once

// StartLogPayloadRetentionWorker enforces age and disk size budgets on
// uploads/log_payloads periodically so relay payload captures never fill disk.
func StartLogPayloadRetentionWorker() {
	logPayloadRetentionOnce.Do(func() {
		go func() {
			runOnce := func() {
				keepDays := 3
				if v := strings.TrimSpace(os.Getenv("LOG_PAYLOAD_RETENTION_DAYS")); v != "" {
					if n, err := strconv.Atoi(v); err == nil && n > 0 {
						keepDays = n
					}
				}
				maxGB := 4
				if v := strings.TrimSpace(os.Getenv("LOG_PAYLOAD_MAX_GB")); v != "" {
					if n, err := strconv.Atoi(v); err == nil && n > 0 {
						maxGB = n
					}
				}
				_, _ = cleanupLogPayloadsInDir(logPayloadDir, keepDays, int64(maxGB)*1024*1024*1024)
				_, _ = model.DeleteLogPayloadRecordsBefore(time.Now().AddDate(0, 0, -keepDays).Unix())
			}
			time.Sleep(2 * time.Minute)
			runOnce()
			ticker := time.NewTicker(30 * time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				runOnce()
			}
		}()
	})
}
