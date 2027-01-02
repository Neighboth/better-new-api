package controller

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Opt-in because it requires a built production-component fixture and installed
// Python Playwright/Chromium. The only mocked boundary is public DNS: the logical
// public upstream origin is pinned to our second, certificate-verified TLS server.
func TestBlogProxyBrowserIntegration(t *testing.T) {
	if os.Getenv("BLOG_PROXY_BROWSER_INTEGRATION") != "1" {
		t.Skip("set BLOG_PROXY_BROWSER_INTEGRATION=1 and BLOG_BROWSER_BUNDLE; see tools/blog-proxy-acceptance/README.md")
	}
	bundle, err := os.ReadFile(os.Getenv("BLOG_BROWSER_BUNDLE"))
	require.NoError(t, err)
	f := newBlogProxyFixture(t, nil)
	var mu sync.Mutex
	var calls []*http.Request
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Clone(context.Background()))
		mu.Unlock()
		switch r.URL.Path {
		case "/echo", "/embed-data":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/embed":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<head><title>Embeddable fixture</title></head><div style="width:1400px;height:500px"><p id="embedded">Remote embed loaded</p><a id="navigate" href="/next">Next</a></div><script>fetch('/embed-data').then(r=>r.json()).then(r=>{document.querySelector('#embedded').textContent += r.ok ? ' with proxied fetch' : ' failed'});</script>`))
		case "/next":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<p id="next">Navigation succeeded</p><form action="/submitted" method="post"><input name="message" value="hello"><button id="submit" name="operation" value="send">Send</button></form>`))
		case "/submitted":
			_ = r.ParseForm()
			assert.Equal(t, "POST", r.Method)
			assert.Equal(t, "hello", r.Form.Get("message"))
			assert.Equal(t, "send", r.Form.Get("operation"))
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<p id="submitted">Form succeeded</p><button id="scripted-navigation" onclick="location.href='/scripted'">Continue</button>`))
		case "/scripted":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<p id="scripted">Script navigation succeeded</p><button id="external-navigation">External script</button><script src="/navigation.js"></script>`))
		case "/navigation.js":
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write([]byte(`document.querySelector('#external-navigation').onclick=()=>window.location.replace('/complete')`))
		case "/complete":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<p id="complete">External script navigation succeeded</p>`))
		case "/protected":
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<p>Server-mode content loaded in isolation</p>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	transport := upstream.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	transport.TLSClientConfig.ServerName = "example.com" // httptest certificate SAN
	transport.TLSClientConfig.MinVersion = tls.VersionTLS12
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
	}
	blogProxyHTTPClient = func() *http.Client { return &http.Client{Transport: transport} }
	defer transport.CloseIdleConnections()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Header("X-Frame-Options", "SAMEORIGIN")
		c.Header("X-Content-Type-Options", "nosniff")
	})
	router.OPTIONS("/api/blog/proxy", BlogProxyOptions)
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "DELETE", "PATCH"} {
		router.Handle(method, "/api/blog/proxy", BlogProxy)
	}
	router.GET("/fixture/post", func(c *gin.Context) { c.JSON(200, gin.H{"id": f.post.Id, "content": f.post.Content}) })
	router.GET("/fixture.js", func(c *gin.Context) { c.Data(200, "text/javascript", bundle) })
	router.GET("/", func(c *gin.Context) {
		c.Data(200, "text/html", []byte(`<!doctype html><meta charset="utf-8"><style>body{font:16px system-ui;max-width:900px;margin:32px auto}iframe{width:100%;height:430px;border:1px solid #aaa}button{padding:8px}</style><div id="root"></div><script type="module" src="/fixture.js"></script>`))
	})
	site := httptest.NewTLSServer(router)
	defer site.Close()
	f.post.Content = "```interactive-html " + blogFixtureOrigin + " server methods=GET,POST\n" + strings.ReplaceAll(`<button id="request">Run request</button><p id="result">Waiting</p><p id="isolation"></p><iframe title="Remote fixture" src="https://frames.example/embed"></iframe><iframe title="Policy fixture" src="https://frames.example/protected"></iframe><script>
let isolated=true;try{void parent.document.body;isolated=false}catch{};try{void document.cookie;isolated=false}catch{};document.querySelector('#isolation').textContent=isolated?'Opaque origin isolated':'ISOLATION FAILED';
document.querySelector('#request').onclick=async()=>{try{const r=await fetch(new Request('https://upstream.example/echo',{method:'POST',credentials:'include',headers:{'Content-Type':'application/json','Authorization':'Bearer synthetic-reader-key'},body:'{"hello":"world"}'}));const data=await r.json();document.querySelector('#result').textContent=r.status===200&&data.ok?'Server POST succeeded':'REQUEST FAILED'}catch(e){document.querySelector('#result').textContent=String(e)}};
</script>`, "\r", "") + "\n```"
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	python := os.Getenv("BLOG_BROWSER_PYTHON")
	if python == "" {
		python = "python"
	}
	cmd := exec.CommandContext(ctx, python, "-X", "utf8", "../tools/blog-proxy-acceptance/verify.py", site.URL, os.Getenv("BLOG_BROWSER_SCREENSHOT"))
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	t.Log(string(output))
	mu.Lock()
	defer mu.Unlock()
	paths := make(map[string]bool)
	for _, call := range calls {
		paths[call.URL.Path] = true
		for _, name := range []string{"Cookie", "Origin", "Referer", "New-Api-User", "X-Blog-Reader"} {
			assert.Empty(t, call.Header.Get(name), "%s on %s", name, call.URL.Path)
		}
		if call.URL.Path == "/echo" {
			assert.Equal(t, "Bearer synthetic-reader-key", call.Header.Get("Authorization"))
		}
	}
	assert.Equal(t, map[string]bool{"/echo": true, "/embed": true, "/embed-data": true, "/protected": true, "/next": true, "/submitted": true, "/scripted": true, "/navigation.js": true, "/complete": true}, paths)
	if screenshot := os.Getenv("BLOG_BROWSER_SCREENSHOT"); screenshot != "" {
		info, err := os.Stat(filepath.Clean(screenshot))
		require.NoError(t, err)
		assert.Positive(t, info.Size())
	}
}
