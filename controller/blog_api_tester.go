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
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const (
	blogAPITesterMaxRequestBytes  = 300 << 10
	blogAPITesterMaxBodyBytes     = 256 << 10
	blogAPITesterMaxResponseBytes = 256 << 10
	blogAPITesterTimeout          = 15 * time.Second
	blogAPITesterMaxHeaders       = 32
	blogAPITesterMaxHeaderName    = 64
	blogAPITesterMaxHeaderValue   = 2048
	blogAPITesterMaxHeaderBytes   = 16 << 10
)

type blogAPITesterRequest struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    *string           `json:"body"`
}

var blogAPITesterForbiddenHeaders = map[string]struct{}{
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

var blogAPITesterAllowedMethods = map[string]struct{}{
	http.MethodDelete: {},
	http.MethodGet:    {},
	http.MethodHead:   {},
	http.MethodPatch:  {},
	http.MethodPost:   {},
	http.MethodPut:    {},
}

func writeBlogTesterError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"success": false, "message": message})
}

func validateBlogTesterTarget(raw string) (string, error) {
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

func sanitizeBlogTesterHeaders(headers map[string]string) (http.Header, error) {
	if len(headers) > blogAPITesterMaxHeaders {
		return nil, errors.New("too many request headers")
	}
	out := make(http.Header, len(headers))
	total := 0
	for rawName, rawValue := range headers {
		name := strings.TrimSpace(rawName)
		if name == "" || len(name) > blogAPITesterMaxHeaderName {
			return nil, errors.New("invalid request header name")
		}
		if strings.ContainsAny(name, "\r\n:") || strings.ContainsAny(rawValue, "\r\n\x00") {
			return nil, errors.New("invalid request header")
		}
		if len(rawValue) > blogAPITesterMaxHeaderValue {
			return nil, errors.New("request header value is too long")
		}
		lower := strings.ToLower(name)
		if _, forbidden := blogAPITesterForbiddenHeaders[lower]; forbidden {
			return nil, errors.New("request header is not allowed: " + name)
		}
		if strings.HasPrefix(lower, "proxy-") || strings.HasPrefix(lower, "x-forwarded-") {
			return nil, errors.New("request header is not allowed: " + name)
		}
		total += len(name) + len(rawValue)
		if total > blogAPITesterMaxHeaderBytes {
			return nil, errors.New("request headers are too large")
		}
		out.Set(name, rawValue)
	}
	return out, nil
}

// BlogAPITesterOptions answers browser CORS preflight requests from the
// credentialless blog tester frame. The actual POST accepts simple text/plain
// JSON as well, so no preflight is needed; direct JSON clients still get an
// explicit preflight response.
func BlogAPITesterOptions(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Methods", "POST, OPTIONS")
	c.Header("Access-Control-Allow-Headers", "Content-Type")
	c.Header("Access-Control-Max-Age", "600")
	c.Header("Cache-Control", "no-store")
	c.AbortWithStatus(http.StatusNoContent)
}

// BlogAPITester proxies a single public API request for interactive blog API
// tester blocks. Browser readers cannot rely on every target supporting CORS,
// so requests go through this server by default; a block can opt back into
// direct client requests with the client parameter. SSRF protection, method,
// header, body and response bounds keep the public endpoint from becoming an
// open proxy for private networks or unbounded payloads.
func BlogAPITester(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Cache-Control", "no-store")

	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, blogAPITesterMaxRequestBytes+1))
	if err != nil {
		writeBlogTesterError(c, http.StatusBadRequest, "could not read the request")
		return
	}
	if len(raw) > blogAPITesterMaxRequestBytes {
		writeBlogTesterError(c, http.StatusRequestEntityTooLarge, "request is too large")
		return
	}
	var req blogAPITesterRequest
	if err := common.Unmarshal(raw, &req); err != nil {
		writeBlogTesterError(c, http.StatusBadRequest, "invalid JSON request")
		return
	}

	target, err := validateBlogTesterTarget(req.URL)
	if err != nil {
		writeBlogTesterError(c, http.StatusBadRequest, err.Error())
		return
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
		if req.Body != nil && strings.TrimSpace(*req.Body) != "" {
			method = http.MethodPost
		}
	}
	if _, ok := blogAPITesterAllowedMethods[method]; !ok {
		writeBlogTesterError(c, http.StatusBadRequest, "method is not allowed")
		return
	}

	headers, err := sanitizeBlogTesterHeaders(req.Headers)
	if err != nil {
		writeBlogTesterError(c, http.StatusBadRequest, err.Error())
		return
	}

	var body io.Reader
	bodyLength := 0
	if req.Body != nil {
		bodyLength = len(*req.Body)
	}
	if bodyLength > blogAPITesterMaxBodyBytes {
		writeBlogTesterError(c, http.StatusRequestEntityTooLarge, "request body exceeds 256 KiB")
		return
	}
	if method == http.MethodGet || method == http.MethodHead {
		if bodyLength > 0 {
			writeBlogTesterError(c, http.StatusBadRequest, "GET and HEAD requests cannot include a body")
			return
		}
	} else if req.Body != nil && bodyLength > 0 {
		body = strings.NewReader(*req.Body)
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), blogAPITesterTimeout)
	defer cancel()
	upstream, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		writeBlogTesterError(c, http.StatusBadRequest, "could not build the request")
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
	upstream.Header.Set("User-Agent", "NewAPI-BlogTester/1.0")
	if bodyLength > 0 && upstream.Header.Get("Content-Type") == "" {
		upstream.Header.Set("Content-Type", "application/json")
	}

	client := service.GetSSRFProtectedHTTPClient()
	resp, err := client.Do(upstream)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeBlogTesterError(c, http.StatusGatewayTimeout, "the request timed out after 15 seconds")
			return
		}
		writeBlogTesterError(c, http.StatusBadGateway, "the request failed")
		return
	}
	defer resp.Body.Close()

	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, blogAPITesterMaxResponseBytes+1))
	if readErr != nil && len(payload) == 0 {
		writeBlogTesterError(c, http.StatusBadGateway, "could not read the response")
		return
	}
	truncated := len(payload) > blogAPITesterMaxResponseBytes
	if truncated {
		payload = payload[:blogAPITesterMaxResponseBytes]
	}
	responseHeaders := map[string]string{}
	for _, name := range []string{"Content-Type", "Location", "Retry-After"} {
		if value := resp.Header.Get(name); value != "" {
			responseHeaders[strings.ToLower(name)] = value
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"status":    resp.StatusCode,
			"headers":   responseHeaders,
			"body":      string(payload),
			"truncated": truncated,
		},
	})
}
