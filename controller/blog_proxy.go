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
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
)

const (
	blogProxyMaxBodyBytes     = 256 << 10
	blogProxyMaxResponseBytes = 1 << 20
	blogProxyRenderMaxBytes   = 2 << 20
	blogProxyTimeout          = 25 * time.Second
	blogProxyRenderTimeout    = 30 * time.Second
	blogProxyBrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
	blogProxyMaxHeaderCount   = 32
	blogProxyMaxHeaderName    = 64
	blogProxyMaxHeaderValue   = 2048
	blogProxyMaxHeaderBytes   = 16 << 10
)

var blogProxyForbiddenHeaders = map[string]struct{}{
	"accept-encoding":     {},
	"connection":          {},
	"content-length":      {},
	"cookie":              {},
	"forwarded":           {},
	"host":                {},
	"keep-alive":          {},
	"origin":              {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"proxy-connection":    {},
	"referer":             {},
	"te":                  {},
	"trailer":             {},
	"transfer-encoding":   {},
	"upgrade":             {},
	"via":                 {},
	"x-forwarded-for":     {},
	"x-forwarded-host":    {},
	"x-forwarded-proto":   {},
	"x-real-ip":           {},
}

var blogProxyAllowedMethods = map[string]struct{}{
	http.MethodDelete: {},
	http.MethodGet:    {},
	http.MethodHead:   {},
	http.MethodPatch:  {},
	http.MethodPost:   {},
	http.MethodPut:    {},
}

func writeBlogProxyError(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"success": false, "message": message})
}

var blogProxyHeadOpen = regexp.MustCompile(`(?i)<head\b[^>]*>`)

// blogProxyPassiveContentType returns the upstream Content-Type only when it
// cannot execute as an active document on this site's origin. HTML, XML, SVG
// and script responses are downgraded to text/plain so a reader navigating
// straight to the proxy URL can never run third-party markup at our origin.
func blogProxyPassiveContentType(upstream string) string {
	mediaType, _, err := mime.ParseMediaType(upstream)
	if err != nil {
		return "text/plain; charset=utf-8"
	}
	mediaType = strings.ToLower(mediaType)
	if mediaType == "application/json" || strings.HasSuffix(mediaType, "+json") {
		return "application/json; charset=utf-8"
	}
	if mediaType == "text/plain" || mediaType == "text/csv" || mediaType == "text/markdown" {
		return mediaType + "; charset=utf-8"
	}
	if strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/") {
		return mediaType
	}
	if strings.HasPrefix(mediaType, "image/") && mediaType != "image/svg+xml" {
		return mediaType
	}
	return "text/plain; charset=utf-8"
}

func blogProxyIsHTML(upstream string) bool {
	mediaType, _, err := mime.ParseMediaType(upstream)
	if err != nil {
		return false
	}
	mediaType = strings.ToLower(mediaType)
	return mediaType == "text/html" || mediaType == "application/xhtml+xml"
}

// injectBlogProxyBase makes relative links and sub-resources inside a proxied
// HTML page resolve against the original remote page.
func injectBlogProxyBase(payload []byte, target string) []byte {
	base := []byte(`<base href="` + html.EscapeString(target) + `">`)
	if loc := blogProxyHeadOpen.FindIndex(payload); loc != nil {
		out := make([]byte, 0, len(payload)+len(base))
		out = append(out, payload[:loc[1]]...)
		out = append(out, base...)
		out = append(out, payload[loc[1]:]...)
		return out
	}
	out := make([]byte, 0, len(payload)+len(base))
	out = append(out, base...)
	return append(out, payload...)
}

// Proxied documents execute only inside an opaque-origin sandbox. Upstream
// framing headers do not apply to this isolated copy. Assets remain target-only.
const blogProxyRenderCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' %s; style-src 'unsafe-inline' %s; img-src data: blob: %s; media-src data: blob: %s; font-src data: %s; connect-src %s; frame-src %s; worker-src 'none'; object-src 'none'; form-action 'none'; base-uri %s"

var blogProxyPooledClient = service.NewPublicWebpageHTTPClient()

var blogProxyHTTPClient = func() *http.Client {
	client := *blogProxyPooledClient
	return &client
}

var blogProxySafeOriginRe = regexp.MustCompile(`^[a-zA-Z0-9.-]+(:[0-9]{1,5})?$`)

func blogProxySiteOrigin(c *gin.Context) string {
	// Prefer the configured public origin when the reverse proxy uses an internal Host.
	if u, err := url.Parse(system_setting.ServerAddress); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Path == "" || u.Path == "/") {
		return "https://" + u.Host
	}
	host := strings.TrimSpace(c.Request.Host)
	if !blogProxySafeOriginRe.MatchString(host) {
		return ""
	}
	scheme := "https"
	if c.Request.TLS == nil && !strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	return scheme + "://" + host
}

// injectBlogProxyBootstrap rewrites same-origin fetches, XHR and nested frames
// inside an isolated document to this site's scoped proxy.
func injectBlogProxyBootstrap(payload []byte, siteOrigin, targetOrigin, token string) []byte {
	if siteOrigin == "" || targetOrigin == "" {
		return payload
	}
	script := []byte(`<script>` +
		`(function(){var ALLOWED=` + strconv.Quote(targetOrigin) + `;var PROXY=` + strconv.Quote(siteOrigin+"/api/blog/proxy?cap="+url.QueryEscape(token)+"&url=") + `;` +
		`var resolve=function(href){try{return new URL(href,ALLOWED+'/');}catch(e){return null;}};` +
		`var proxied=function(u){var r=resolve(String(u));return r&&r.origin===ALLOWED?PROXY+encodeURIComponent(r.href):u;};` +
		`var proxyTarget=function(u){var r=resolve(String(u));return r&&r.origin===ALLOWED?PROXY+encodeURIComponent(r.href):null;};` +
		`var safeInit=function(init){var out={};if(init){for(var k in init){if(Object.prototype.hasOwnProperty.call(init,k))out[k]=init[k];}}out.credentials='omit';return out;};` +
		`var requestHref=function(input){if(typeof input==='string')return input;if(!input)return '';if(typeof input.url==='string')return input.url;if(typeof input.href==='string')return input.href;return '';};` +
		`if(window.fetch){var nativeFetch=window.fetch.bind(window);window.fetch=function(i,init){var href=requestHref(i);if(!href)return nativeFetch(i,init);var url=proxyTarget(href);if(!url)return nativeFetch(i,init);if(typeof Request!=='undefined'&&i instanceof Request){var copy=safeInit(init);if(!init||!init.method)copy.method=i.method;if(!init||!init.headers)copy.headers=i.headers;if(!init||!init.signal)copy.signal=i.signal;if(i.body&&i.method!=='GET'&&i.method!=='HEAD'&&typeof i.arrayBuffer==='function'){return i.arrayBuffer().then(function(buffer){var withBody={};for(var k in copy){withBody[k]=copy[k];}withBody.body=buffer;return nativeFetch(url,withBody);});}return nativeFetch(url,copy);}return nativeFetch(url,safeInit(init));};}` +
		`var nativeOpen=XMLHttpRequest&&XMLHttpRequest.prototype.open;if(nativeOpen){XMLHttpRequest.prototype.open=function(m,u){var args=Array.prototype.slice.call(arguments);args[1]=proxied(u);return nativeOpen.apply(this,args);};}` +
		`var nativeSend=XMLHttpRequest&&XMLHttpRequest.prototype.send;if(nativeSend){XMLHttpRequest.prototype.send=function(){try{this.withCredentials=false;}catch(e){}return nativeSend.apply(this,arguments);};}` +
		`var rewrite=function(){var frames=document.querySelectorAll('iframe[src]');for(var i=0;i<frames.length;i++){var f=frames[i];if(f.getAttribute('data-proxied'))continue;var src=f.getAttribute('src');if(!src)continue;var r=resolve(src);if(!r||r.origin!==ALLOWED||r.protocol!=='https:')continue;f.setAttribute('data-proxied','1');f.src=PROXY+encodeURIComponent(r.href)+'&render=1';}};` +
		`if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',rewrite);else rewrite();` +
		`if(window.MutationObserver)new MutationObserver(rewrite).observe(document.documentElement,{childList:true,subtree:true,attributes:true,attributeFilter:['src']});` +
		`})();</script>`)
	if loc := blogProxyHeadOpen.FindIndex(payload); loc != nil {
		out := make([]byte, 0, len(payload)+len(script))
		out = append(out, payload[:loc[1]]...)
		out = append(out, script...)
		out = append(out, payload[loc[1]:]...)
		return out
	}
	out := make([]byte, 0, len(payload)+len(script))
	out = append(out, script...)
	return append(out, payload...)
}

func validateBlogProxyTarget(raw string) (string, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", errors.New("url is required")
	}
	if len(target) > 2048 {
		return "", errors.New("url is too long")
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("only public HTTP(S) URLs are allowed")
	}
	if parsed.User != nil {
		return "", errors.New("URL credentials are not allowed")
	}
	if err := service.ValidatePublicWebpageURL(target); err != nil {
		return "", errors.New("url is not allowed: " + err.Error())
	}
	return target, nil
}

// blogProxyRequestHeaders copies the reader-supplied request headers while
// dropping hop-by-hop and credential headers that belong to this site. Author
// supplied headers such as Authorization or X-API-Key are forwarded verbatim.
func blogProxyRequestHeaders(in http.Header) (http.Header, error) {
	out := make(http.Header, len(in))
	total := 0
	count := 0
	for name, values := range in {
		lower := strings.ToLower(strings.TrimSpace(name))
		if _, forbidden := blogProxyForbiddenHeaders[lower]; forbidden {
			continue
		}
		if strings.HasPrefix(lower, "proxy-") || strings.HasPrefix(lower, "x-forwarded-") || (strings.HasPrefix(lower, "sec-") && !strings.HasPrefix(lower, "sec-ch-ua")) || strings.HasPrefix(lower, "x-blog-") || lower == "new-api-user" {
			continue
		}
		if name == "" || len(name) > blogProxyMaxHeaderName {
			return nil, errors.New("invalid request header name")
		}
		if strings.ContainsAny(name, "\r\n:") {
			return nil, errors.New("invalid request header name")
		}
		for _, value := range values {
			if strings.ContainsAny(value, "\r\n\x00") {
				return nil, errors.New("invalid request header")
			}
			if len(value) > blogProxyMaxHeaderValue {
				return nil, errors.New("request header value is too long")
			}
			count++
			total += len(name) + len(value)
			if count > blogProxyMaxHeaderCount || total > blogProxyMaxHeaderBytes {
				return nil, errors.New("request headers are too large")
			}
			out.Add(name, value)
		}
	}
	return out, nil
}

// blogProxyHeaderList accepts a comma-separated CORS header name list from a
// preflight request and returns it in canonical form. Wildcards are not enough
// for credentials or for older browser preflight checks, so the requested names
// are echoed after validating every token as a plain HTTP header name.
func blogProxyHeaderList(raw string) (string, bool) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if len(name) > blogProxyMaxHeaderName {
			return "", false
		}
		for i := 0; i < len(name); i++ {
			ch := name[i]
			valid := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(ch))
			if !valid {
				return "", false
			}
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		return "", false
	}
	return strings.Join(out, ", "), true
}

// BlogProxyOptions answers CORS preflight requests for the blog proxy. The
// credentialless interactive frame is same-origin, so normal reads do not
// preflight; this covers direct browser clients and sandboxed frames whose
// opaque origin makes their proxy calls cross-origin.
func BlogProxyOptions(c *gin.Context) {
	c.Writer.Header().Del("Access-Control-Allow-Origin")
	grant, ok := authorizeBlogProxy(c, c.GetHeader("Access-Control-Request-Method"), false)
	if !ok {
		return
	}
	c.Header("Access-Control-Allow-Methods", strings.Join(grant.Methods, ", "))
	allowedHeaders := "Authorization, Content-Type, Accept, X-API-Key"
	if requested := c.GetHeader("Access-Control-Request-Headers"); strings.TrimSpace(requested) != "" {
		if sanitized, ok := blogProxyHeaderList(requested); ok {
			allowedHeaders = sanitized
		} else {
			writeBlogProxyError(c, http.StatusBadRequest, "invalid preflight headers")
			return
		}
	}
	c.Header("Access-Control-Allow-Headers", allowedHeaders)
	c.Header("Access-Control-Max-Age", "60")
	c.Header("Vary", "Access-Control-Request-Headers, Access-Control-Request-Method")
	c.Header("Cache-Control", "no-store")
	c.AbortWithStatus(http.StatusNoContent)
}

// BlogProxy performs a server-side request on behalf of an interactive blog
// example whose block is marked with the server option. Interactive HTML
// blocks marked client (the default) talk to the target directly from the
// reader's browser, where third-party CORS and framing rules apply. Going
// through this endpoint requires a short-lived published-block/reader grant.
// CORS is not authentication. Server-mode documents are served only inside
// our credentialless, opaque-origin sandbox under the published block grant.
func BlogProxy(c *gin.Context) {
	if c.Query("render") == "1" {
		// Also let the opaque reader display errors instead of an opaque browser
		// framing failure. Successful HTML replaces this restrictive policy below.
		c.Writer.Header().Del("X-Frame-Options")
		c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	}
	if c.Query("grant") == "1" {
		BlogProxyGrant(c)
		return
	}
	c.Writer.Header().Del("Access-Control-Allow-Origin")
	c.Header("Access-Control-Expose-Headers", "Content-Type, Retry-After, X-Blog-Proxy-Truncated")
	c.Header("Cache-Control", "no-store")
	method := strings.ToUpper(strings.TrimSpace(c.Request.Method))
	_, ok := authorizeBlogProxy(c, method, true)
	if !ok {
		return
	}

	target, err := validateBlogProxyTarget(c.Query("url"))
	if err != nil {
		writeBlogProxyError(c, http.StatusBadRequest, err.Error())
		return
	}
	if _, ok := blogProxyAllowedMethods[method]; !ok {
		writeBlogProxyError(c, http.StatusBadRequest, "method is not allowed")
		return
	}
	headers, err := blogProxyRequestHeaders(c.Request.Header)
	if err != nil {
		writeBlogProxyError(c, http.StatusBadRequest, err.Error())
		return
	}

	var body io.Reader
	if method != http.MethodGet && method != http.MethodHead && c.Request.Body != nil {
		raw, readErr := io.ReadAll(io.LimitReader(c.Request.Body, blogProxyMaxBodyBytes+1))
		if readErr != nil {
			writeBlogProxyError(c, http.StatusBadRequest, "could not read the request body")
			return
		}
		if len(raw) > blogProxyMaxBodyBytes {
			writeBlogProxyError(c, http.StatusRequestEntityTooLarge, "request body exceeds 256 KiB")
			return
		}
		if len(raw) > 0 {
			body = strings.NewReader(string(raw))
		}
	}

	render := c.Query("render") == "1"
	if render && method != http.MethodGet {
		writeBlogProxyError(c, http.StatusMethodNotAllowed, "blog documents require GET")
		return
	}
	timeout := blogProxyTimeout
	maxBytes := blogProxyMaxResponseBytes
	if render {
		timeout = blogProxyRenderTimeout
		maxBytes = blogProxyRenderMaxBytes
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()
	upstream, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		writeBlogProxyError(c, http.StatusBadRequest, "could not build the request")
		return
	}
	for name, values := range headers {
		for _, value := range values {
			upstream.Header.Add(name, value)
		}
	}
	if upstream.Header.Get("Accept") == "" {
		if render {
			upstream.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		} else {
			upstream.Header.Set("Accept", "*/*")
		}
	}
	if upstream.Header.Get("Accept-Language") == "" {
		upstream.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}
	if upstream.Header.Get("User-Agent") == "" {
		upstream.Header.Set("User-Agent", blogProxyBrowserUserAgent)
	}
	if render {
		upstream.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
		upstream.Header.Set("Sec-Fetch-Dest", "iframe")
		upstream.Header.Set("Sec-Fetch-Mode", "navigate")
		upstream.Header.Set("Sec-Fetch-Site", "cross-site")
		upstream.Header.Set("Upgrade-Insecure-Requests", "1")
	}

	client := blogProxyHTTPClient()
	client.Timeout = timeout
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !render || len(via) >= 6 || req.URL.Scheme != upstream.URL.Scheme || !strings.EqualFold(req.URL.Host, upstream.URL.Host) {
			return http.ErrUseLastResponse
		}
		_, err := validateBlogProxyTarget(req.URL.String())
		return err
	}
	resp, err := client.Do(upstream)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeBlogProxyError(c, http.StatusGatewayTimeout, "the request timed out")
			return
		}
		writeBlogProxyError(c, http.StatusBadGateway, "the request failed")
		return
	}
	defer resp.Body.Close()
	// Do not follow (or expose a browser-followable) cross-origin redirects.
	// This prevents a valid block from laundering credentials or capabilities.
	if resp.StatusCode >= 300 && resp.StatusCode <= 399 && resp.StatusCode != http.StatusNotModified {
		writeBlogProxyError(c, http.StatusBadGateway, "blog target redirects are not followed; use the final published target URL")
		return
	}

	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, int64(maxBytes)+1))
	if readErr != nil {
		writeBlogProxyError(c, http.StatusBadGateway, "could not read the response")
		return
	}
	truncated := len(payload) > maxBytes
	if truncated {
		payload = payload[:maxBytes]
		c.Header("X-Blog-Proxy-Truncated", "1")
	}
	if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
		c.Header("Retry-After", retryAfter)
	}
	c.Header("X-Content-Type-Options", "nosniff")
	upstreamType := resp.Header.Get("Content-Type")
	if method == http.MethodHead || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified {
		c.Status(resp.StatusCode)
		return
	}
	// render=1 turns a proxied HTML page into a CSP-sandboxed document with an
	// opaque origin so an author's <iframe> can display it server-side without
	// touching this site. The base tag keeps relative resources resolving to
	// the original page, and the bootstrap routes same-origin calls back here.
	if render && blogProxyIsHTML(upstreamType) {
		renderTarget := target
		if resp.Request != nil && resp.Request.URL != nil {
			renderTarget = resp.Request.URL.String()
		}
		parsed, err := url.Parse(renderTarget)
		if err == nil {
			origin := parsed.Scheme + "://" + parsed.Host
			site := blogProxySiteOrigin(c)
			proxyPath := site + "/api/blog/proxy"
			c.Header("Content-Security-Policy", fmt.Sprintf(blogProxyRenderCSP, origin, origin, origin, origin, origin, proxyPath, proxyPath, origin))
			c.Header("Referrer-Policy", "no-referrer")
			c.Writer.Header().Del("X-Frame-Options")
			document := injectBlogProxyBase(payload, renderTarget)
			document = injectBlogProxyBootstrap(document, site, origin, c.Query("cap"))
			c.Data(resp.StatusCode, "text/html; charset=utf-8", document)
			return
		}
	}
	c.Data(resp.StatusCode, blogProxyPassiveContentType(upstreamType), payload)
}
