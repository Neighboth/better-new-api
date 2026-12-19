package operation_setting

import (
	"github.com/QuantumNous/new-api/setting/config"
	"strings"
)

type OnlineSearchSetting struct {
	Engine         string  `json:"engine"`
	SearXNGURL     string  `json:"searxng_url"`
	SearXNGEngines string  `json:"searxng_engines"`
	PricePerSearch float64 `json:"price_per_search"`
	MaxSearches    int     `json:"max_searches"`
}

// bing and yahoo stay reachable on shared SearXNG instances where the default
// google/brave/duckduckgo pool is frequently suspended or CAPTCHA-gated.
const defaultSearXNGEngines = "bing,yahoo"

var onlineSearchSetting = OnlineSearchSetting{
	Engine:         "searxng",
	SearXNGURL:     "",
	SearXNGEngines: defaultSearXNGEngines,
	PricePerSearch: 0,
	MaxSearches:    10,
}

func init() {
	config.GlobalConfig.Register("online_search_setting", &onlineSearchSetting)
}

func GetOnlineSearchSetting() *OnlineSearchSetting {
	return &onlineSearchSetting
}

func (s *OnlineSearchSetting) Configured() bool {
	if s == nil {
		return false
	}
	switch s.Engine {
	case "", "searxng":
		return strings.TrimSpace(s.SearXNGURL) != ""
	case "wikipedia", "duckduckgo":
		return true
	default:
		return false
	}
}

func (s *OnlineSearchSetting) SupportsImages() bool {
	return s.Configured() && (s.Engine == "" || s.Engine == "searxng")
}
