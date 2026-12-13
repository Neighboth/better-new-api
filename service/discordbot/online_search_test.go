package discordbot

import (
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOnlineSearchDiscordHonorsSurfaceAndEngine(t *testing.T) {
	search, pg := operation_setting.GetOnlineSearchSetting(), operation_setting.GetPlaygroundSetting()
	old, enabled := *search, pg.WebSearchDiscordEnabled
	t.Cleanup(func() { *search = old; pg.WebSearchDiscordEnabled = enabled })
	pg.WebSearchDiscordEnabled = true
	*search = operation_setting.OnlineSearchSetting{Engine: "wikipedia"}
	assert.True(t, searchEnabledForDiscord())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "fixture", r.URL.Query().Get("q"))
		_, _ = w.Write([]byte(`{"results":[{"url":"https://result.example/","title":"Topic"}]}`))
	}))
	t.Cleanup(server.Close)
	search.Engine, search.SearXNGURL = "searxng", server.URL
	const args = `{"query":"fixture"}`
	assert.Contains(t, executeWebSearchTool(args), "https://result.example/")
	search.Engine = "disabled"
	assert.Contains(t, executeWebSearchTool(args), "disabled")
	search.Engine = "wikipedia"
	pg.WebSearchDiscordEnabled = false
	assert.False(t, searchEnabledForDiscord())
}
