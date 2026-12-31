package model

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRequestClientName(t *testing.T) {
	cases := []struct{ ua, title, want string }{
		{"claude-code/2.1.45", "", "Claude Code"},
		{"claude-cli/1.0", "", "Claude Code"},
		{"RooCode/3.5", "", "Roo Code"},
		{"codex_cli_rs/1", "", "Codex"},
		{"node", "Roo Code", "Roo Code"},
		{"python/3", "", ""},
		{"", " abc\nxyz ", "abcxyz"},
		{"", strings.Repeat("a", 90), strings.Repeat("a", 80)},
		{"claude-code/2", "Misleading title", "Claude Code"},
	}
	for _, tc := range cases {
		h := http.Header{}
		h.Set("User-Agent", tc.ua)
		h.Set("X-Title", tc.title)
		assert.Equal(t, tc.want, requestClientName(h))
	}
}

func TestRequestMetadataNeverStoresCredentialsOrMutatesInput(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses?secret=hidden", nil)
	c.Request.Header.Set("Authorization", "Bearer secret")
	c.Request.Header.Set("Cookie", "session=secret")
	c.Request.Header.Set("X-Api-Key", "secret")
	c.Request.Header.Set("User-Agent", "OpenAI/NodeJS")
	c.Request.Header.Set("X-Title", "Kilo Code")
	admin := map[string]any{"existing": true}
	original := map[string]any{"admin_info": admin}
	result := withRequestMetadata(c, original)
	headers := result["admin_info"].(map[string]any)["request_headers"].(map[string]string)
	assert.Equal(t, map[string]string{"User-Agent": "OpenAI/NodeJS", "X-Title": "Kilo Code"}, headers)
	assert.NotContains(t, admin, "request_headers")
}
