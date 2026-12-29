/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

package controller

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runBlogProxy(method, rawURL string, body string, headers map[string]string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(method, "/api/blog/proxy?url="+url.QueryEscape(rawURL), strings.NewReader(body))
	for name, value := range headers {
		ctx.Request.Header.Set(name, value)
	}
	BlogProxy(ctx)
	return recorder
}

func runBlogProxyWithQuery(path, method string, query url.Values, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(method, path+"?"+query.Encode(), strings.NewReader(body))
	BlogProxy(ctx)
	return recorder
}

func TestBlogProxyAnswersCorsPreflight(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodOptions, "/api/blog/proxy", nil)
	BlogProxyOptions(ctx)
	assert.Equal(t, http.StatusNoContent, recorder.Code)
	assert.Equal(t, "*", recorder.Header().Get("Access-Control-Allow-Origin"))
	assert.Contains(t, recorder.Header().Get("Access-Control-Allow-Methods"), "POST")
}

func TestBlogProxyPreflightEchoesRequestedHeaders(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodOptions, "/api/blog/proxy", nil)
	ctx.Request.Header.Set("Access-Control-Request-Method", "POST")
	ctx.Request.Header.Set("Access-Control-Request-Headers", "Authorization, X-API-Key, Content-Type")
	BlogProxyOptions(ctx)
	require.Equal(t, http.StatusNoContent, recorder.Code)
	assert.Equal(t, "*", recorder.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "Authorization, X-API-Key, Content-Type", recorder.Header().Get("Access-Control-Allow-Headers"))
	assert.Contains(t, recorder.Header().Get("Access-Control-Allow-Methods"), "POST")
	assert.Contains(t, recorder.Header().Get("Vary"), "Access-Control-Request-Headers")

	invalid := httptest.NewRecorder()
	invalidCtx, _ := gin.CreateTestContext(invalid)
	invalidCtx.Request = httptest.NewRequest(http.MethodOptions, "/api/blog/proxy", nil)
	invalidCtx.Request.Header.Set("Access-Control-Request-Headers", "Authorization, bad header")
	BlogProxyOptions(invalidCtx)
	require.Equal(t, http.StatusNoContent, invalid.Code)
	assert.Contains(t, invalid.Header().Get("Access-Control-Allow-Headers"), "Authorization")
	assert.NotContains(t, invalid.Header().Get("Access-Control-Allow-Headers"), "bad header")
}

func TestBlogProxyRejectsPrivateTargetsAndUnsafeRequests(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = true
	service.InitHttpClient()

	for _, target := range []string{
		"http://127.0.0.1/status",
		"http://169.254.169.254/latest/meta-data",
		"file:///etc/passwd",
		"https://user:pass@example.com/",
	} {
		recorder := runBlogProxy(http.MethodGet, target, "", nil)
		assert.Equal(t, http.StatusBadRequest, recorder.Code, target)
		assert.NotContains(t, recorder.Body.String(), "passwd")
	}

	empty := runBlogProxy(http.MethodGet, "", "", nil)
	assert.Equal(t, http.StatusBadRequest, empty.Code)
	assert.Contains(t, empty.Body.String(), "url is required")

	recorder := runBlogProxy(http.MethodPost, "https://example.com/echo", strings.Repeat("x", blogProxyMaxBodyBytes+1), nil)
	assert.Equal(t, http.StatusRequestEntityTooLarge, recorder.Code)
}

func TestBlogProxyForwardsRequestAndStripsSiteHeaders(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = false
	service.InitHttpClient()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/limited" {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slow down"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer author-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Client-Name") != "My App" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("Referer") != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		body := make([]byte, 64)
		n, _ := r.Body.Read(body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"method":"` + r.Method + `","body":` + string(body[:n]) + `}`))
	}))
	defer upstream.Close()

	recorder := runBlogProxy(http.MethodPost, upstream.URL+"/echo", `{"hello":"world"}`, map[string]string{
		"Authorization": "Bearer author-key",
		"X-Client-Name": "My App",
		"Content-Type":  "application/json",
		"Cookie":        "session=site-cookie",
		"Origin":        "https://site.example",
		"Referer":       "https://site.example/blog/1",
	})
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	assert.Equal(t, "application/json; charset=utf-8", recorder.Header().Get("Content-Type"))
	assert.Equal(t, "*", recorder.Header().Get("Access-Control-Allow-Origin"))
	assert.Contains(t, recorder.Body.String(), `"method":"POST"`)
	assert.Contains(t, recorder.Body.String(), `"hello":"world"`)
	assert.NotContains(t, recorder.Body.String(), "session=site-cookie")

	limited := runBlogProxy(http.MethodGet, upstream.URL+"/limited", "", nil)
	require.Equal(t, http.StatusTooManyRequests, limited.Code)
	assert.Equal(t, "7", limited.Header().Get("Retry-After"))
	assert.Contains(t, limited.Body.String(), "slow down")
}

func TestBlogProxyDowngradesActiveContentAndSandboxesRenderedHtml(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = false
	service.InitHttpClient()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!doctype html><html><head><title>Hi</title></head><body><script>alert(1)</script></body></html>"))
		case "/script.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = w.Write([]byte("alert(1)"))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer upstream.Close()

	plain := runBlogProxy(http.MethodGet, upstream.URL+"/page", "", nil)
	require.Equal(t, http.StatusOK, plain.Code)
	assert.Equal(t, "text/plain; charset=utf-8", plain.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", plain.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, plain.Body.String(), "<script>alert(1)</script>")

	render := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(render)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/blog/proxy?render=1&url="+url.QueryEscape(upstream.URL+"/page"), nil)
	BlogProxy(ctx)
	require.Equal(t, http.StatusOK, render.Code)
	assert.Equal(t, "text/html; charset=utf-8", render.Header().Get("Content-Type"))
	assert.Contains(t, render.Header().Get("Content-Security-Policy"), "sandbox allow-scripts allow-forms")
	assert.Contains(t, render.Body.String(), `<base href="`+upstream.URL+`/page">`)

	jsonResp := runBlogProxy(http.MethodGet, upstream.URL+"/data.json", "", nil)
	assert.Equal(t, "application/json; charset=utf-8", jsonResp.Header().Get("Content-Type"))

	script := runBlogProxy(http.MethodGet, upstream.URL+"/script.js", "", nil)
	assert.Equal(t, "text/plain; charset=utf-8", script.Header().Get("Content-Type"))
}

func TestBlogProxyRenderRemovesInheritedFrameHeadersAndRoutesRequests(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = false
	service.InitHttpClient()

	var seenUserAgent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenUserAgent = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><html><head><title>Embed</title></head><body>ok</body></html>"))
	}))
	defer upstream.Close()

	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Header("X-Frame-Options", "SAMEORIGIN")
		c.Next()
	})
	engine.GET("/api/blog/proxy", BlogProxy)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/blog/proxy?render=1&url="+url.QueryEscape(upstream.URL+"/embed"), nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Empty(t, recorder.Header().Get("X-Frame-Options"))
	csp := recorder.Header().Get("Content-Security-Policy")
	assert.Contains(t, csp, "sandbox allow-scripts allow-forms")
	assert.Contains(t, csp, "connect-src http://example.com")
	// The rendered page is embedded inside the blog page's sandboxed srcdoc
	// iframe (opaque about:srcdoc ancestor). frame-ancestors cannot match that
	// ancestor, so the directive must not be present or the browser blocks it.
	assert.NotContains(t, csp, "frame-ancestors")
	assert.Equal(t, "public, max-age=60", recorder.Header().Get("Cache-Control"))
	assert.Contains(t, seenUserAgent, "Chrome/")
	assert.Contains(t, recorder.Body.String(), `<base href="`+upstream.URL+`/embed">`)
	assert.Contains(t, recorder.Body.String(), "XMLHttpRequest.prototype.open")
	assert.Contains(t, recorder.Body.String(), "credentials='omit'")
}

func TestBlogProxyRenderUsesFinalRedirectURLForBaseAndBootstrap(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = false
	service.InitHttpClient()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><html><head><title>Final</title></head><body>ok</body></html>"))
	}))
	defer upstream.Close()

	recorder := runBlogProxyWithQuery("/api/blog/proxy", http.MethodGet, url.Values{
		"url":    {upstream.URL + "/start"},
		"render": {"1"},
	}, "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Empty(t, recorder.Header().Get("X-Frame-Options"))
	csp := recorder.Header().Get("Content-Security-Policy")
	assert.NotContains(t, csp, "frame-ancestors")
	assert.Contains(t, csp, "base-uri "+upstream.URL)
	finalURL := upstream.URL + "/final"
	assert.Contains(t, recorder.Body.String(), `<base href="`+finalURL+`">`)
	assert.Contains(t, recorder.Body.String(), `var ALLOWED="`+upstream.URL+`"`)
}

func TestBlogProxyCapsResponseSizeAndMarksTruncation(t *testing.T) {
	setting := system_setting.GetFetchSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.EnableSSRFProtection = false
	service.InitHttpClient()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(strings.Repeat("a", blogProxyMaxResponseBytes+50)))
	}))
	defer upstream.Close()

	recorder := runBlogProxy(http.MethodGet, upstream.URL+"/page", "", nil)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "1", recorder.Header().Get("X-Blog-Proxy-Truncated"))
	assert.Len(t, recorder.Body.Bytes(), blogProxyMaxResponseBytes)
}
