package controller

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaygroundFetchExplicitRenderDoesNotFallBackWithoutIsolation(t *testing.T) {
	t.Setenv("WEBPAGE_RENDERER_IMAGE", "")
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/fetch-webpage", strings.NewReader(`{"url":"https://safe.example/","render":true}`))
	c.Request.Header.Set("Content-Type", "application/json")
	PlaygroundFetchWebpage(c)
	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	assert.Contains(t, response.Body.String(), "isolated webpage renderer")
}

func TestPlaygroundFetchRejectsOversizedInputBeforeFetching(t *testing.T) {
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/fetch-webpage", strings.NewReader(`{"url":"https://safe.example/`+strings.Repeat("x", 16384)+`"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	PlaygroundFetchWebpage(c)
	assert.Equal(t, http.StatusBadRequest, response.Code)
}

func TestExtractWebpageContentUsesMetadataFallbackForJavaScriptShell(t *testing.T) {
	page := `<!doctype html><html><head>` +
		`<title>PixRouter &amp; API</title>` +
		`<meta content="Unlock powerful AI API keys." name="description">` +
		`<meta property="og:description" content="Social description">` +
		`</head><body><div id="root"></div>` +
		`<script src="/static/js/index.js"></script></body></html>`

	extracted := extractWebpageContent(page)

	assert.True(t, extracted.JavaScriptShell)
	assert.Equal(t, "PixRouter & API", extracted.Title)
	assert.Contains(t, extracted.Markdown, "# PixRouter & API")
	assert.Contains(t, extracted.Markdown, "Unlock powerful AI API keys.")
	assert.Contains(t, extracted.Markdown, "JavaScript")
	assert.Contains(t, extracted.Markdown, "not a complete page read")
	assert.NotContains(t, extracted.Markdown, "<script")
	assert.Equal(t, extracted.Markdown, htmlToMarkdown(page))
}

func TestExtractWebpageContentKeepsServerRenderedBodyWithoutShellWarning(t *testing.T) {
	page := `<!doctype html><html><head><title>Docs</title></head>` +
		`<body><h1>Heading</h1><p>Body text that is readable without JavaScript rendering.</p>` +
		`<script>analytics()</script></body></html>`

	extracted := extractWebpageContent(page)

	assert.False(t, extracted.JavaScriptShell)
	assert.Equal(t, "Docs", extracted.Title)
	assert.Equal(t, 1, strings.Count(extracted.Markdown, "Docs"))
	assert.Contains(t, extracted.Markdown, "# Heading")
	assert.Contains(t, extracted.Markdown, "Body text that is readable")
	assert.NotContains(t, extracted.Markdown, javascriptShellNotice)
	assert.NotContains(t, extracted.Markdown, "analytics")
}

func TestFetchPublicWebpageRetriesOneTransientGatewayFailure(t *testing.T) {
	attempts := 0
	fetch := func(req *http.Request) (*http.Response, error) {
		attempts++
		assert.Equal(t, http.MethodGet, req.Method)
		assert.Contains(t, req.Header.Get("User-Agent"), "NewAPIFetch")
		if attempts == 1 {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("temporary gateway error")),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/html"}},
			Body:       io.NopCloser(strings.NewReader("<p>ok</p>")),
		}, nil
	}

	response, err := fetchPublicWebpage(context.Background(), "https://safe.example/", fetch, 0)
	require.NoError(t, err)
	defer response.Body.Close()
	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.Equal(t, 2, attempts)
}

func TestFetchPublicWebpageDoesNotRetryRateLimitOrLongRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		retryAfter string
	}{
		{"rate limit", http.StatusTooManyRequests, ""},
		{"forbidden", http.StatusForbidden, ""},
		{"long retry after", http.StatusServiceUnavailable, "60"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			fetch := func(*http.Request) (*http.Response, error) {
				attempts++
				header := make(http.Header)
				if tc.retryAfter != "" {
					header.Set("Retry-After", tc.retryAfter)
				}
				return &http.Response{
					StatusCode: tc.status,
					Header:     header,
					Body:       io.NopCloser(strings.NewReader("response")),
				}, nil
			}
			response, err := fetchPublicWebpage(context.Background(), "https://safe.example/", fetch, 0)
			require.NoError(t, err)
			defer response.Body.Close()
			assert.Equal(t, tc.status, response.StatusCode)
			assert.Equal(t, 1, attempts)
		})
	}
}
