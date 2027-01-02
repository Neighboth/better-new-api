package controller

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const blogFixtureHTML = `<p>Example</p>`
const blogFixtureOrigin = "https://upstream.example"

func TestBlogDocumentsPreserveBrowserIdentityAndNavigationHeaders(t *testing.T) {
	var sent http.Header
	f := newBlogProxyFixture(t, func(req *http.Request) (*http.Response, error) {
		sent = req.Header.Clone()
		return blogFixtureResponse(200, "text/html", "<html><body>Browser document</body></html>"), nil
	})
	response := f.proxy(http.MethodGet, "/", "", true, map[string]string{
		"Sec-CH-UA": `"Chromium";v="143"`, "Accept-Language": "tr-TR,tr;q=0.9",
	})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, "BlogFixtureBrowser", sent.Get("User-Agent"))
	assert.Equal(t, `"Chromium";v="143"`, sent.Get("Sec-CH-UA"))
	assert.Equal(t, "tr-TR,tr;q=0.9", sent.Get("Accept-Language"))
	assert.Equal(t, "iframe", sent.Get("Sec-Fetch-Dest"))
	assert.Equal(t, "navigate", sent.Get("Sec-Fetch-Mode"))
	assert.Empty(t, sent.Get("Cookie"))
}

func TestBlogProxyDraftPreviewGrantRemainsReaderAndOriginBound(t *testing.T) {
	f := newBlogProxyFixture(t, func(*http.Request) (*http.Response, error) {
		return blogFixtureResponse(200, "application/json", `{"id":1}`), nil
	})
	f.post.Published = false
	payload, err := common.Marshal(gin.H{"post_id": 0, "source": f.post.Content, "html": blogFixtureHTML, "origin": blogFixtureOrigin})
	require.NoError(t, err)
	issue := func(handler gin.HandlerFunc) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/blog/manage/preview-grant", strings.NewReader(string(payload)))
		c.Request.RemoteAddr = "192.0.2.44:1234"
		c.Request.Header.Set("User-Agent", "BlogFixtureBrowser")
		c.Request.Header.Set("Origin", "http://example.com")
		c.Request.Header.Set("X-Blog-Reader", "1")
		c.Request.Header.Set("Content-Type", "application/json")
		handler(c)
		return w
	}
	assert.Equal(t, http.StatusBadRequest, issue(BlogProxyGrant).Code, "public route cannot accept a supplied draft")
	response := issue(BlogProxyPreviewGrant)
	require.Equal(t, 200, response.Code, response.Body.String())
	var body struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
	f.token = body.Data.Token
	assert.Equal(t, 200, f.proxy(http.MethodGet, "/posts/1", "", false, nil).Code)
	assert.Equal(t, 403, f.proxy(http.MethodGet, "/posts/1", "", false, map[string]string{"User-Agent": "Another reader"}).Code)
	assert.Equal(t, 403, f.call(http.MethodGet, url.Values{"cap": {f.token}, "url": {"https://another.example/"}}, "", nil).Code)
}

type blogFixtureTransport func(*http.Request) (*http.Response, error)

func (f blogFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type blogProxyFixture struct {
	t     *testing.T
	post  *model.BlogPost
	token string
}

func newBlogProxyFixture(t *testing.T, upstream func(*http.Request) (*http.Response, error)) *blogProxyFixture {
	t.Helper()
	previousLoader, previousClient := blogProxyLoadPost, blogProxyHTTPClient
	previousOptions := common.OptionMap
	options := make(map[string]string, len(previousOptions)+1)
	for key, value := range previousOptions {
		options[key] = value
	}
	common.OptionMap = options
	settings := system_setting.GetFetchSetting()
	previousSettings := *settings
	t.Cleanup(func() {
		blogProxyLoadPost, blogProxyHTTPClient = previousLoader, previousClient
		common.OptionMap = previousOptions
		*settings = previousSettings
		blogProxyGrants.Lock()
		clear(blogProxyGrants.items)
		blogProxyGrants.Unlock()
	})
	common.OptionMap["BlogEnabled"] = "true"
	settings.EnableSSRFProtection = false // Blog must still reject private IPs.
	f := &blogProxyFixture{t: t, post: &model.BlogPost{Id: 21, Published: true, Content: "```interactive-html https://upstream.example server\n" + blogFixtureHTML + "\n```"}}
	blogProxyLoadPost = func(id int64) (*model.BlogPost, error) {
		if id != 21 {
			return nil, errors.New("not found")
		}
		return f.post, nil
	}
	blogProxyHTTPClient = func() *http.Client { return &http.Client{Transport: blogFixtureTransport(upstream)} }
	request, err := common.Marshal(gin.H{"post_id": 21, "locale": "en", "html": blogFixtureHTML, "origin": blogFixtureOrigin})
	require.NoError(t, err)
	response := f.call(http.MethodPost, url.Values{"grant": {"1"}}, string(request), map[string]string{"Origin": "http://example.com", "Content-Type": "application/json", "X-Blog-Reader": "1"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
	f.token = body.Data.Token
	require.Len(t, f.token, 43)
	return f
}

func (f *blogProxyFixture) call(method string, query url.Values, body string, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, "/api/blog/proxy?"+query.Encode(), strings.NewReader(body))
	c.Request.RemoteAddr = "192.0.2.44:1234"
	c.Request.Header.Set("User-Agent", "BlogFixtureBrowser")
	if query.Get("grant") != "1" {
		c.Request.Header.Set("Origin", "null")
	}
	for name, value := range headers {
		c.Request.Header.Set(name, value)
	}
	c.Header("X-Frame-Options", "SAMEORIGIN") // Actual router default.
	if method == http.MethodOptions {
		BlogProxyOptions(c)
	} else {
		BlogProxy(c)
	}
	return w
}

func (f *blogProxyFixture) proxy(method, path, body string, render bool, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	q := url.Values{"cap": {f.token}, "url": {blogFixtureOrigin + path}}
	if render {
		q.Set("render", "1")
	}
	return f.call(method, q, body, headers)
}

func blogFixtureResponse(status int, contentType, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestBlogProxyRejectsRequestsWithoutPublishedReaderGrant(t *testing.T) {
	called := false
	f := newBlogProxyFixture(t, func(*http.Request) (*http.Response, error) {
		called = true
		return blogFixtureResponse(200, "text/plain", "unsafe"), nil
	})
	r := f.call(http.MethodGet, url.Values{"url": {blogFixtureOrigin}}, "", nil)
	assert.Equal(t, http.StatusForbidden, r.Code)
	assert.False(t, called)
	assert.Empty(t, r.Header().Get("Access-Control-Allow-Origin"))
}

func TestBlogProxyGrantRejectsCSRFAndUnpublishedOrInventedBlocks(t *testing.T) {
	f := newBlogProxyFixture(t, nil)
	for _, tc := range []struct {
		name, origin, html string
		published          bool
	}{
		{"foreign origin", "https://foreign.example", blogFixtureHTML, true},
		{"invented block", "http://example.com", "arbitrary target", true},
		{"draft", "http://example.com", blogFixtureHTML, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.post.Published = tc.published
			request, err := common.Marshal(gin.H{"post_id": 21, "origin": blogFixtureOrigin, "html": tc.html})
			require.NoError(t, err)
			r := f.call(http.MethodPost, url.Values{"grant": {"1"}}, string(request), map[string]string{"Origin": tc.origin, "X-Blog-Reader": "1", "Content-Type": "application/json"})
			assert.Equal(t, http.StatusForbidden, r.Code)
		})
	}
}

func TestBlogProxyFrameOriginsAllowReadsAndExplicitDocumentForms(t *testing.T) {
	called := 0
	f := newBlogProxyFixture(t, func(*http.Request) (*http.Response, error) {
		called++
		return blogFixtureResponse(200, "text/html", "frame"), nil
	})
	source := `<iframe src="https://frames.example/embed"></iframe><iframe src="http://plain.example/"></iframe><iframe src="https://user:pass@secret.example/"></iframe>`
	f.post.Content = "```interactive-html " + blogFixtureOrigin + " server methods=GET,POST\n" + source + "\n```"
	request, err := common.Marshal(gin.H{"post_id": 21, "locale": "en", "html": source, "origin": blogFixtureOrigin})
	require.NoError(t, err)
	r := f.call(http.MethodPost, url.Values{"grant": {"1"}}, string(request), map[string]string{"Origin": "http://example.com", "X-Blog-Reader": "1", "Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	var response struct {
		Data struct {
			Token        string   `json:"token"`
			FrameOrigins []string `json:"frame_origins"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(r.Body.Bytes(), &response))
	f.token = response.Data.Token
	assert.ElementsMatch(t, []string{blogFixtureOrigin, "https://frames.example"}, response.Data.FrameOrigins)
	for _, tc := range []struct {
		method, target string
		status         int
	}{
		{"GET", "https://frames.example/embed", 200},
		{"GET", "https://frames.example/data", 200},
		{"POST", "https://frames.example/data", 403},
		{"GET", "https://unlisted.example/embed", 403},
		{"GET", "http://plain.example/", 403},
		{"GET", "https://secret.example/", 403},
	} {
		r := f.call(tc.method, url.Values{"cap": {f.token}, "url": {tc.target}}, "", nil)
		assert.Equal(t, tc.status, r.Code, "%s %s: %s", tc.method, tc.target, r.Body.String())
	}
	assert.Equal(t, 2, called)
	assert.Equal(t, 200, f.call("POST", url.Values{"cap": {f.token}, "url": {"https://frames.example/submit"}, "render": {"1"}}, "message=hello", nil).Code)
	blogProxyGrants.Lock()
	for _, grant := range blogProxyGrants.items {
		grant.Methods = []string{"GET"}
	}
	blogProxyGrants.Unlock()
	assert.Equal(t, 403, f.call("POST", url.Values{"cap": {f.token}, "url": {"https://frames.example/submit"}, "render": {"1"}}, "message=hello", nil).Code,
		"document forms require the published POST permission")
	blogProxyGrants.Lock()
	for _, grant := range blogProxyGrants.items {
		grant.Methods = []string{"POST"}
	}
	blogProxyGrants.Unlock()
	assert.Equal(t, 200, f.call("GET", url.Values{"cap": {f.token}, "url": {"https://frames.example/embed"}}, "", nil).Code,
		"read-only frames remain available when the API permits only POST")
	assert.Equal(t, 403, f.proxy("GET", "/api", "", false, nil).Code, "the API method restriction remains enforced")
}

func TestBlogProxyGrantBindsTargetMethodReaderExpiryAndPublishedRevision(t *testing.T) {
	called := false
	f := newBlogProxyFixture(t, func(*http.Request) (*http.Response, error) {
		called = true
		return blogFixtureResponse(200, "text/plain", "ok"), nil
	})
	for _, tc := range []struct {
		name, method, target string
		headers              map[string]string
	}{
		{"other origin", "GET", "https://other.example/", nil},
		{"method", "DELETE", blogFixtureOrigin, nil},
		{"reader", "GET", blogFixtureOrigin, map[string]string{"User-Agent": "StolenGrantBrowser"}},
		{"origin", "POST", blogFixtureOrigin, map[string]string{"Origin": "https://evil.example"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := f.call(tc.method, url.Values{"cap": {f.token}, "url": {tc.target}}, "", tc.headers)
			assert.Equal(t, http.StatusForbidden, r.Code)
		})
	}
	f.post.Content += "\nchanged"
	assert.Equal(t, 403, f.proxy("GET", "/", "", false, nil).Code)
	f.post.Content = strings.TrimSuffix(f.post.Content, "\nchanged")
	blogProxyGrants.Lock()
	for _, grant := range blogProxyGrants.items {
		grant.Expires = time.Now().Add(-time.Second)
	}
	blogProxyGrants.Unlock()
	assert.Equal(t, 403, f.proxy("GET", "/", "", false, nil).Code)
	assert.False(t, called)
}

func TestBlogProxyPreflightRequiresGrantAndAllowsOnlyItsMethods(t *testing.T) {
	f := newBlogProxyFixture(t, nil)
	headers := map[string]string{"Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "Authorization, Content-Type"}
	r := f.call("OPTIONS", url.Values{"url": {blogFixtureOrigin}, "cap": {f.token}}, "", headers)
	require.Equal(t, 204, r.Code, r.Body.String())
	assert.Equal(t, "null", r.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "Authorization, Content-Type", r.Header().Get("Access-Control-Allow-Headers"))
	headers["Access-Control-Request-Method"] = "DELETE"
	assert.Equal(t, 403, f.call("OPTIONS", url.Values{"url": {blogFixtureOrigin}, "cap": {f.token}}, "", headers).Code)
	assert.Equal(t, 403, f.call("OPTIONS", nil, "", headers).Code)
}

func TestBlogProxyForwardsExplicitHeadersWithoutSiteCredentials(t *testing.T) {
	f := newBlogProxyFixture(t, func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "Bearer reader-entered", req.Header.Get("Authorization"))
		assert.Equal(t, "My App", req.Header.Get("X-Client-Name"))
		for _, name := range []string{"Cookie", "Origin", "Referer", "New-Api-User", "Sec-Fetch-Site", "X-Blog-Reader", "X-Forwarded-For"} {
			assert.Empty(t, req.Header.Get(name), name)
		}
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		assert.Equal(t, `{"hello":"world"}`, string(body))
		return blogFixtureResponse(201, "application/json", `{"ok":true}`), nil
	})
	r := f.proxy("POST", "/echo", `{"hello":"world"}`, false, map[string]string{"Authorization": "Bearer reader-entered", "Content-Type": "application/json", "Cookie": "session=secret", "Referer": "http://example.com/blog/21", "X-Client-Name": "My App", "Sec-Fetch-Site": "cross-site", "New-Api-User": "99", "X-Blog-Reader": "1"})
	require.Equal(t, 201, r.Code, r.Body.String())
	assert.Equal(t, "null", r.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "application/json; charset=utf-8", r.Header().Get("Content-Type"))
	assert.Equal(t, "no-store", r.Header().Get("Cache-Control"))
}

func TestBlogProxyRejectsPrivateTargetsEvenWhenGeneralFetchProtectionIsDisabled(t *testing.T) {
	for _, target := range []string{"http://127.0.0.1/status", "http://169.254.169.254/latest/meta-data", "file:///etc/passwd", "https://user:pass@upstream.example/", "https://upstream.example:22/"} {
		_, err := validateBlogProxyTarget(target)
		assert.Error(t, err, target)
	}
}

func TestBlogProxyDocumentRemovesOnlyOurOwnFrameHeaderAndKeepsOpaqueSandbox(t *testing.T) {
	f := newBlogProxyFixture(t, func(*http.Request) (*http.Response, error) {
		return blogFixtureResponse(200, "text/html", `<head><title>Embed</title></head><p>ok</p>`), nil
	})
	r := f.proxy("GET", "/embed", "", true, nil)
	require.Equal(t, 200, r.Code, r.Body.String())
	assert.Empty(t, r.Header().Get("X-Frame-Options"))
	assert.Contains(t, r.Header().Get("Content-Security-Policy"), "sandbox allow-scripts allow-forms;")
	assert.NotContains(t, r.Header().Get("Content-Security-Policy"), "allow-same-origin")
	assert.Contains(t, r.Header().Get("Content-Security-Policy"), "connect-src http://example.com/api/blog/proxy; frame-src http://example.com/api/blog/proxy;")
	assert.Contains(t, r.Body.String(), `<base href="https://upstream.example/embed">`)
	assert.Contains(t, r.Body.String(), "cap="+f.token)
	assert.Contains(t, r.Body.String(), "credentials: 'omit'")
	plain := f.proxy("GET", "/embed", "", false, nil)
	assert.Equal(t, "text/plain; charset=utf-8", plain.Header().Get("Content-Type"))
}

func TestBlogProxyServerDocumentUsesIsolatedFramingPolicy(t *testing.T) {
	for _, header := range []string{"X-Frame-Options", "Content-Security-Policy"} {
		t.Run(header, func(t *testing.T) {
			f := newBlogProxyFixture(t, func(*http.Request) (*http.Response, error) {
				r := blogFixtureResponse(200, "text/html", `<script>protected page</script>`)
				value := "DENY"
				if header == "Content-Security-Policy" {
					value = "frame-ancestors 'self'; script-src 'none'"
				}
				r.Header.Set(header, value)
				return r, nil
			})
			r := f.proxy("GET", "/protected", "", true, nil)
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Empty(t, r.Header().Get("X-Frame-Options"))
			assert.Contains(t, r.Header().Get("Content-Security-Policy"), "sandbox allow-scripts")
			assert.NotContains(t, r.Header().Get("Content-Security-Policy"), "allow-same-origin")
			assert.Contains(t, r.Body.String(), "protected page")
		})
	}
}

func TestBlogProxyRejectsRedirectAndOversizedBodyAndMarksTruncatedResponse(t *testing.T) {
	f := newBlogProxyFixture(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/redirect" {
			r := blogFixtureResponse(302, "text/html", "redirect")
			r.Header.Set("Location", "https://other.example/private")
			return r, nil
		}
		return blogFixtureResponse(200, "text/html", strings.Repeat("a", blogProxyMaxResponseBytes+1)), nil
	})
	r := f.proxy("GET", "/redirect", "", true, nil)
	assert.Equal(t, 502, r.Code)
	assert.Empty(t, r.Header().Get("Location"))
	assert.Equal(t, 413, f.proxy("POST", "/echo", strings.Repeat("a", blogProxyMaxBodyBytes+1), false, nil).Code)
	r = f.proxy("GET", "/large", "", false, nil)
	require.Equal(t, 200, r.Code)
	assert.Equal(t, "1", r.Header().Get("X-Blog-Proxy-Truncated"))
	assert.Len(t, r.Body.Bytes(), blogProxyMaxResponseBytes)
}

func TestBlogPublishedServerBlocksDoesNotAuthorizeURLsInProseOrOrdinaryCode(t *testing.T) {
	source := "https://upstream.example server\n```text\n```interactive-html https://evil.example server\nnot a block\n```\n"
	assert.Empty(t, blogPublishedServerBlocks(source))
	blocks := blogPublishedServerBlocks("<interactive-html src=\"https://upstream.example\" mode=\"server\" methods=\"GET,POST\">\n<p>ok</p>\n</interactive-html>")
	require.Len(t, blocks, 1)
	assert.Equal(t, []string{"GET", "POST"}, blocks[0].Methods)
}

func TestBlogPublishedServerBlocksMatchesPublishedFrontendSyntax(t *testing.T) {
	for _, source := range []string{
		"```text\nordinary code\n```\n\n```interactive-html https://upstream.example server\n<p>ok</p>\n```",
		"~~~INTERACTIVE-HTML https://upstream.example server\n<p>ok</p>\n~~~",
		"<interactive-html server src=\"https://upstream.example\" methods=\"GET,POST\">\n<p>ok</p>\n</interactive-html>",
		"<<<interactive-html https://upstream.example server\n<p>ok</p>\nEOF;",
		"<<<EOF interactive-html https://upstream.example server\n<p>ok</p>\nEOF",
		"<<<EOF\n```interactive-html https://upstream.example server\n<p>ok</p>\n```\nEOF;",
	} {
		t.Run(source, func(t *testing.T) {
			blocks := blogPublishedServerBlocks(source)
			require.Len(t, blocks, 1)
			assert.Equal(t, "<p>ok</p>", blocks[0].HTML)
			assert.Equal(t, blogFixtureOrigin, blocks[0].Origin)
		})
	}
}
