package controller

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHomeSnapshotExposesReadableTextWithoutExecutingMarkup(t *testing.T) {
	for _, root := range []string{
		`<div id="root">`,
		`<div id="root" translate="no" class="notranslate">`,
		`<div id=root translate=no class=notranslate>`,
		`<div class='notranslate' id='root' translate='no'>`,
	} {
		t.Run(root, func(t *testing.T) {
			page := `<html><body>` + root + `</div><script src="app.js"></script></body></html>`
			result := renderHomeSnapshot(page, `<h1>Public home</h1><p>Readable without JavaScript &amp; iframe execution.</p><script>privateExecutable()</script>`, "https://gateway.example")
			require.Contains(t, result, root+`<noscript><main data-homepage-snapshot><pre style="white-space:pre-wrap;overflow-wrap:anywhere">`)
			assert.Contains(t, result, "Public home")
			assert.Contains(t, result, "Readable without JavaScript &amp; iframe execution.")
			assert.NotContains(t, result, "privateExecutable")
			assert.Contains(t, result, `</pre></main></noscript></div><script src="app.js"></script>`)
			assert.Equal(t, 1, strings.Count(result, root))
		})
	}
}

func TestHomeSnapshotRefusesPrivateAndRecursiveIframeDestinations(t *testing.T) {
	text := readHomeSnapshot(`<h1>Public title</h1><iframe src="http://127.0.0.1/secret"></iframe><iframe src="http://169.254.169.254/latest/meta-data"></iframe><iframe src="https://gateway.example/"></iframe>`, "https://gateway.example", func(*http.Request) (*http.Response, error) {
		t.Fatal("private and recursive destinations must not be fetched")
		return nil, nil
	})
	assert.Contains(t, text, "Public title")
	assert.NotContains(t, text, "secret")
	assert.NotContains(t, text, "meta-data")
}

func TestHomeSnapshotIncludesPublicIframeText(t *testing.T) {
	text := readHomeSnapshot(`<iframe src="https://8.8.8.8/home"></iframe>`, "https://gateway.example", func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://8.8.8.8/home", req.URL.String())
		assert.Equal(t, "1", req.Header.Get("X-New-API-Homepage-Snapshot"))
		_, hasDeadline := req.Context().Deadline()
		require.True(t, hasDeadline)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`<h1>Embedded product</h1><p>Available to plain HTML readers.</p><script>const icon = '<svg><path /></svg>'; secretScript()</script>`))}, nil
	})
	assert.Contains(t, text, "Embedded product")
	assert.Contains(t, text, "Available to plain HTML readers.")
	assert.NotContains(t, text, "secretScript")
}

func TestHomeSnapshotOmitsFailedOrUnreadablePublicPages(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		err    error
	}{
		{name: "fetch error", err: errors.New("upstream unavailable")},
		{name: "HTTP failure", status: http.StatusBadGateway, body: `<h1>Upstream error</h1>`},
		{name: "empty response", status: http.StatusOK},
		{name: "script only", status: http.StatusOK, body: `<script>privateExecutable()</script>`},
		{name: "JavaScript shell", status: http.StatusOK, body: `<div id="root"></div><script src="app.js"></script>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, content := range []string{
				"https://8.8.8.8/home",
				`<iframe src="https://8.8.8.8/home"></iframe>`,
			} {
				text := readHomeSnapshot(content, "https://gateway.example", func(*http.Request) (*http.Response, error) {
					if test.err != nil {
						return nil, test.err
					}
					return &http.Response{StatusCode: test.status, Body: io.NopCloser(strings.NewReader(test.body))}, nil
				})
				assert.Empty(t, text)
			}
		})
	}
}

func TestHomeSnapshotKeepsReadableMetadataAndStructuredText(t *testing.T) {
	for _, test := range []struct {
		name    string
		content string
		want    string
	}{
		{name: "title", content: `<title>Public product</title><div id="root"></div><script>boot()</script>`, want: "# Public product"},
		{name: "description", content: `<meta name="description" content="A public product description."><div id="root"></div><script>boot()</script>`, want: "A public product description."},
		{name: "structured text", content: `<script type="application/ld+json">{"description":"A structured public product description."}</script>`, want: "A structured public product description."},
		{name: "readable text sharing diagnostic prefix", content: `<p>The page contains no readable text. Contact support to restore the article.</p>`, want: "The page contains no readable text. Contact support to restore the article."},
	} {
		t.Run(test.name, func(t *testing.T) {
			text := readHomeSnapshot(test.content, "https://gateway.example", func(*http.Request) (*http.Response, error) {
				t.Fatal("inline content must not fetch a page")
				return nil, nil
			})
			assert.Contains(t, text, test.want)
		})
	}
}

func TestHomeSnapshotRetriesFailuresBeforeRefreshingSuccessfulContent(t *testing.T) {
	for _, test := range []struct {
		name   string
		age    time.Duration
		failed bool
		want   string
	}{
		{name: "recent failure waits", age: time.Second, failed: true, want: "Cached homepage"},
		{name: "failed refresh retries promptly", age: 20 * time.Second, failed: true, want: "Updated homepage"},
		{name: "successful refresh remains cached", age: 20 * time.Second, want: "Cached homepage"},
		{name: "successful refresh expires", age: 11 * time.Minute, want: "Updated homepage"},
	} {
		t.Run(test.name, func(t *testing.T) {
			resetHomeSnapshotCache(t)
			page := `<html><body><div id="root"></div></body></html>`
			content := `<h1>Updated homepage</h1>`
			baseURL := "https://gateway.example"
			entry := &homeSnapshot{text: "Cached homepage", updated: time.Now().Add(-test.age), failed: test.failed}
			homeSnapshots.Lock()
			homeSnapshots.entries[baseURL+"\n"+content] = entry
			homeSnapshots.Unlock()

			renderHomeSnapshot(page, content, baseURL)
			homeSnapshots.Lock()
			done := entry.done
			homeSnapshots.Unlock()
			if done != nil {
				<-done
			}

			result := renderHomeSnapshot(page, content, baseURL)
			assert.Contains(t, result, test.want)
		})
	}
}

func TestHomeSnapshotUnreadableRefreshRetainsLastGoodHomepage(t *testing.T) {
	resetHomeSnapshotCache(t)
	page := `<html><body><div id="root"></div></body></html>`
	content := `<div id="root"></div><script>privateExecutable()</script>`
	baseURL := "https://gateway.example"
	entry := &homeSnapshot{text: "Last readable homepage", updated: time.Now().Add(-11 * time.Minute)}
	homeSnapshots.Lock()
	homeSnapshots.entries[baseURL+"\n"+content] = entry
	homeSnapshots.Unlock()

	result := renderHomeSnapshot(page, content, baseURL)
	assert.Contains(t, result, "Last readable homepage")
	homeSnapshots.Lock()
	done := entry.done
	homeSnapshots.Unlock()
	require.NotNil(t, done)
	<-done

	result = renderHomeSnapshot(page, content, baseURL)
	assert.Contains(t, result, "Last readable homepage")
	assert.NotContains(t, result, "The page contains no readable text.")
	assert.NotContains(t, result, "privateExecutable")
}

func TestHomeSnapshotUnreadableContentLeavesPageUnchanged(t *testing.T) {
	resetHomeSnapshotCache(t)
	page := `<html><body><div id="root"></div></body></html>`
	for _, content := range []string{" ", `<script>privateExecutable()</script>`, `<div id="root"></div><script src="app.js"></script>`} {
		assert.Equal(t, page, renderHomeSnapshot(page, content, "https://gateway.example"))
	}
}

func resetHomeSnapshotCache(t *testing.T) {
	t.Helper()
	homeSnapshots.Lock()
	previous := homeSnapshots.entries
	homeSnapshots.entries = map[string]*homeSnapshot{}
	homeSnapshots.Unlock()
	t.Cleanup(func() {
		homeSnapshots.Lock()
		homeSnapshots.entries = previous
		homeSnapshots.Unlock()
	})
}
