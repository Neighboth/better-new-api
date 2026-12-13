package service

import (
	"errors"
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

var searchSlots = make(chan struct{}, 8)
var searchLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}

// A query is only disclosed to the selected engine. No fallback or automatic retry.
func SearchOnline(query string, maxResults int) ([]SearchResult, error) {
	return searchSelectedEngine(query, maxResults, false)
}

func SearchImages(query string, maxResults int) ([]SearchResult, error) {
	return searchSelectedEngine(query, maxResults, true)
}

func searchSelectedEngine(query string, maxResults int, images bool) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("search query is empty")
	}
	setting := *operation_setting.GetOnlineSearchSetting()
	if images && !setting.SupportsImages() {
		return nil, errors.New("image search requires a configured searxng engine")
	}
	if !setting.Configured() {
		return nil, errors.New("web search is not configured")
	}
	if len(query) > 4096 {
		return nil, errors.New("search query is too long")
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

	select {
	case searchSlots <- struct{}{}:
		defer func() { <-searchSlots }()
	default:
		return nil, ErrWebRequestCapacity
	}
	switch setting.Engine {
	case "wikipedia":
		return searchWikipediaAPI(query, maxResults)
	case "duckduckgo":
		return searchDuckDuckGoHTML(query, maxResults)
	default:
		return querySearXNG(strings.TrimSpace(setting.SearXNGURL), query, maxResults, images)
	}
}

func querySearXNG(base, query string, maxResults int, images bool) ([]SearchResult, error) {
	endpoint := strings.TrimRight(base, "/") + "/search"
	params := url.Values{}
	params.Set("q", query)
	params.Set("format", "json")
	if images {
		params.Set("language", "all")
		params.Set("categories", "images")
	}
	reqURL := endpoint + "?" + params.Encode()
	body, err := searchResponse(reqURL, "application/json", 2<<20)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Results []struct {
			SearchResult
			Image string `json:"img_src"`
		} `json:"results"`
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
		if images && strings.TrimSpace(r.Image) != "" {
			u = strings.TrimSpace(r.Image)
		}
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
	if images {
		return out, nil
	}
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

func searchResponse(endpoint, accept string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil || req.URL.User != nil || req.URL.Hostname() == "" || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		return nil, errors.New("invalid search endpoint")
	}
	req.Header.Set("User-Agent", "NewAPIWebSearch/1.0 (+https://github.com/QuantumNous/new-api)")
	req.Header.Set("Accept", accept)
	client := &http.Client{Transport: http.DefaultTransport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := searchLimits.get(client, req)
	if err != nil {
		var limited *WebRateLimitError
		if errors.As(err, &limited) {
			return nil, limited
		}
		if errors.Is(err, ErrWebRequestCapacity) {
			return nil, ErrWebRequestCapacity
		}
		return nil, errors.New("search request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search returned status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		return nil, errors.New("invalid or oversized search response")
	}
	return data, nil
}

func searchDuckDuckGoHTML(query string, limit int) ([]SearchResult, error) {
	u := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	raw, err := searchResponse(u, "text/html,application/xhtml+xml", 512*1024)
	if err != nil {
		return nil, err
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
	return results, nil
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

func searchWikipediaAPI(query string, limit int) ([]SearchResult, error) {
	u := fmt.Sprintf(
		"https://en.wikipedia.org/w/api.php?action=opensearch&format=json&limit=%d&search=%s",
		limit,
		url.QueryEscape(query),
	)
	body, err := searchResponse(u, "application/json", 256*1024)
	if err != nil {
		return nil, err
	}
	// OpenSearch returns [query, [titles], [descriptions], [urls]]
	var rawTuple []any
	if err := common.Unmarshal(body, &rawTuple); err != nil || len(rawTuple) < 4 {
		return nil, errors.New("invalid Wikipedia response")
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
	return results, nil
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
