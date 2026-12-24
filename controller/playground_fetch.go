/*
Copyright (C) 2023-2026 QuantumNous
This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

For commercial licensing, please contact support@quantumnous.com
*/

package controller

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// fetchWebpageMaxBodyBytes caps the body of one fetched page.
const fetchWebpageMaxBodyBytes = 512 * 1024

// fetchWebpageTimeout is the total timeout of one fetch.
const fetchWebpageTimeout = 15 * time.Second

var (
	fetchScriptStyleRe = regexp.MustCompile(`(?is)<(script|style|noscript|template|svg)[^>]*>.*?</(script|style|noscript|template|svg)>`)
	fetchBlockBreakRe  = regexp.MustCompile(`(?is)</?(p|div|br|hr|li|ul|ol|dl|table|tr|td|th|h1|h2|h3|h4|h5|h6|section|article|header|footer|nav|aside|blockquote|pre|figure|figcaption)[^>]*>`)
	fetchListItemRe    = regexp.MustCompile(`(?is)<li(?:\s[^>]*)?>`)
	fetchTagRe         = regexp.MustCompile(`(?is)<[^>]+>`)
	fetchSpaceRe       = regexp.MustCompile(`[\t\x{00a0} ]+`)
	fetchManyNewlines  = regexp.MustCompile(`\n{3,}`)
	fetchTitleRe       = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	fetchCommentRe     = regexp.MustCompile(`(?is)<!--.*?-->`)
	fetchHeadingRe     = regexp.MustCompile(`(?is)<h([1-6])[^>]*>(.*?)</h[1-6]>`)
	fetchMetaTagRe     = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	fetchAttrRe        = regexp.MustCompile(`(?is)([a-z0-9:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

type extractedWebpageContent struct {
	Title           string
	Markdown        string
	JavaScriptShell bool
}

const (
	fetchWebpageRetryDelay    = 200 * time.Millisecond
	fetchWebpageMaxRetryAfter = 2 * time.Second
)

func webpageRetryDelay(resp *http.Response, fallback time.Duration) (time.Duration, bool) {
	raw := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if raw == "" {
		return fallback, true
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil {
		if when, parseErr := http.ParseTime(raw); parseErr == nil {
			delay := time.Until(when)
			if delay <= 0 {
				return 0, true
			}
			if delay > fetchWebpageMaxRetryAfter {
				return 0, false
			}
			return delay, true
		}
		return fallback, true
	}
	if seconds < 0 {
		return fallback, true
	}
	delay := time.Duration(seconds) * time.Second
	if delay > fetchWebpageMaxRetryAfter {
		return 0, false
	}
	return delay, true
}

func fetchPublicWebpage(
	ctx context.Context,
	target string,
	fetch func(*http.Request) (*http.Response, error),
	retryDelay time.Duration,
) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		httpRequest.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain,text/markdown")
		httpRequest.Header.Set("User-Agent", "Mozilla/5.0 (compatible; NewAPIFetch/1.0; +https://github.com/QuantumNous/new-api)")

		resp, err := fetch(httpRequest)
		if err != nil {
			return nil, err
		}
		retryable := resp.StatusCode == http.StatusBadGateway ||
			resp.StatusCode == http.StatusServiceUnavailable ||
			resp.StatusCode == http.StatusGatewayTimeout
		if !retryable || attempt > 0 {
			return resp, nil
		}
		delay, shouldRetry := webpageRetryDelay(resp, retryDelay)
		if !shouldRetry {
			return resp, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if delay <= 0 {
			continue
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

type fetchWebpageRequest struct {
	URL    string `json:"url" binding:"required"`
	Render *bool  `json:"render"`
}

// blockTagToNewline converts the block-level tags to newlines so the raw
// text keeps the paragraph structure of the source page.
func blockTagToNewline(htmlText string) string {
	withMark := fetchBlockBreakRe.ReplaceAllString(htmlText, "\n")
	withMark = fetchListItemRe.ReplaceAllString(withMark, "\n- ")
	return withMark
}

func extractMetaDescription(htmlText string) string {
	priorities := []string{"description", "og:description", "twitter:description"}
	values := make(map[string]string, len(priorities))
	for _, rawTag := range fetchMetaTagRe.FindAllString(htmlText, -1) {
		attrs := make(map[string]string)
		for _, match := range fetchAttrRe.FindAllStringSubmatch(rawTag, -1) {
			value := match[2]
			if value == "" {
				value = match[3]
			}
			attrs[strings.ToLower(match[1])] = strings.TrimSpace(value)
		}
		key := strings.ToLower(attrs["name"])
		if key == "" {
			key = strings.ToLower(attrs["property"])
		}
		content := strings.TrimSpace(attrs["content"])
		if key != "" && content != "" && values[key] == "" {
			values[key] = html.UnescapeString(content)
		}
	}
	for _, key := range priorities {
		if values[key] != "" {
			return values[key]
		}
	}
	return ""
}

func looksLikeJavaScriptShell(htmlText, visibleText string) bool {
	if utf8.RuneCountInString(strings.TrimSpace(visibleText)) >= 200 {
		return false
	}
	lower := strings.ToLower(htmlText)
	if !strings.Contains(lower, "<script") {
		return false
	}
	for _, marker := range []string{`id="root"`, `id='root'`, `id="app"`, `id='app'`, "data-reactroot", "__next", "__nuxt"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

const javascriptShellNotice = "This page appears to render its content with JavaScript. The text-only fetcher could extract only its title or metadata. Configure the isolated webpage renderer on the server to render full JavaScript pages; this result is not a complete page read."

// htmlToMarkdown converts a page into readable markdown-ish plain text. The
// goal is giving a model the content of a page, not reproducing the styling.
func htmlToMarkdown(htmlText string) string {
	return extractWebpageContent(htmlText).Markdown
}

func extractWebpageContent(htmlText string) extractedWebpageContent {
	text := fetchCommentRe.ReplaceAllString(htmlText, "")
	text = fetchScriptStyleRe.ReplaceAllString(text, "")

	// Extract and normalize the page title for the header line, then remove
	// the title element so its text is not duplicated in the body.
	title := ""
	if match := fetchTitleRe.FindStringSubmatch(text); len(match) == 2 {
		title = strings.TrimSpace(html.UnescapeString(fetchTagRe.ReplaceAllString(match[1], "")))
	}
	description := extractMetaDescription(htmlText)
	text = fetchTitleRe.ReplaceAllString(text, "")

	// Headings become markdown headings before block tags are flattened so
	// the outline survives in the extracted text.
	text = fetchHeadingRe.ReplaceAllStringFunc(text, func(match string) string {
		parts := fetchHeadingRe.FindStringSubmatch(match)
		level := len(parts[1])
		inner := strings.TrimSpace(html.UnescapeString(fetchTagRe.ReplaceAllString(parts[2], "")))
		if inner == "" {
			return ""
		}
		return "\n\n" + strings.Repeat("#", level) + " " + inner + "\n\n"
	})

	text = blockTagToNewline(text)

	text = fetchTagRe.ReplaceAllString(text, "")
	text = html.UnescapeString(text)

	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = fetchSpaceRe.ReplaceAllString(strings.TrimSpace(line), " ")
		if line == "" {
			out = append(out, "")
			continue
		}
		out = append(out, line)
	}
	text = strings.Join(out, "\n")
	text = fetchManyNewlines.ReplaceAllString(text, "\n\n")
	text = strings.TrimSpace(text)
	javascriptShell := looksLikeJavaScriptShell(htmlText, text)

	var sb strings.Builder
	if title != "" {
		sb.WriteString("# ")
		sb.WriteString(title)
		sb.WriteString("\n\n")
	}
	if text != "" {
		sb.WriteString(text)
	} else if description != "" {
		sb.WriteString(description)
	}
	if javascriptShell {
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString("> ")
		sb.WriteString(javascriptShellNotice)
	}
	return extractedWebpageContent{
		Title:           title,
		Markdown:        strings.TrimSpace(sb.String()),
		JavaScriptShell: javascriptShell,
	}
}

// PlaygroundFetchWebpage fetches one public web page and returns readable
// markdown. Used by both the Playground `fetch_webpage` tool and the Blog AI
// assistant so models can read public web pages safely behind SSRF protection.
func PlaygroundFetchWebpage(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var req fetchWebpageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "url is required"})
		return
	}
	target := strings.TrimSpace(req.URL)
	if target == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "url is required"})
		return
	}
	render := service.WebpageRendererConfigured()
	if req.Render != nil {
		render = *req.Render
	}
	if render {
		page, err := service.RenderWebpage(c.Request.Context(), target)
		if err != nil {
			if webRequestLimited(c, err) {
				return
			}
			status := http.StatusBadGateway
			message := "could not render the page within isolation limits"
			if errors.Is(err, service.ErrWebpageRendererUnavailable) {
				status = http.StatusServiceUnavailable
				message = "isolated webpage renderer is not configured or unavailable"
			}
			if errors.Is(err, service.ErrWebpageRendererBusy) {
				status = http.StatusServiceUnavailable
				c.Header("Retry-After", "5")
				message = "isolated webpage renderer is busy"
			}
			c.JSON(status, gin.H{"success": false, "message": message})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"url": target, "title": page.Title, "markdown": page.Markdown, "bytes": page.Bytes, "fetched": time.Now().Unix(), "rendered": true, "requires_javascript": false}})
		return
	}
	if err := service.ValidateSSRFProtectedFetchURL(target); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "url is not allowed: " + err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), fetchWebpageTimeout)
	defer cancel()

	resp, err := fetchPublicWebpage(ctx, target, service.FetchWebpageText, fetchWebpageRetryDelay)
	if err != nil {
		if webRequestLimited(c, err) {
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			c.JSON(http.StatusGatewayTimeout, gin.H{"success": false, "message": "the page timed out after 15 seconds"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "could not fetch the page: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": fmt.Sprintf("the page answered %d", resp.StatusCode)})
		return
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	textTypes := []string{"text/html", "application/xhtml+xml", "text/plain", "text/markdown", "application/xml", "text/xml"}
	contentOK := false
	for _, part := range textTypes {
		if strings.Contains(contentType, part) {
			contentOK = true
			break
		}
	}
	if contentType != "" && !contentOK {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"success": false, "message": "content type is not text: " + contentType})
		return
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, fetchWebpageMaxBodyBytes))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "could not read the page body"})
		return
	}

	extracted := extractWebpageContent(string(body))
	markdown := extracted.Markdown
	if len(markdown) > 24000 {
		markdown = markdown[:24000] + "\n\n[...truncated...]"
	}
	title := extracted.Title

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"url":                 target,
			"title":               title,
			"markdown":            markdown,
			"bytes":               len(body),
			"fetched":             time.Now().Unix(),
			"rendered":            false,
			"requires_javascript": extracted.JavaScriptShell,
		},
	})
}

func webRequestLimited(c *gin.Context, err error) bool {
	var limited *service.WebRateLimitError
	if errors.As(err, &limited) {
		c.Header("Retry-After", strconv.FormatInt(limited.Seconds, 10))
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": limited.Error()})
		return true
	}
	if errors.Is(err, service.ErrWebRequestCapacity) {
		c.Header("Retry-After", "5")
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": service.ErrWebRequestCapacity.Error()})
		return true
	}
	return false
}
