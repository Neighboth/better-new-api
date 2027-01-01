package controller

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaygroundFetchDoesNotHideJavaScriptRenderFailures(t *testing.T) {
	previousConfigured, previousRender, previousFetch := webpageRendererConfigured, renderWebpage, fetchWebpageText
	t.Cleanup(func() {
		webpageRendererConfigured, renderWebpage, fetchWebpageText = previousConfigured, previousRender, previousFetch
	})
	webpageRendererConfigured = func() bool { return true }
	fetchWebpageText = func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(`<title>App</title><meta name="description" content="Only metadata"><div id="root"></div><script>boot()</script>`))}, nil
	}
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"deadline", context.DeadlineExceeded, http.StatusGatewayTimeout},
		{"unavailable", service.ErrWebpageRendererUnavailable, http.StatusServiceUnavailable},
		{"rate limit", &service.WebRateLimitError{Seconds: 60}, http.StatusTooManyRequests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			renderWebpage = func(ctx context.Context, _ string) (*service.RenderedWebpage, error) {
				deadline, ok := ctx.Deadline()
				assert.True(t, ok, "all fetch stages must share a bounded request context")
				if ok {
					assert.LessOrEqual(t, time.Until(deadline), 40*time.Second)
				}
				return nil, tc.err
			}
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/fetch-webpage", strings.NewReader(`{"url":"https://example.com/spa"}`))
			c.Request.Header.Set("Content-Type", "application/json")
			PlaygroundFetchWebpage(c)
			assert.Equal(t, tc.status, response.Code, response.Body.String())
			assert.NotContains(t, response.Body.String(), `"success":true`)
			assert.NotContains(t, response.Body.String(), "Only metadata")
		})
	}
}

func TestPlaygroundFetchDoesNotRenderAroundUpstreamRateLimit(t *testing.T) {
	previousConfigured, previousRender, previousFetch := webpageRendererConfigured, renderWebpage, fetchWebpageText
	t.Cleanup(func() {
		webpageRendererConfigured, renderWebpage, fetchWebpageText = previousConfigured, previousRender, previousFetch
	})
	webpageRendererConfigured = func() bool { return true }
	fetchWebpageText = func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"60"}}, Body: io.NopCloser(strings.NewReader("limited"))}, nil
	}
	renderWebpage = func(context.Context, string) (*service.RenderedWebpage, error) {
		t.Error("429 must not trigger a second browser request")
		return &service.RenderedWebpage{Markdown: "wrong"}, nil
	}
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/fetch-webpage", strings.NewReader(`{"url":"https://example.com/busy"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	PlaygroundFetchWebpage(c)
	assert.Equal(t, http.StatusTooManyRequests, response.Code)
	assert.Equal(t, "60", response.Header().Get("Retry-After"))
}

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
		`<title>NewAPI &amp; API</title>` +
		`<meta content="Unlock powerful AI API keys." name="description">` +
		`<meta property="og:description" content="Social description">` +
		`</head><body><div id="root"></div>` +
		`<script src="/static/js/index.js"></script></body></html>`

	extracted := extractWebpageContent(page)

	assert.True(t, extracted.JavaScriptShell)
	assert.Equal(t, "NewAPI & API", extracted.Title)
	assert.Contains(t, extracted.Markdown, "# NewAPI & API")
	assert.Contains(t, extracted.Markdown, "Unlock powerful AI API keys.")
	assert.Contains(t, extracted.Markdown, "JavaScript")
	assert.Contains(t, extracted.Markdown, "not a complete page read")
	assert.NotContains(t, extracted.Markdown, "<script")
	assert.Equal(t, extracted.Markdown, htmlToMarkdown(page))
}

func TestExtractWebpageContentKeepsServerRenderedBodyWithoutShellWarning(t *testing.T) {
	page := `<!doctype html><html><head><title>Docs</title></head>` +
		`<body><h1>Heading</h1><p>Body text that is readable without JavaScript rendering.</p>` +
		`<script>const icon = '<svg><path /></svg>'; analytics()</script></body></html>`

	extracted := extractWebpageContent(page)

	assert.False(t, extracted.JavaScriptShell)
	assert.Equal(t, "Docs", extracted.Title)
	assert.Equal(t, 1, strings.Count(extracted.Markdown, "Docs"))
	assert.Contains(t, extracted.Markdown, "# Heading")
	assert.Contains(t, extracted.Markdown, "Body text that is readable")
	assert.NotContains(t, extracted.Markdown, javascriptShellNotice)
	assert.NotContains(t, extracted.Markdown, "analytics")
}

func TestFetchPublicWebpageRetriesTransientNetworkErrorOnce(t *testing.T) {
	attempts := 0
	fetch := func(request *http.Request) (*http.Response, error) {
		assert.Contains(t, request.Header.Get("Accept"), "text/html")
		assert.NotContains(t, request.Header.Get("Accept"), "text/markdown", "optional markdown negotiation can route normal pages to a missing endpoint")
		attempts++
		if attempts == 1 {
			return nil, errors.New("connection reset by peer")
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

func TestPlaygroundFetchRendersJavaScriptShellWhenRendererIsConfigured(t *testing.T) {
	previousConfigured := webpageRendererConfigured
	previousRender := renderWebpage
	previousFetch := fetchWebpageText
	t.Cleanup(func() {
		webpageRendererConfigured = previousConfigured
		renderWebpage = previousRender
		fetchWebpageText = previousFetch
	})
	webpageRendererConfigured = func() bool { return true }
	shell := `<!doctype html><html><head><title>App</title></head><body><div id="root"></div><script src="/app.js"></script></body></html>`
	fetchWebpageText = func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(shell))}, nil
	}
	renderWebpage = func(_ context.Context, target string) (*service.RenderedWebpage, error) {
		assert.Equal(t, "https://example.com/spa", target)
		return &service.RenderedWebpage{Title: "App", Markdown: "# App\n\nFull rendered content", Bytes: 1200}, nil
	}
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/fetch-webpage", strings.NewReader(`{"url":"https://example.com/spa"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	PlaygroundFetchWebpage(c)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `"rendered":true`)
	assert.Contains(t, response.Body.String(), "Full rendered content")
	assert.NotContains(t, response.Body.String(), "not a complete page read")
}

func TestPlaygroundFetchUsesRendererWhenTargetBlocksPlainClient(t *testing.T) {
	previousConfigured := webpageRendererConfigured
	previousRender := renderWebpage
	previousFetch := fetchWebpageText
	t.Cleanup(func() {
		webpageRendererConfigured = previousConfigured
		renderWebpage = previousRender
		fetchWebpageText = previousFetch
	})
	webpageRendererConfigured = func() bool { return true }
	fetchWebpageText = func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusForbidden, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("blocked"))}, nil
	}
	renderWebpage = func(context.Context, string) (*service.RenderedWebpage, error) {
		return &service.RenderedWebpage{Title: "Protected", Markdown: "# Protected\n\nRendered through the browser", Bytes: 900}, nil
	}
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/fetch-webpage", strings.NewReader(`{"url":"https://example.com/blocked"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	PlaygroundFetchWebpage(c)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "Rendered through the browser")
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
