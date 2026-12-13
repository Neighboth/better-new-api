package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type wikiSearchTransport struct{ calls int }

func (f *wikiSearchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls++
	body := `["fixture",["Topic"],["Summary"],["https://article.example/"]]`
	if req.URL.Hostname() != "en.wikipedia.org" || req.URL.Query().Get("search") != "fixture" {
		return &http.Response{StatusCode: 400, Body: http.NoBody}, nil
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestOnlineSearchPlaygroundAndModelTagShareSelectedEngine(t *testing.T) {
	search, pg := operation_setting.GetOnlineSearchSetting(), operation_setting.GetPlaygroundSetting()
	old, enabled, transport := *search, pg.WebSearchPlaygroundEnabled, http.DefaultTransport
	t.Cleanup(func() { *search = old; pg.WebSearchPlaygroundEnabled = enabled; http.DefaultTransport = transport })
	*search = operation_setting.OnlineSearchSetting{Engine: "wikipedia"}
	pg.WebSearchPlaygroundEnabled = true
	fixture := &wikiSearchTransport{}
	http.DefaultTransport = fixture
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/pg/web-search", strings.NewReader(`{"query":"fixture"}`))
	PlaygroundWebSearch(ctx)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "https://article.example/")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"messages":[{"role":"user","content":"fixture"}]}`))
	req := &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "user", Content: "fixture"}}}
	require.NoError(t, applyOnlineSearch(c, &relaycommon.RelayInfo{Request: req}, "fixture"))
	require.Len(t, req.Messages, 2)
	assert.Contains(t, req.Messages[0].StringContent(), "https://article.example/")
	assert.Equal(t, 2, fixture.calls)
}
