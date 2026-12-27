package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
