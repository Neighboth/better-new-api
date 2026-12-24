package service

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchImagesRequiresURL(t *testing.T) {
	prev := operation_setting.GetOnlineSearchSetting().SearXNGURL
	operation_setting.GetOnlineSearchSetting().SearXNGURL = ""
	defer func() { operation_setting.GetOnlineSearchSetting().SearXNGURL = prev }()
	_, err := SearchImages("hello", 5)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "searxng")
}

func TestSearchOnlineStopsAtFirst429WithoutFallback(t *testing.T) {
	settings := operation_setting.GetOnlineSearchSetting()
	old, previous, limits := *settings, http.DefaultTransport, searchLimits
	t.Cleanup(func() { *settings = old; http.DefaultTransport = previous; searchLimits = limits })
	searchLimits = &webRequestLimits{hosts: make(map[string]*webHostState)}
	*settings = operation_setting.OnlineSearchSetting{SearXNGURL: "https://search.example"}
	var calls []string
	http.DefaultTransport = webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Hostname())
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"180"}}, Body: io.NopCloser(strings.NewReader("limited"))}, nil
	})
	_, err := SearchOnline("fixture", 3)
	var limited *WebRateLimitError
	require.ErrorAs(t, err, &limited)
	_, err = SearchImages("fixture", 3)
	require.ErrorAs(t, err, &limited)
	assert.Equal(t, []string{"search.example"}, calls)
}

func TestSearchOnlineUsesOnlySelectedEngineIncludingLiveSupport(t *testing.T) {
	search, playground := operation_setting.GetOnlineSearchSetting(), operation_setting.GetPlaygroundSetting()
	old, live, transport := *search, playground.WebSearchLiveEnabled, http.DefaultTransport
	t.Cleanup(func() { *search = old; playground.WebSearchLiveEnabled = live; http.DefaultTransport = transport })
	playground.WebSearchLiveEnabled = true
	for _, tc := range []struct{ engine, host, body string }{
		{"wikipedia", "en.wikipedia.org", `["fixture",["Article"],["Summary"],["https://result.example/"]]`},
		{"duckduckgo", "html.duckduckgo.com", `<a class="result__a" href="https://result.example/">Article</a><a class="result__snippet">Summary</a>`},
		{"searxng", "internal.example", `{"results":[{"title":"Article","url":"https://result.example/","content":"Summary","img_src":"https://result.example/one.png"},{"url":"https://other.example"}]}`},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			*search = operation_setting.OnlineSearchSetting{Engine: tc.engine, MaxSearches: 1}
			if tc.engine == "searxng" {
				search.SearXNGURL = "https://internal.example"
			}
			calls := 0
			http.DefaultTransport = webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				assert.Equal(t, tc.host, r.URL.Hostname())
				if tc.engine == "wikipedia" {
					assert.Equal(t, "fixture", r.URL.Query().Get("search"))
					assert.Equal(t, "1", r.URL.Query().Get("limit"))
				} else {
					assert.Equal(t, "fixture", r.URL.Query().Get("q"))
				}
				if tc.engine == "duckduckgo" {
					assert.Contains(t, r.Header.Get("User-Agent"), "Mozilla/5.0")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			got := ExecuteLiveSupportTool(nil, "web_search", `{"query":"fixture"}`)
			assert.Contains(t, got, "Article\nhttps://result.example/\nSummary")
			assert.NotContains(t, got, "other.example")
			images, err := SearchImages("fixture", 10)
			if tc.engine == "searxng" {
				require.NoError(t, err)
				require.Len(t, images, 1)
				assert.Equal(t, "https://result.example/one.png", images[0].URL)
				assert.Equal(t, 2, calls)
			} else {
				require.Error(t, err)
				assert.Equal(t, 1, calls)
			}
			search.Engine = "disabled"
			assert.False(t, LiveSupportWebSearchEnabled())
			_, err = SearchOnline("fixture", 3)
			require.Error(t, err)
		})
	}
}

func TestSearXNGSendsConfiguredEnginesAndAcceptsSearchSuffix(t *testing.T) {
	settings := operation_setting.GetOnlineSearchSetting()
	old, transport := *settings, http.DefaultTransport
	t.Cleanup(func() { *settings = old; http.DefaultTransport = transport })
	*settings = operation_setting.OnlineSearchSetting{Engine: "searxng", SearXNGURL: "https://search.example.com/search/", SearXNGEngines: "bing,yahoo", MaxSearches: 3}
	var gotQuery string
	http.DefaultTransport = webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "/search", r.URL.Path)
		gotQuery = r.URL.RawQuery
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"results":[{"title":"Article","url":"https://result.example/","content":"Summary"}]}`)),
		}, nil
	})
	results, err := SearchOnline("fixture", 3)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Contains(t, gotQuery, "engines=bing%2Cyahoo")
	assert.Contains(t, gotQuery, "format=json")
}

func TestSearXNGReportsUnresponsiveEnginesInsteadOfSilentEmptyResults(t *testing.T) {
	settings := operation_setting.GetOnlineSearchSetting()
	old, transport := *settings, http.DefaultTransport
	t.Cleanup(func() { *settings = old; http.DefaultTransport = transport })
	*settings = operation_setting.OnlineSearchSetting{Engine: "searxng", SearXNGURL: "https://search.example", SearXNGEngines: "bing,yahoo", MaxSearches: 3}
	http.DefaultTransport = webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"query":"fixture","results":[],"unresponsive_engines":[["bing","timeout"],["yahoo","CAPTCHA"]]}`)),
		}, nil
	})
	results, err := SearchOnline("fixture", 3)
	assert.Nil(t, results)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bing: timeout")
	assert.Contains(t, err.Error(), "yahoo: CAPTCHA")
}

func TestSearXNGSkipsWikipediaMainPagesAndDuplicateURLs(t *testing.T) {
	settings := operation_setting.GetOnlineSearchSetting()
	old, transport := *settings, http.DefaultTransport
	t.Cleanup(func() { *settings = old; http.DefaultTransport = transport })
	*settings = operation_setting.OnlineSearchSetting{Engine: "searxng", SearXNGURL: "https://search.example", MaxSearches: 5}
	http.DefaultTransport = webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body: io.NopCloser(strings.NewReader(`{"results":[
				{"title":"Wikipedia, the free encyclopedia","url":"https://en.wikipedia.org/wiki/Main_Page","content":"Portal"},
				{"title":"Vikipedi, özgür ansiklopedi","url":"https://tr.wikipedia.org/wiki/Anasayfa","content":"Portal"},
				{"title":"Wikipedia","url":"https://www.wikipedia.org/","content":"Portal"},
				{"title":"Random facts","url":"https://en.wikipedia.org/wiki/Random_facts","content":"Useful"},
				{"title":"Random facts duplicate","url":"https://en.wikipedia.org/wiki/Random_facts#History","content":"Duplicate"},
				{"title":"Another source","url":"https://example.org/story","content":"Other"}
			]}`)),
		}, nil
	})
	results, err := SearchOnline("rastgele ilginç bilgiler", 5)
	require.NoError(t, err)
	require.Len(t, results, 2)
	assert.Equal(t, "https://en.wikipedia.org/wiki/Random_facts", results[0].URL)
	assert.Equal(t, "https://example.org/story", results[1].URL)
}

func TestSearchOnlineWithSettingUsesUnsavedDraftWithoutChangingRuntimeSettings(t *testing.T) {
	settings := operation_setting.GetOnlineSearchSetting()
	previous, transport := *settings, http.DefaultTransport
	t.Cleanup(func() { *settings = previous; http.DefaultTransport = transport })
	*settings = operation_setting.OnlineSearchSetting{Engine: "disabled"}
	http.DefaultTransport = webpageRenderTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "en.wikipedia.org", r.URL.Hostname())
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`["fixture",["Article"],["Summary"],["https://result.example/"]]`)),
		}, nil
	})
	results, err := SearchOnlineWithSetting("fixture", 3, operation_setting.OnlineSearchSetting{
		Engine: "wikipedia", MaxSearches: 3,
	})
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "disabled", settings.Engine)
}
