package controller

import (
	"io"
	"net/http"
	"strings"
	"testing"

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
			require.Contains(t, result, root+`<main data-homepage-snapshot>`)
			assert.Contains(t, result, "Public home")
			assert.Contains(t, result, "Readable without JavaScript &amp; iframe execution.")
			assert.NotContains(t, result, "privateExecutable")
			assert.Contains(t, result, `</main></div><script src="app.js"></script>`)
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
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`<h1>Embedded product</h1><p>Available to plain HTML readers.</p><script>secretScript()</script>`))}, nil
	})
	assert.Contains(t, text, "Embedded product")
	assert.Contains(t, text, "Available to plain HTML readers.")
	assert.NotContains(t, text, "secretScript")
}
