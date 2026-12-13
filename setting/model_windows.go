package setting

import (
	"crypto/sha256"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
)

type ModelSelector struct {
	Models  []string `json:"models"`
	Regex   string   `json:"regex"`
	pattern *regexp.Regexp
}

func (s *ModelSelector) Compile() error {
	if len(s.Models) > 256 || len(s.Regex) > 512 || (len(s.Models) == 0 && strings.TrimSpace(s.Regex) == "") {
		return fmt.Errorf("select models or enter a regular expression")
	}
	for _, m := range s.Models {
		if m == "" || len(m) > 512 || strings.TrimSpace(m) != m {
			return fmt.Errorf("invalid model ID")
		}
	}
	if s.Regex != "" {
		pattern, err := regexp.Compile(s.Regex)
		if err != nil {
			return err
		}
		s.pattern = pattern
	}
	return nil
}

func (s ModelSelector) Matches(name string) bool {
	return name != "" && (slices.Contains(s.Models, name) || (s.pattern != nil && s.pattern.MatchString(name)))
}

type WindowLimits struct {
	Seconds  int64 `json:"seconds"`
	Requests int64 `json:"requests"`
	Input    int64 `json:"input"`
	Output   int64 `json:"output"`
	Total    int64 `json:"total"`
}

type ModelWindowRule struct {
	ModelSelector
	WindowLimits
	Group string `json:"group"`
	ID    string `json:"-"`
}

var modelWindows atomic.Pointer[[]ModelWindowRule]

func ParseModelWindows(raw string) ([]ModelWindowRule, error) {
	var rules []ModelWindowRule
	if len(raw) > 60000 || common.UnmarshalJsonStr(raw, &rules) != nil || rules == nil || len(rules) > 128 {
		return nil, fmt.Errorf("invalid model window rules")
	}
	seen := make(map[string]bool)
	for i := range rules {
		r := &rules[i]
		if r.Group == "" || len(r.Group) > 128 || r.Group != strings.TrimSpace(r.Group) || r.Seconds < 1 || r.Seconds > 31536000 ||
			min(r.Requests, r.Input, r.Output, r.Total) < 0 || max(r.Requests, r.Input, r.Output, r.Total) > math.MaxInt32 ||
			max(r.Requests, r.Input, r.Output, r.Total) == 0 {
			return nil, fmt.Errorf("invalid group, window or threshold in rule %d", i+1)
		}
		if err := r.Compile(); err != nil {
			return nil, fmt.Errorf("rule %d: %w", i+1, err)
		}
		slices.Sort(r.Models)
		r.Models = slices.Compact(r.Models)
		// Editing a threshold or reordering rules must not replenish usage.
		identity, err := common.Marshal([]any{r.Group, r.Models, r.Regex, r.Seconds})
		if err != nil {
			return nil, err
		}
		r.ID = fmt.Sprintf("%x", sha256.Sum256(identity))
		if seen[r.ID] {
			return nil, fmt.Errorf("duplicate model window in rule %d", i+1)
		}
		seen[r.ID] = true
	}
	slices.SortFunc(rules, func(a, b ModelWindowRule) int { return strings.Compare(a.ID, b.ID) })
	return rules, nil
}

func SetModelWindows(raw string) error {
	rules, err := ParseModelWindows(raw)
	if err == nil {
		modelWindows.Store(&rules)
	}
	return err
}

func ModelWindowsFor(group, name string) []ModelWindowRule {
	var matches []ModelWindowRule
	if rules := modelWindows.Load(); rules != nil {
		for _, r := range *rules {
			if r.Group == group && r.Matches(name) {
				matches = append(matches, r)
			}
		}
	}
	return matches
}
