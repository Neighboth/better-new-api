package operation_setting

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

// AnonymousAPISetting configures the keyless relay lane. When Enabled is true,
// requests without an API key may call only the selected models from the
// configured IP rate limits (minute/hour/day).
type AnonymousAPISetting struct {
	Enabled     bool `json:"enabled"`
	MinuteLimit int  `json:"minute_limit"`
	HourLimit   int  `json:"hour_limit"`
	DayLimit    int  `json:"day_limit"`
	// Models is a JSON array of model names, e.g. ["gpt-4o-mini","deepseek-chat"].
	Models string `json:"models"`
}

var anonymousAPISetting = AnonymousAPISetting{
	Enabled:     false,
	MinuteLimit: 10,
	HourLimit:   100,
	DayLimit:    500,
	Models:      "[]",
}

func init() {
	config.GlobalConfig.Register("anonymous_api_setting", &anonymousAPISetting)
}

func GetAnonymousAPISetting() *AnonymousAPISetting {
	return &anonymousAPISetting
}

// ModelList parses Models as a JSON array. A comma/newline separated value is
// accepted as a fallback so a manually edited option never disables the lane.
func (s *AnonymousAPISetting) ModelList() []string {
	if s == nil {
		return nil
	}
	raw := strings.TrimSpace(s.Models)
	if raw == "" {
		return nil
	}
	var list []string
	if common.UnmarshalJsonStr(raw, &list) == nil {
		out := make([]string, 0, len(list))
		seen := map[string]bool{}
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item == "" || seen[item] {
				continue
			}
			seen[item] = true
			out = append(out, item)
		}
		return out
	}
	out := make([]string, 0)
	seen := map[string]bool{}
	for _, item := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	}) {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func (s *AnonymousAPISetting) AllowsModel(name string) bool {
	if s == nil || !s.Enabled {
		return false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, allowed := range s.ModelList() {
		if allowed == name {
			return true
		}
	}
	return false
}
