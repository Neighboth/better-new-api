package model

import (
	"github.com/gin-gonic/gin"
	"maps"
	"net/http"
	"strings"
	"unicode"
)

// requestClientName extracts an application name, not a version or a raw
// user agent. Headers are client supplied and must never be treated as proof
// of identity. X-Title is used by OpenRouter-compatible clients such as Roo.
func requestClientName(header http.Header) string {
	userAgent := strings.ToLower(header.Get("User-Agent"))
	known := []struct{ marker, name string }{
		{"claude-code", "Claude Code"}, {"claude-cli", "Claude Code"},
		{"roocode", "Roo Code"}, {"roo-code", "Roo Code"},
		{"codex_cli_rs", "Codex"}, {"codex-cli", "Codex"},
		{"opencode", "OpenCode"}, {"cline", "Cline"},
		{"cursor", "Cursor"}, {"aider", "Aider"},
		{"continue", "Continue"},
	}
	// A specific product UA is more reliable than an arbitrary title.
	for _, item := range known {
		if strings.Contains(userAgent, item.marker) {
			return item.name
		}
	}
	title := strings.TrimSpace(header.Get("X-Title"))
	if title == "" {
		return ""
	}
	// Do not persist control characters or unbounded user-supplied strings.
	clean := make([]rune, 0, 80)
	for _, r := range title {
		if unicode.IsControl(r) {
			continue
		}
		if len(clean) == 80 {
			break
		}
		clean = append(clean, r)
	}
	return strings.TrimSpace(string(clean))
}

// Never copy credentials, cookies, query strings or arbitrary headers.
// User-facing logs already strip admin_info.
func withRequestMetadata(c *gin.Context, other map[string]any) map[string]any {
	if c == nil || c.Request == nil {
		return other
	}
	headers := map[string]string{}
	for _, name := range []string{"User-Agent", "Accept", "Accept-Language", "Content-Type", "Content-Encoding", "X-Title", "Originator", "X-Client-Name", "X-App-Name", "OpenAI-Beta", "Anthropic-Version"} {
		v := strings.TrimSpace(c.Request.Header.Get(name))
		if v == "" {
			continue
		}
		if len(v) > 512 {
			v = v[:512]
		}
		headers[name] = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, v)
	}
	if len(headers) == 0 {
		return other
	}
	out := map[string]any{}
	maps.Copy(out, other)
	admin := map[string]any{}
	old, _ := other["admin_info"].(map[string]any)
	maps.Copy(admin, old)
	admin["request_headers"] = headers
	out["admin_info"] = admin
	return out
}
