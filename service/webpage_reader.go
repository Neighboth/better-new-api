package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
)

const (
	webReaderMaxBodyBytes = 512 * 1024
	webReaderMaxMarkdown  = 24000
	webReaderTextTimeout  = 12 * time.Second
	webReaderUA           = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 NewAPIReader/1.0"
	webReaderJSNotice     = "This page appears to render its content with JavaScript. The text-only fetcher could extract only its title or metadata."
)

var (
	// Match each element's own closing tag: an SVG string inside JavaScript
	// must not leave the remainder of that script in the readable page text.
	webReadScriptStyleRe = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script\s*>|<style\b[^>]*>.*?</style\s*>|<noscript\b[^>]*>.*?</noscript\s*>|<template\b[^>]*>.*?</template\s*>|<svg\b[^>]*>.*?</svg\s*>`)
	webReadBlockBreakRe  = regexp.MustCompile(`(?is)</?(p|div|br|hr|li|ul|ol|dl|table|tr|td|th|h1|h2|h3|h4|h5|h6|section|article|header|footer|nav|aside|blockquote|pre|figure|figcaption)[^>]*>`)
	webReadListItemRe    = regexp.MustCompile(`(?is)<li(?:\s[^>]*)?>`)
	webReadTagRe         = regexp.MustCompile(`(?is)<[^>]+>`)
	webReadSpaceRe       = regexp.MustCompile(`[\t\x{00a0} ]+`)
	webReadManyNewlines  = regexp.MustCompile(`\n{3,}`)
	webReadTitleRe       = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	webReadCommentRe     = regexp.MustCompile(`(?is)<!--.*?-->`)
	webReadHeadingRe     = regexp.MustCompile(`(?is)<h([1-6])[^>]*>(.*?)</h[1-6]>`)
	webReadMetaTagRe     = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	webReadAttrRe        = regexp.MustCompile(`(?is)([a-z0-9:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	webReadJSONScriptRe  = regexp.MustCompile(`(?is)<script[^>]+type=["']application/(?:ld\+json|json)["'][^>]*>(.*?)</script>`)
)

// WebpageReadResult is the markdown view of a public page.
type WebpageReadResult struct {
	URL      string `json:"url"`
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
	Rendered bool   `json:"rendered"`
	NeedsJS  bool   `json:"requires_javascript"`
}

func webReadMetaDescription(htmlText string) string {
	priorities := []string{"description", "og:description", "twitter:description"}
	values := make(map[string]string, len(priorities))
	for _, rawTag := range webReadMetaTagRe.FindAllString(htmlText, -1) {
		attrs := make(map[string]string)
		for _, match := range webReadAttrRe.FindAllStringSubmatch(rawTag, -1) {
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

func webReadLooksLikeJSShell(htmlText, visibleText string) bool {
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

// webReadStructuredText pulls readable fields out of embedded JSON-LD /
// application state blobs so API-driven pages still give the model content.
func webReadStructuredText(htmlText string) string {
	var lines []string
	seen := map[string]bool{}
	for _, match := range webReadJSONScriptRe.FindAllStringSubmatch(htmlText, -1) {
		if len(match) < 2 {
			continue
		}
		var raw any
		if common.Unmarshal([]byte(match[1]), &raw) != nil {
			continue
		}
		var walk func(any, int)
		walk = func(value any, depth int) {
			if depth > 5 || len(lines) > 40 {
				return
			}
			switch typed := value.(type) {
			case map[string]any:
				for _, key := range []string{"headline", "title", "name", "description", "articleBody", "text", "summary", "content"} {
					if text, ok := typed[key].(string); ok {
						text = strings.TrimSpace(webReadSpaceRe.ReplaceAllString(text, " "))
						if len(text) >= 24 && !seen[text] {
							seen[text] = true
							lines = append(lines, text)
						}
					}
				}
				for _, child := range typed {
					walk(child, depth+1)
				}
			case []any:
				for _, child := range typed {
					walk(child, depth+1)
				}
			}
		}
		walk(raw, 0)
	}
	return strings.Join(lines, "\n\n")
}

// ExtractWebpageMarkdown converts an HTML page to readable markdown for a
// model. It keeps headings, paragraphs, lists and embedded JSON text.
func ExtractWebpageMarkdown(htmlText string) (string, string, bool) {
	text := webReadCommentRe.ReplaceAllString(htmlText, "")
	text = webReadScriptStyleRe.ReplaceAllString(text, "")

	title := ""
	if match := webReadTitleRe.FindStringSubmatch(text); len(match) == 2 {
		title = strings.TrimSpace(html.UnescapeString(webReadTagRe.ReplaceAllString(match[1], "")))
	}
	description := webReadMetaDescription(htmlText)
	text = webReadTitleRe.ReplaceAllString(text, "")

	text = webReadHeadingRe.ReplaceAllStringFunc(text, func(match string) string {
		parts := webReadHeadingRe.FindStringSubmatch(match)
		level := len(parts[1])
		inner := strings.TrimSpace(html.UnescapeString(webReadTagRe.ReplaceAllString(parts[2], "")))
		if inner == "" {
			return ""
		}
		return "\n\n" + strings.Repeat("#", level) + " " + inner + "\n\n"
	})

	text = webReadListItemRe.ReplaceAllString(text, "\n- ")
	text = webReadBlockBreakRe.ReplaceAllString(text, "\n")
	text = webReadTagRe.ReplaceAllString(text, "")
	text = html.UnescapeString(text)

	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = webReadSpaceRe.ReplaceAllString(strings.TrimSpace(line), " ")
		if line == "" {
			out = append(out, "")
			continue
		}
		out = append(out, line)
	}
	text = strings.Join(out, "\n")
	text = webReadManyNewlines.ReplaceAllString(text, "\n\n")
	text = strings.TrimSpace(text)
	jsShell := webReadLooksLikeJSShell(htmlText, text)

	structured := ""
	if utf8.RuneCountInString(text) < 400 {
		structured = webReadStructuredText(htmlText)
	}

	var sb strings.Builder
	if title != "" {
		sb.WriteString("# ")
		sb.WriteString(title)
		sb.WriteString("\n\n")
	}
	if structured != "" {
		sb.WriteString(structured)
		if text != "" {
			sb.WriteString("\n\n")
		}
	}
	if text != "" {
		sb.WriteString(text)
	} else if description != "" {
		sb.WriteString(description)
	} else if structured == "" && title == "" {
		sb.WriteString("The page contains no readable text.")
	}
	if jsShell && structured == "" {
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString("> ")
		sb.WriteString(webReaderJSNotice)
	}
	return strings.TrimSpace(sb.String()), title, jsShell
}

func truncateReaderMarkdown(markdown string) string {
	if len(markdown) > webReaderMaxMarkdown {
		return markdown[:webReaderMaxMarkdown] + "\n\n[...truncated...]"
	}
	return markdown
}

// ReadWebpageMarkdown fetches a public URL and returns readable markdown. When
// the plain fetch fails or finds a JavaScript shell and the isolated browser
// renderer is configured, it renders the page with that renderer.
func ReadWebpageMarkdown(ctx context.Context, target string) (*WebpageReadResult, error) {
	client := GetSSRFProtectedHTTPClient()
	if client == nil || client.Transport == nil {
		return nil, errors.New("web client unavailable")
	}
	return readWebpageMarkdown(ctx, target, FetchWebpageText, WebpageRendererConfigured(), RenderWebpage)
}

func readWebpageMarkdown(ctx context.Context, target string, fetch func(*http.Request) (*http.Response, error), rendererConfigured bool, render func(context.Context, string) (*RenderedWebpage, error)) (*WebpageReadResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, errors.New("url is required")
	}
	if err := ValidateSSRFProtectedFetchURL(target); err != nil {
		return nil, fmt.Errorf("url is not allowed: %w", err)
	}
	result := &WebpageReadResult{URL: target}
	renderFallback := func() (*WebpageReadResult, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !rendererConfigured {
			return nil, ErrWebpageRendererUnavailable
		}
		page, err := render(ctx, target)
		if err != nil {
			return nil, err
		}
		if page == nil || strings.TrimSpace(page.Markdown) == "" {
			return nil, ErrWebpageEmptyDOM
		}
		result.Title = page.Title
		result.Markdown = truncateReaderMarkdown(page.Markdown)
		result.Rendered = true
		result.NeedsJS = false
		return result, nil
	}

	requestCtx, cancel := context.WithTimeout(ctx, webReaderTextTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", webReaderUA)
	// Use ordinary document negotiation. Some sites route any Accept containing
	// text/markdown to a separate endpoint, even when HTML has higher priority.
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := fetch(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if rendererConfigured {
			return renderFallback()
		}
		return nil, fmt.Errorf("could not fetch the page: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		now := time.Now()
		return nil, webRateLimit(FetchRetryDeadline(resp.Header.Get("Retry-After"), now), now)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden && rendererConfigured {
			return renderFallback()
		}
		return nil, &WebpageHTTPError{Status: resp.StatusCode}
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if contentType != "" {
		ok := false
		for _, part := range []string{"text/html", "application/xhtml+xml", "text/plain", "text/markdown", "application/xml", "text/xml", "application/json"} {
			if strings.Contains(contentType, part) {
				ok = true
				break
			}
		}
		if !ok {
			return nil, fmt.Errorf("content type is not text: %s", contentType)
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, webReaderMaxBodyBytes+1))
	_ = resp.Body.Close()
	if err != nil {
		if rendererConfigured {
			return renderFallback()
		}
		return nil, errors.New("could not read the page body")
	}
	if len(body) > webReaderMaxBodyBytes {
		return nil, errors.New("the page exceeds the 512 KiB text limit")
	}
	if strings.Contains(contentType, "application/json") {
		var raw any
		if common.Unmarshal(body, &raw) == nil {
			pretty, _ := common.Marshal(raw)
			result.Markdown = truncateReaderMarkdown("```json\n" + string(pretty) + "\n```")
			return result, nil
		}
	}
	markdown, title, jsShell := ExtractWebpageMarkdown(string(body))
	result.Title = title
	result.NeedsJS = jsShell
	if jsShell {
		return renderFallback()
	}
	result.Markdown = truncateReaderMarkdown(markdown)
	return result, nil
}
