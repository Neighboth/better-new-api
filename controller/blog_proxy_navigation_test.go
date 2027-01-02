package controller

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBlogScriptNavigationRewritesExecutableLocations(t *testing.T) {
	for _, test := range []struct {
		name, source, expected string
		handler                bool
	}{
		{"href", `location.href='/next'`, `window.__blogProxyLocation.href='/next'`, false},
		{"window", `window.location = next()`, `window.__blogProxyLocation.href = next()`, false},
		{"replace", `self.location.replace('/next')`, `window.__blogProxyLocation.replace('/next')`, false},
		{"bracket", `window['location']['href']='/next'`, `window.__blogProxyLocation.href='/next'`, false},
		{"event", `location.assign('/next'); return false`, `window.__blogProxyLocation.assign('/next'); return false`, true},
		{"unicode", `const text='Türkçe'; location.href='/next'`, `const text='Türkçe'; window.__blogProxyLocation.href='/next'`, false},
		{"inert", `const text="location.href='/next'"; /*location.assign('/next')*/ other.location.href='/x'`, `const text="location.href='/next'"; /*location.assign('/next')*/ other.location.href='/x'`, false},
		{"local", `function f(location) { location.href='/x' }`, `function f(location) { location.href='/x' }`, false},
		{"invalid", `location.href=(`, `location.href=(`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.expected, rewriteBlogScriptNavigation(test.source, test.handler))
		})
	}
}

func TestBlogDocumentNavigationPreservesDataAndScopesExternalScripts(t *testing.T) {
	source := []byte(`<html><head><script src="/app.js" integrity="sha384-original"></script><script type="application/ld+json">{"message":"location.href"}</script></head><body><button onclick="location.href='/next'; return false">Go</button><script>location.assign('/next')</script></body></html>`)
	result := string(rewriteBlogDocumentNavigation(source, "https://remote.example/start", "https://site.example/api/blog/proxy?cap=token&url="))
	assert.Contains(t, result, `script=1`)
	assert.Contains(t, result, `crossorigin="anonymous"`)
	assert.NotContains(t, result, `integrity=`)
	assert.Contains(t, result, `window.__blogProxyLocation.href=`)
	assert.Contains(t, result, `window.__blogProxyLocation.assign('/next')`)
	assert.Contains(t, result, `{"message":"location.href"}`)
}
