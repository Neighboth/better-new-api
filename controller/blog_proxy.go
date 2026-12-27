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
	"strings"
	"time"

	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const (
	blogProxyMaxBodyBytes     = 256 << 10
	blogProxyMaxResponseBytes = 256 << 10
	blogProxyTimeout          = 15 * time.Second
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

const blogProxyRenderCSP = "sandbox allow-scripts allow-forms; default-src 'none'; script-src 'unsafe-inline' https:; style-src 'unsafe-inline' https:; img-src data: blob: https:; media-src data: blob: https:; font-src data: https:; connect-src https:; frame-src https:; worker-src blob: https:; object-src 'none'; form-action https:; base-uri %s"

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
	if err := service.ValidateSSRFProtectedFetchURL(target); err != nil {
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
		if strings.HasPrefix(lower, "proxy-") || strings.HasPrefix(lower, "x-forwarded-") {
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

// BlogProxyOptions answers CORS preflight requests for the blog proxy. The
// credentialless interactive frame is same-origin, so normal reads do not
// preflight; this covers direct browser clients.
func BlogProxyOptions(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS")
	c.Header("Access-Control-Allow-Headers", "*")
	c.Header("Access-Control-Max-Age", "600")
	c.Header("Cache-Control", "no-store")
	c.AbortWithStatus(http.StatusNoContent)
}

// BlogProxy performs a server-side request on behalf of an interactive blog
// example whose block is marked with the server option. Interactive HTML
// blocks marked client (the default) talk to the target directly from the
// reader's browser, where third-party CORS and framing rules apply. Going
// through this endpoint removes those rules for the single origin configured
// on the block while keeping SSRF checks, method, header, body and response
// bounds so the public route cannot become an open proxy for private networks
// or unbounded payloads. The upstream response is streamed back with its own
// status code and Content-Type.
func BlogProxy(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Expose-Headers", "Content-Type, Retry-After, X-Blog-Proxy-Truncated")
	c.Header("Cache-Control", "no-store")

	target, err := validateBlogProxyTarget(c.Query("url"))
	if err != nil {
		writeBlogProxyError(c, http.StatusBadRequest, err.Error())
		return
	}
	method := strings.ToUpper(strings.TrimSpace(c.Request.Method))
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

	ctx, cancel := context.WithTimeout(c.Request.Context(), blogProxyTimeout)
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
		upstream.Header.Set("Accept", "*/*")
	}
	upstream.Header.Set("User-Agent", "NewAPI-BlogProxy/1.0")

	client := service.GetSSRFProtectedHTTPClient()
	resp, err := client.Do(upstream)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeBlogProxyError(c, http.StatusGatewayTimeout, "the request timed out after 15 seconds")
			return
		}
		writeBlogProxyError(c, http.StatusBadGateway, "the request failed")
		return
	}
	defer resp.Body.Close()

	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, blogProxyMaxResponseBytes+1))
	if readErr != nil && len(payload) == 0 {
		writeBlogProxyError(c, http.StatusBadGateway, "could not read the response")
		return
	}
	truncated := len(payload) > blogProxyMaxResponseBytes
	if truncated {
		payload = payload[:blogProxyMaxResponseBytes]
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
	// the original page.
	if c.Query("render") == "1" && blogProxyIsHTML(upstreamType) {
		parsed, err := url.Parse(target)
		if err == nil {
			origin := parsed.Scheme + "://" + parsed.Host
			c.Header("Content-Security-Policy", fmt.Sprintf(blogProxyRenderCSP, origin))
			c.Header("Referrer-Policy", "no-referrer")
			c.Data(resp.StatusCode, "text/html; charset=utf-8", injectBlogProxyBase(payload, target))
			return
		}
	}
	c.Data(resp.StatusCode, blogProxyPassiveContentType(upstreamType), payload)
}
