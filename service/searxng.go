package service

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// SearchResult is one hit of the search engine.
type SearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

const searchBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// SearchOnline queries the configured SearXNG instance and returns structured hits.
// If SearXNG returns zero hits or fails transiently (for instance, when an upstream
// engine rate-limits or returns only infoboxes for queries like "wikipedia"),
// it automatically retries with relaxed parameters and falls back to built-in
// public Wikipedia / DuckDuckGo HTML lookup so callers never get empty results
// on well-known queries.
func SearchOnline(query string, maxResults int) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("search query is empty")
	}
	setting := operation_setting.GetOnlineSearchSetting()
	if maxResults <= 0 {
		maxResults = 5
	}
	if maxResults > 10 {
		maxResults = 10
	}
	if max := setting.MaxSearches; max > 0 && maxResults > max {
		maxResults = max
	}

	base := strings.TrimSpace(setting.SearXNGURL)
	var searxErr error
	if base != "" {
		// Attempt 1: auto-language query (respects Turkish/non-English & Wikipedia better)
		results, err := querySearXNG(base, query, maxResults, "", "")
		if err == nil && len(results) > 0 {
			return results, nil
		}
		if err != nil {
			searxErr = err
		}

		// Attempt 2: explicit language=all + general category
		results, err = querySearXNG(base, query, maxResults, "all", "general")
		if err == nil && len(results) > 0 {
			return results, nil
		}
		if err != nil && searxErr == nil {
			searxErr = err
		}
	}

	// Resilient built-in fallback when SearXNG returned 0 hits or errored
	if fallback := searchBuiltInFallback(query, maxResults); len(fallback) > 0 {
		return fallback, nil
	}

	if base == "" {
		return nil, fmt.Errorf("searxng url is not configured")
	}
	if searxErr != nil {
		return nil, searxErr
	}
	return nil, nil
}

// SearchImages queries the SearXNG instance with the image category and
// returns the structured hits for a vision assistant picking reference images.
func SearchImages(query string, maxResults int) ([]SearchResult, error) {
	setting := operation_setting.GetOnlineSearchSetting()
	base := strings.TrimSpace(setting.SearXNGURL)
	if base == "" {
		return nil, fmt.Errorf("searxng url is not configured")
	}
	if maxResults <= 0 {
		maxResults = 5
	}
	if maxResults > 10 {
		maxResults = 10
	}
	if max := setting.MaxSearches; max > 0 && maxResults > max {
		maxResults = max
	}
	return querySearXNG(base, strings.TrimSpace(query), maxResults, "all", "images")
}

func querySearXNG(base, query string, maxResults int, language, categories string) ([]SearchResult, error) {
	endpoint := strings.TrimRight(base, "/") + "/search"
	params := url.Values{}
	params.Set("q", query)
	params.Set("format", "json")
	if language != "" {
		params.Set("language", language)
	}
	if categories != "" {
		params.Set("categories", categories)
	}
	reqURL := endpoint + "?" + params.Encode()
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,tr;q=0.8")
	req.Header.Set("User-Agent", searchBrowserUA)
	return doSearXNGRequest(req, maxResults)
}

func doSearXNGRequest(req *http.Request, maxResults int) ([]SearchResult, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("searxng returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Results   []SearchResult `json:"results"`
		Infoboxes []struct {
			Infobox string `json:"infobox"`
			Content string `json:"content"`
			URLs    []struct {
				Title string `json:"title"`
				URL   string `json:"url"`
			} `json:"urls"`
		} `json:"infoboxes"`
	}
	if err := common.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	out := make([]SearchResult, 0, maxResults)
	seen := make(map[string]bool)

	for _, r := range parsed.Results {
		u := strings.TrimSpace(r.URL)
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, SearchResult{
			Title:   strings.TrimSpace(r.Title),
			URL:     u,
			Content: strings.TrimSpace(r.Content),
		})
		if len(out) >= maxResults {
			return out, nil
		}
	}

	// Include SearXNG infobox hits (frequently emitted for Wikipedia/entity queries)
	for _, box := range parsed.Infoboxes {
		boxURL := ""
		for _, link := range box.URLs {
			if strings.TrimSpace(link.URL) != "" {
				boxURL = strings.TrimSpace(link.URL)
				break
			}
		}
		if boxURL == "" || seen[boxURL] {
			continue
		}
		seen[boxURL] = true
		out = append(out, SearchResult{
			Title:   strings.TrimSpace(box.Infobox),
			URL:     boxURL,
			Content: strings.TrimSpace(box.Content),
		})
		if len(out) >= maxResults {
			break
		}
	}

	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

var (
	ddgLinkRe    = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__a[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	ddgSnippetRe = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</a>|<div[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</div>`)
	ddgTagRe     = regexp.MustCompile(`(?is)<[^>]+>`)
)

func searchBuiltInFallback(query string, maxResults int) []SearchResult {
	out := make([]SearchResult, 0, maxResults)
	seen := make(map[string]bool)

	// 1. DuckDuckGo HTML fallback (broad web coverage)
	for _, hit := range searchDuckDuckGoHTML(query, maxResults) {
		if hit.URL == "" || seen[hit.URL] {
			continue
		}
		seen[hit.URL] = true
		out = append(out, hit)
		if len(out) >= maxResults {
			return out
		}
	}

	// 2. Wikipedia OpenSearch API fallback (guarantees Wikipedia & encyclopedic queries)
	for _, hit := range searchWikipediaAPI(query, maxResults-len(out)) {
		if hit.URL == "" || seen[hit.URL] {
			continue
		}
		seen[hit.URL] = true
		out = append(out, hit)
		if len(out) >= maxResults {
			return out
		}
	}
	return out
}

func searchDuckDuckGoHTML(query string, limit int) []SearchResult {
	if limit <= 0 {
		return nil
	}
	u := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", searchBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil
	}
	htmlStr := string(raw)
	links := ddgLinkRe.FindAllStringSubmatch(htmlStr, limit)
	snippets := ddgSnippetRe.FindAllStringSubmatch(htmlStr, limit)

	results := make([]SearchResult, 0, len(links))
	for i, m := range links {
		rawHref := html.UnescapeString(strings.TrimSpace(m[1]))
		finalURL := unwrapDDGRedirect(rawHref)
		title := strings.TrimSpace(html.UnescapeString(ddgTagRe.ReplaceAllString(m[2], "")))
		snippet := ""
		if i < len(snippets) {
			s := snippets[i][1]
			if s == "" {
				s = snippets[i][2]
			}
			snippet = strings.TrimSpace(html.UnescapeString(ddgTagRe.ReplaceAllString(s, "")))
		}
		if finalURL == "" || title == "" {
			continue
		}
		results = append(results, SearchResult{
			Title:   title,
			URL:     finalURL,
			Content: snippet,
		})
	}
	return results
}

func unwrapDDGRedirect(raw string) string {
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	parsed, err := url.Parse(raw)
	if err == nil && strings.Contains(parsed.Host, "duckduckgo.com") {
		if uddg := parsed.Query().Get("uddg"); uddg != "" {
			return uddg
		}
	}
	return raw
}

func searchWikipediaAPI(query string, limit int) []SearchResult {
	if limit <= 0 {
		return nil
	}
	u := fmt.Sprintf(
		"https://en.wikipedia.org/w/api.php?action=opensearch&format=json&limit=%d&search=%s",
		limit,
		url.QueryEscape(query),
	)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", searchBrowserUA)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil
	}
	// OpenSearch returns [query, [titles], [descriptions], [urls]]
	var rawTuple []any
	if err := common.Unmarshal(body, &rawTuple); err != nil || len(rawTuple) < 4 {
		return nil
	}
	titles, _ := rawTuple[1].([]any)
	descs, _ := rawTuple[2].([]any)
	urls, _ := rawTuple[3].([]any)
	results := make([]SearchResult, 0, len(titles))
	for i := 0; i < len(titles) && i < len(urls) && len(results) < limit; i++ {
		title, _ := titles[i].(string)
		link, _ := urls[i].(string)
		desc := ""
		if i < len(descs) {
			desc, _ = descs[i].(string)
		}
		if strings.TrimSpace(link) == "" {
			continue
		}
		if strings.TrimSpace(desc) == "" {
			desc = "Wikipedia article for " + title
		}
		results = append(results, SearchResult{
			Title:   strings.TrimSpace(title),
			URL:     strings.TrimSpace(link),
			Content: strings.TrimSpace(desc),
		})
	}
	return results
}

// RunOnlineSearch renders the hits as the compact text block injected into the
// conversation of the :online models.
func RunOnlineSearch(query string, maxResults int) (string, int, error) {
	results, err := SearchOnline(query, maxResults)
	if err != nil {
		return "", 0, err
	}
	if len(results) == 0 {
		return "", 0, nil
	}
	var sb strings.Builder
	for i, r := range results {
		fmt.Fprintf(&sb, "[%d] %s\n%s\n%s\n\n", i+1, r.Title, r.URL, r.Content)
	}
	return sb.String(), len(results), nil
}
