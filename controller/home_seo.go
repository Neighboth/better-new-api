package controller

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/service"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type homeSnapshot struct {
	text    string
	updated time.Time
	failed  bool
	loading bool
	done    chan struct{}
}

var homeSnapshots = struct {
	sync.Mutex
	entries map[string]*homeSnapshot
}{entries: map[string]*homeSnapshot{}}

// Home snapshots are readable server HTML for every visitor, independent of
// user agent. The browser's HTML parser hides noscript before the first paint;
// clients without JavaScript retain the homepage Markdown, including iframe text.
func renderHomeSnapshot(page, content, baseURL string) string {
	if content == "" {
		return page
	}
	key := baseURL + "\n" + content
	homeSnapshots.Lock()
	entry := homeSnapshots.entries[key]
	if entry == nil {
		if len(homeSnapshots.entries) >= 16 {
			for k, v := range homeSnapshots.entries {
				if !v.loading {
					delete(homeSnapshots.entries, k)
					break
				}
			}
			if len(homeSnapshots.entries) >= 16 {
				homeSnapshots.Unlock()
				return page
			}
		}
		entry = &homeSnapshot{}
		homeSnapshots.entries[key] = entry
	}
	first := entry.updated.IsZero()
	refreshInterval := 10 * time.Minute
	if entry.failed {
		refreshInterval = 15 * time.Second
	}
	if !entry.loading && (first || time.Since(entry.updated) > refreshInterval) {
		entry.loading = true
		entry.done = make(chan struct{})
		go func() {
			text := readHomeSnapshot(content, baseURL, service.FetchWebpageText)
			homeSnapshots.Lock()
			if text != "" {
				entry.text = text
			}
			entry.failed = text == ""
			entry.updated = time.Now()
			entry.loading = false
			close(entry.done)
			homeSnapshots.Unlock()
		}()
	}
	done := entry.done
	homeSnapshots.Unlock()
	if first && done != nil {
		timer := time.NewTimer(3500 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
		}
	}
	homeSnapshots.Lock()
	text := entry.text
	homeSnapshots.Unlock()
	if text == "" {
		return page
	}
	tokenizer := xhtml.NewTokenizer(strings.NewReader(page))
	offset := 0
	for {
		kind := tokenizer.Next()
		if kind == xhtml.ErrorToken {
			return page
		}
		offset += len(tokenizer.Raw())
		if kind != xhtml.StartTagToken {
			continue
		}
		token := tokenizer.Token()
		if token.DataAtom != atom.Div {
			continue
		}
		for _, attr := range token.Attr {
			if attr.Key == "id" && attr.Val == "root" {
				return page[:offset] + `<noscript><main data-homepage-snapshot><pre style="white-space:pre-wrap;overflow-wrap:anywhere">` + html.EscapeString(text) + `</pre></main></noscript>` + page[offset:]
			}
		}
	}
}

func readHomeSnapshot(content, baseURL string, fetch func(*http.Request) (*http.Response, error)) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	base, _ := url.Parse(baseURL)
	targets := []string{}
	if u, err := url.Parse(content); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		targets = append(targets, content)
		content = ""
	} else {
		tokenizer := xhtml.NewTokenizer(strings.NewReader(content))
		for tokenizer.Next() != xhtml.ErrorToken && len(targets) < 3 {
			token := tokenizer.Token()
			if token.DataAtom != atom.Iframe {
				continue
			}
			for _, attr := range token.Attr {
				if attr.Key == "src" {
					targets = append(targets, attr.Val)
				}
			}
		}
	}
	for _, raw := range targets {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if base != nil {
			u = base.ResolveReference(u)
		}
		// A homepage pointing back to its SPA shell must not recurse.
		if base != nil && strings.EqualFold(u.Host, base.Host) && (u.Path == "" || u.Path == "/") {
			continue
		}
		if err := service.ValidatePublicWebpageURL(u.String()); err != nil {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "NewAPI-Homepage/1.0")
		req.Header.Set("X-New-API-Homepage-Snapshot", "1")
		resp, err := fetch(req)
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK || len(body) > 1<<20 {
			continue
		}
		content += "\n" + string(body)
	}
	if strings.TrimSpace(content) == "" {
		return ""
	}
	text, _, jsShell := service.ExtractWebpageMarkdown(content)
	// The reader's diagnostic is useful to its API callers, but is not
	// homepage content and must not replace a successful cached snapshot.
	if text == "The page contains no readable text." || (jsShell && strings.HasPrefix(text, "The page contains no readable text.\n\n> ")) {
		return ""
	}
	runes := []rune(text)
	if len(runes) > 32000 {
		text = string(runes[:32000])
	}
	return text
}
