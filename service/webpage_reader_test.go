package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadWebpageNegotiatesHTMLInsteadOfAnOptionalMarkdownEndpoint(t *testing.T) {
	result, err := readWebpageMarkdown(t.Context(), "https://93.184.216.34/", func(req *http.Request) (*http.Response, error) {
		assert.Contains(t, req.Header.Get("Accept"), "text/html")
		assert.NotContains(t, req.Header.Get("Accept"), "text/markdown", "React.dev routes markdown negotiation to an unavailable endpoint")
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("<title>React</title><p>Learn React</p>"))}, nil
	}, false, nil)
	require.NoError(t, err)
	assert.Equal(t, "React", result.Title)
	assert.Contains(t, result.Markdown, "Learn React")
}

func TestReadWebpageJavaScriptShellRequiresActualRenderedContent(t *testing.T) {
	shell := `<title>Metadata only</title><meta name="description" content="not the DOM"><div id="root"></div><script src="/app.js"></script>`
	for _, tc := range []struct {
		name string
		page *RenderedWebpage
		err  error
	}{
		{name: "rendered DOM", page: &RenderedWebpage{Title: "Hydrated page", Markdown: "Actual article from the JavaScript DOM"}},
		{name: "unavailable", err: ErrWebpageRendererUnavailable},
		{name: "timeout", err: context.DeadlineExceeded},
		{name: "anti-bot", err: ErrWebpageAccessChallenge},
		{name: "empty", page: &RenderedWebpage{}, err: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := readWebpageMarkdown(context.Background(), "https://93.184.216.34/", func(req *http.Request) (*http.Response, error) {
				deadline, ok := req.Context().Deadline()
				require.True(t, ok)
				assert.LessOrEqual(t, time.Until(deadline), webReaderTextTimeout)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(shell))}, nil
			}, true, func(ctx context.Context, target string) (*RenderedWebpage, error) {
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				assert.LessOrEqual(t, time.Until(deadline), 40*time.Second)
				assert.Equal(t, "https://93.184.216.34/", target)
				return tc.page, tc.err
			})
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				assert.Nil(t, result)
				return
			}
			if tc.name == "empty" {
				require.ErrorIs(t, err, ErrWebpageEmptyDOM)
				return
			}
			require.NoError(t, err)
			assert.True(t, result.Rendered)
			assert.False(t, result.NeedsJS)
			assert.Equal(t, tc.page.Markdown, result.Markdown)
		})
	}
}

func TestReadWebpageRateLimitAndCancellationNeverTriggerSecondRequest(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, 0} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if status == 0 {
				cancel()
			}
			_, err := readWebpageMarkdown(ctx, "https://93.184.216.34/", func(req *http.Request) (*http.Response, error) {
				if status == 0 {
					return nil, req.Context().Err()
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"120"}}, Body: io.NopCloser(strings.NewReader("limited"))}, nil
			}, true, func(context.Context, string) (*RenderedWebpage, error) {
				t.Fatal("rate-limited or canceled read must not start the renderer")
				return nil, nil
			})
			require.Error(t, err)
			if status == 0 {
				assert.ErrorIs(t, err, context.Canceled)
			} else {
				var limited *WebRateLimitError
				assert.True(t, errors.As(err, &limited))
			}
		})
	}
}

func TestExtractWebpageMarkdownKeepsStructureAndEmbeddedJSON(t *testing.T) {
	htmlText := `<!doctype html><html><head><title>Example Article</title>
<meta name="description" content="A short summary">
<script type="application/ld+json">{"@type":"Article","headline":"Structured headline","description":"This is a structured description that is long enough to keep."}</script>
</head><body><h1>Main title</h1><p>First paragraph with <b>bold</b> text.</p>
<ul><li>Item one</li><li>Item two</li></ul></body></html>`
	markdown, title, jsShell := ExtractWebpageMarkdown(htmlText)
	assert.Equal(t, "Example Article", title)
	assert.False(t, jsShell)
	assert.Contains(t, markdown, "# Example Article")
	assert.Contains(t, markdown, "# Main title")
	assert.Contains(t, markdown, "First paragraph with bold text.")
	assert.Contains(t, markdown, "- Item one")
}

func TestExtractWebpageMarkdownFlagsJavaScriptShells(t *testing.T) {
	htmlText := `<html><head><title>App</title></head><body><div id="root"></div><script>boot()</script></body></html>`
	markdown, title, jsShell := ExtractWebpageMarkdown(htmlText)
	assert.Equal(t, "App", title)
	assert.True(t, jsShell)
	assert.Contains(t, markdown, "JavaScript")
}

func TestExtractWebpageMarkdownOmitsScriptsContainingHTMLTemplates(t *testing.T) {
	page := `<h1>Public homepage</h1><p>Visible product description.</p>
<script>const icon = '<svg><path /></svg>'; document.addEventListener('click', privateHandler);</script>
<script>const panel = '<template>Hidden template</template>'; privateExecutable();</script>
<p>Public footer</p>`
	markdown, _, _ := ExtractWebpageMarkdown(page)
	assert.Contains(t, markdown, "Public homepage")
	assert.Contains(t, markdown, "Visible product description.")
	assert.Contains(t, markdown, "Public footer")
	assert.NotContains(t, markdown, "privateHandler")
	assert.NotContains(t, markdown, "privateExecutable")
	assert.NotContains(t, markdown, "Hidden template")
}

func TestEnsureSandboxWebreadHelpersWritesEveryLanguageLibrary(t *testing.T) {
	dir := t.TempDir()
	ensureSandboxWebreadHelpers(dir)
	for _, rel := range []string{
		filepath.Join(".pylibs", "webread.py"),
		filepath.Join(".webtools", "webread.php"),
		filepath.Join(".webtools", "webread.rb"),
		filepath.Join(".webtools", "webread"),
	} {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		require.NoError(t, err, rel)
		assert.NotEmpty(t, data)
	}
	sh, err := os.Stat(filepath.Join(dir, ".webtools", "webread"))
	require.NoError(t, err)
	if os.PathSeparator == '/' {
		assert.NotZero(t, sh.Mode().Perm()&0o111, "shell helper must be executable")
	}
	py, err := os.ReadFile(filepath.Join(dir, ".pylibs", "webread.py"))
	require.NoError(t, err)
	assert.Contains(t, string(py), "WEBREAD_ENDPOINT")
	assert.True(t, strings.Contains(string(py), "def read"))
}
