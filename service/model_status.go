package service

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const (
	officialStatusMaxBodyBytes = 2 << 20
	officialStatusCacheTTL     = 5 * time.Minute
)

type OfficialStatusProvider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	BaseURL string `json:"base_url"`
}

type OfficialStatusComponent struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Description    string   `json:"description,omitempty"`
	Status         string   `json:"status,omitempty"`
	Uptime         *float64 `json:"uptime,omitempty"`
	availableSince int64
}

type OfficialStatusPoint struct {
	Ts           int64    `json:"ts"`
	Availability *float64 `json:"availability"`
	Status       string   `json:"status,omitempty"`
}

type OfficialStatusResult struct {
	ProviderID        string                `json:"provider_id"`
	ProviderName      string                `json:"provider_name"`
	ComponentID       string                `json:"component_id"`
	ComponentName     string                `json:"component_name"`
	CurrentStatus     string                `json:"current_status"`
	PublishedUptime   *float64              `json:"published_uptime,omitempty"`
	MetricType        string                `json:"metric_type"`
	AvailabilityBasis string                `json:"availability_basis"`
	Series            []OfficialStatusPoint `json:"series"`
}

type statusInterval struct {
	start int64
	end   int64
}

type statusHistory struct {
	incidents []statusInterval
	unknown   []statusInterval
	since     int64
}

type statusCacheEntry struct {
	body      []byte
	expiresAt time.Time
}

var (
	officialStatusProviders = []OfficialStatusProvider{
		{ID: "deepseek", Name: "DeepSeek Status", Kind: "flashduty", BaseURL: "https://status.deepseek.com"},
		{ID: "claude", Name: "Anthropic / Claude Status", Kind: "statuspage", BaseURL: "https://status.claude.com"},
		{ID: "openai", Name: "OpenAI Status", Kind: "statuspage", BaseURL: "https://status.openai.com"},
		{ID: "deepgram", Name: "Deepgram Status", Kind: "statuspage", BaseURL: "https://status.deepgram.com"},
		{ID: "mistral", Name: "Mistral AI Status", Kind: "statuspage", BaseURL: "https://status.mistral.ai"},
		{ID: "cohere", Name: "Cohere Status", Kind: "statuspage", BaseURL: "https://status.cohere.com"},
		{ID: "fireworks", Name: "Fireworks AI Status", Kind: "statuspage", BaseURL: "https://status.fireworks.ai"},
	}
	officialStatusCacheMu    sync.Mutex
	officialStatusCache      = map[string]statusCacheEntry{}
	statusComponentIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	statusRSCChunkPattern    = regexp.MustCompile(`self\.__next_f\.push\(\[1,"((?:[^"\\]|\\.)*)"\]\)`)
)

func OfficialStatusCatalog() []OfficialStatusProvider {
	result := make([]OfficialStatusProvider, len(officialStatusProviders))
	copy(result, officialStatusProviders)
	return result
}

func officialStatusProvider(id string) (OfficialStatusProvider, bool) {
	for _, provider := range officialStatusProviders {
		if provider.ID == id {
			return provider, true
		}
	}
	return OfficialStatusProvider{}, false
}

func ValidateOfficialStatusSelection(providerID, componentID string) error {
	providerID = strings.TrimSpace(providerID)
	componentID = strings.TrimSpace(componentID)
	if providerID == "" && componentID == "" {
		return nil
	}
	provider, ok := officialStatusProvider(providerID)
	if !ok {
		return fmt.Errorf("unknown status provider")
	}
	if componentID == "" {
		return fmt.Errorf("status component is required")
	}
	if !statusComponentIDPattern.MatchString(componentID) {
		return fmt.Errorf("invalid status component")
	}
	if provider.Kind != "statuspage" && provider.Kind != "flashduty" {
		return fmt.Errorf("unsupported status provider")
	}
	return nil
}

func GetOfficialStatusComponents(ctx context.Context, providerID string) ([]OfficialStatusComponent, error) {
	provider, ok := officialStatusProvider(providerID)
	if !ok {
		return nil, fmt.Errorf("unknown status provider")
	}
	switch provider.Kind {
	case "statuspage":
		body, _, err := fetchOfficialStatusURL(ctx, provider.BaseURL+"/api/v2/summary.json")
		if err != nil {
			return nil, err
		}
		return parseStatuspageComponents(body)
	case "flashduty":
		body, _, err := fetchOfficialStatusURL(ctx, provider.BaseURL+"/")
		if err != nil {
			return nil, err
		}
		return parseFlashdutyComponents(body)
	default:
		return nil, fmt.Errorf("unsupported status provider")
	}
}

func GetOfficialStatus(ctx context.Context, providerID, componentID string, hours int) (OfficialStatusResult, error) {
	if err := ValidateOfficialStatusSelection(providerID, componentID); err != nil {
		return OfficialStatusResult{}, err
	}
	provider, _ := officialStatusProvider(providerID)
	hours = min(max(hours, 1), 168)

	components, err := GetOfficialStatusComponents(ctx, providerID)
	if err != nil {
		return OfficialStatusResult{}, err
	}
	var component OfficialStatusComponent
	for _, candidate := range components {
		if candidate.ID == componentID {
			component = candidate
			break
		}
	}
	if component.ID == "" {
		return OfficialStatusResult{}, fmt.Errorf("status component is not published by provider")
	}

	var history statusHistory
	var observedAt int64
	switch provider.Kind {
	case "statuspage":
		body, observed, fetchErr := fetchOfficialStatusURL(ctx, provider.BaseURL+"/api/v2/incidents.json")
		if fetchErr != nil {
			return OfficialStatusResult{}, fetchErr
		}
		observedAt = observed
		history, err = parseStatuspageIncidents(body, componentID)
		if err != nil {
			return OfficialStatusResult{}, err
		}
	case "flashduty":
		body, observed, fetchErr := fetchOfficialStatusURL(ctx, provider.BaseURL+"/")
		if fetchErr != nil {
			return OfficialStatusResult{}, fetchErr
		}
		observedAt = observed
		history.incidents, err = parseFlashdutyImpacts(body, componentID)
		if err != nil {
			return OfficialStatusResult{}, err
		}
	}

	currentHour := observedAt / 3600 * 3600
	start := currentHour - int64(hours-1)*3600
	series := make([]OfficialStatusPoint, 0, hours)
	for hour := start; hour <= currentHour; hour += 3600 {
		end := min(hour+3600, observedAt)
		if end <= hour || hour < max(history.since, component.availableSince) || impactedSeconds(history.unknown, hour, end) > 0 {
			series = append(series, OfficialStatusPoint{Ts: hour, Status: "unknown"})
			continue
		}
		impacted := impactedSeconds(history.incidents, hour, end)
		availability := 100 * float64(end-hour-impacted) / float64(end-hour)
		status := "operational"
		if impacted >= end-hour {
			status = "full_outage"
		} else if impacted > 0 {
			status = "incident"
		}
		series = append(series, OfficialStatusPoint{Ts: hour, Availability: &availability, Status: status})
	}

	currentStatus := component.Status
	if currentStatus == "" {
		currentStatus = "unknown"
		if impactedSeconds(history.incidents, observedAt, observedAt+1) > 0 {
			currentStatus = "incident"
		} else if provider.Kind == "flashduty" && component.Uptime != nil && observedAt >= component.availableSince {
			currentStatus = "operational"
		}
	}

	return OfficialStatusResult{
		ProviderID: provider.ID, ProviderName: provider.Name,
		ComponentID: component.ID, ComponentName: component.Name,
		CurrentStatus: currentStatus, PublishedUptime: component.Uptime,
		MetricType:        "incident_free_time",
		AvailabilityBasis: "Percentage of each hour without a published incident affecting this component. It is not a request-success rate.",
		Series:            series,
	}, nil
}

func fetchOfficialStatusURL(ctx context.Context, rawURL string) ([]byte, int64, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, 0, fmt.Errorf("invalid status URL")
	}
	host := parsed.Hostname()
	port := parsed.Port()
	if port == "" {
		port = "443"
	}
	cacheKey := rawURL
	officialStatusCacheMu.Lock()
	if entry, ok := officialStatusCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		officialStatusCacheMu.Unlock()
		return entry.body, entry.expiresAt.Add(-officialStatusCacheTTL).Unix(), nil
	}
	officialStatusCacheMu.Unlock()

	protection := &common.SSRFProtection{AllowPrivateIp: false, DomainFilterMode: false, IpFilterMode: false}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			ips, lookupErr := net.DefaultResolver.LookupIPAddr(ctx, host)
			if lookupErr != nil {
				return nil, lookupErr
			}
			var lastErr error
			for _, ip := range ips {
				if validateErr := protection.ValidateResolvedIP(host, ip.IP); validateErr != nil {
					lastErr = validateErr
					continue
				}
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			if lastErr == nil {
				lastErr = fmt.Errorf("no valid status address")
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout: 5 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}
			if req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Hostname(), host) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	defer transport.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "new-api-status-check/1.0")
	req.Header.Set("Accept", "application/json,text/html;q=0.9")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, 0, fmt.Errorf("status provider returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, officialStatusMaxBodyBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if len(body) > officialStatusMaxBodyBytes {
		return nil, 0, fmt.Errorf("status response too large")
	}
	officialStatusCacheMu.Lock()
	if len(officialStatusCache) > 32 {
		for key := range officialStatusCache {
			delete(officialStatusCache, key)
		}
	}
	observed := time.Now()
	officialStatusCache[cacheKey] = statusCacheEntry{body: body, expiresAt: observed.Add(officialStatusCacheTTL)}
	officialStatusCacheMu.Unlock()
	return body, observed.Unix(), nil
}

type statuspageSummary struct {
	Components []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Status      string `json:"status"`
		Group       bool   `json:"group"`
		CreatedAt   string `json:"created_at"`
		GroupID     string `json:"group_id"`
	} `json:"components"`
}

func parseStatuspageComponents(body []byte) ([]OfficialStatusComponent, error) {
	var summary statuspageSummary
	if err := common.Unmarshal(body, &summary); err != nil {
		return nil, err
	}
	result := make([]OfficialStatusComponent, 0, len(summary.Components))
	groups := make(map[string]string)
	for _, component := range summary.Components {
		if component.Group {
			groups[component.ID] = component.Name
		}
	}
	for _, component := range summary.Components {
		if component.ID == "" || component.Name == "" || component.Group {
			continue
		}
		name := component.Name
		if group := groups[component.GroupID]; group != "" {
			name = group + " · " + name
		}
		result = append(result, OfficialStatusComponent{ID: component.ID, Name: name, Description: component.Description, Status: component.Status, availableSince: parseStatusTime(component.CreatedAt)})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

type statuspageIncidents struct {
	Incidents []struct {
		ID         string `json:"id"`
		StartedAt  string `json:"started_at"`
		ResolvedAt string `json:"resolved_at"`
		CreatedAt  string `json:"created_at"`
		Updates    []struct {
			DisplayAt string `json:"display_at"`
		} `json:"incident_updates"`
		Components []struct {
			ID string `json:"id"`
		} `json:"components"`
	} `json:"incidents"`
}

func parseStatuspageIncidents(body []byte, componentID string) (statusHistory, error) {
	var payload statuspageIncidents
	if err := common.Unmarshal(body, &payload); err != nil {
		return statusHistory{}, err
	}
	if payload.Incidents == nil {
		return statusHistory{}, fmt.Errorf("status incident history missing")
	}
	var history statusHistory
	for _, incident := range payload.Incidents {
		start := parseStatusTime(incident.StartedAt)
		created := parseStatusTime(incident.CreatedAt)
		if start == 0 {
			start = created
		}
		end := parseStatusTime(incident.ResolvedAt)
		if start <= 0 || (incident.ResolvedAt != "" && end <= 0) {
			return statusHistory{}, fmt.Errorf("invalid status incident interval")
		}
		// Providers return a rolling list (commonly 25 or 50 incidents).
		if created == 0 {
			created = start
		}
		if history.since == 0 || created < history.since {
			history.since = created
		}
		attributed := false
		for _, component := range incident.Components {
			if component.ID == componentID {
				attributed = true
				break
			}
		}
		if !attributed && len(incident.Components) > 0 {
			continue
		}
		// A backfilled report may have been published after resolution.
		// Mark only the ambiguous window as unknown, never as actual downtime.
		if end > 0 && end < start {
			first := min(created, end)
			for _, update := range incident.Updates {
				if ts := parseStatusTime(update.DisplayAt); ts > 0 {
					first = min(first, ts)
				}
			}
			history.unknown = append(history.unknown, statusInterval{start: first, end: max(start, created)})
			continue
		}
		interval := statusInterval{start: start, end: end}
		if !attributed {
			history.unknown = append(history.unknown, interval)
			continue
		}
		history.incidents = append(history.incidents, interval)
	}
	if len(payload.Incidents) < 25 {
		history.since = 0
	}
	history.incidents = mergeStatusIntervals(history.incidents)
	history.unknown = mergeStatusIntervals(history.unknown)
	return history, nil
}

func parseStatusTime(value string) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.Unix()
		}
	}
	return 0
}

type flashdutyPageConfig struct {
	Components []struct {
		ComponentID string `json:"component_id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Status      string `json:"status"`
	} `json:"components"`
}

type flashdutyInitialData struct {
	ComponentImpacts []struct {
		ComponentID    string `json:"component_id"`
		StartAtSeconds int64  `json:"start_at_seconds"`
		EndAtSeconds   int64  `json:"end_at_seconds"`
		Status         string `json:"status"`
	} `json:"component_impacts"`
	ComponentUptimes []struct {
		ComponentID           string   `json:"component_id"`
		Uptime                *float64 `json:"uptime"`
		AvailableSinceSeconds int64    `json:"available_since_seconds"`
	} `json:"component_uptimes"`
}

func parseFlashdutyComponents(body []byte) ([]OfficialStatusComponent, error) {
	decoded := decodeFlashdutyRSC(body)
	config := flashdutyPageConfig{}
	if raw := extractJSONAfterKey(decoded, `"initialPageConfig":`); len(raw) > 0 {
		_ = common.Unmarshal(raw, &config)
	}
	data := flashdutyInitialData{}
	for _, raw := range extractAllJSONAfterKey(decoded, `"initialData":`) {
		var part flashdutyInitialData
		if err := common.Unmarshal(raw, &part); err == nil {
			data.ComponentImpacts = append(data.ComponentImpacts, part.ComponentImpacts...)
			data.ComponentUptimes = append(data.ComponentUptimes, part.ComponentUptimes...)
		}
	}
	uptime := map[string]*float64{}
	since := map[string]int64{}
	for _, item := range data.ComponentUptimes {
		uptime[item.ComponentID] = item.Uptime
		since[item.ComponentID] = item.AvailableSinceSeconds
	}
	result := make([]OfficialStatusComponent, 0, len(config.Components))
	for _, component := range config.Components {
		if component.ComponentID == "" || component.Name == "" {
			continue
		}
		item := OfficialStatusComponent{ID: component.ComponentID, Name: component.Name, Description: component.Description, Status: component.Status}
		item.availableSince = since[component.ComponentID]
		if value := uptime[component.ComponentID]; value != nil && *value >= 0 && *value <= 100 {
			item.Uptime = value
		}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

func parseFlashdutyImpacts(body []byte, componentID string) ([]statusInterval, error) {
	decoded := decodeFlashdutyRSC(body)
	data := flashdutyInitialData{}
	found := false
	for _, raw := range extractAllJSONAfterKey(decoded, `"initialData":`) {
		var part flashdutyInitialData
		if err := common.Unmarshal(raw, &part); err == nil {
			found = found || part.ComponentImpacts != nil
			data.ComponentImpacts = append(data.ComponentImpacts, part.ComponentImpacts...)
		}
	}
	if !found {
		return nil, fmt.Errorf("component impact history missing")
	}
	result := make([]statusInterval, 0)
	for _, impact := range data.ComponentImpacts {
		if impact.ComponentID != componentID {
			continue
		}
		if impact.StartAtSeconds <= 0 || (impact.EndAtSeconds != 0 && impact.EndAtSeconds < impact.StartAtSeconds) {
			return nil, fmt.Errorf("invalid component impact interval")
		}
		result = append(result, statusInterval{start: impact.StartAtSeconds, end: impact.EndAtSeconds})
	}
	return mergeStatusIntervals(result), nil
}

func decodeFlashdutyRSC(body []byte) string {
	matches := statusRSCChunkPattern.FindAllSubmatch(body, -1)
	var builder strings.Builder
	for _, match := range matches {
		if len(match) != 2 {
			continue
		}
		if decoded, err := strconv.Unquote(`"` + string(match[1]) + `"`); err == nil {
			builder.WriteString(decoded)
		}
	}
	if builder.Len() == 0 {
		return string(body)
	}
	return builder.String()
}

func extractJSONAfterKey(text, key string) []byte {
	index := strings.Index(text, key)
	if index < 0 {
		return nil
	}
	return readJSONValue(text[index+len(key):])
}

func extractAllJSONAfterKey(text, key string) [][]byte {
	result := make([][]byte, 0)
	searchFrom := 0
	for {
		relative := strings.Index(text[searchFrom:], key)
		if relative < 0 {
			break
		}
		start := searchFrom + relative + len(key)
		raw := readJSONValue(text[start:])
		if len(raw) > 0 {
			result = append(result, raw)
			searchFrom = start + len(raw)
		} else {
			searchFrom = start
		}
	}
	return result
}

func readJSONValue(text string) []byte {
	text = strings.TrimLeft(text, " \t\r\n")
	if text == "" || (text[0] != '{' && text[0] != '[') {
		return nil
	}
	open, closeChar := byte('{'), byte('}')
	if text[0] == '[' {
		open, closeChar = '[', ']'
	}
	depth := 0
	inString := false
	escaped := false
	for i := 0; i < len(text); i++ {
		char := text[i]
		if inString {
			if escaped {
				escaped = false
			} else if char == '\\' {
				escaped = true
			} else if char == '"' {
				inString = false
			}
			continue
		}
		if char == '"' {
			inString = true
		} else if char == open {
			depth++
		} else if char == closeChar {
			depth--
			if depth == 0 {
				return []byte(text[:i+1])
			}
		}
	}
	return nil
}

func mergeStatusIntervals(intervals []statusInterval) []statusInterval {
	if len(intervals) == 0 {
		return nil
	}
	sort.Slice(intervals, func(i, j int) bool { return intervals[i].start < intervals[j].start })
	merged := make([]statusInterval, 0, len(intervals))
	for _, interval := range intervals {
		if interval.start <= 0 {
			continue
		}
		if interval.end > 0 && interval.end < interval.start {
			interval.end = interval.start
		}
		if len(merged) > 0 && merged[len(merged)-1].end == 0 {
			break
		}
		if len(merged) == 0 || interval.start > merged[len(merged)-1].end {
			merged = append(merged, interval)
			continue
		}
		if interval.end == 0 || interval.end > merged[len(merged)-1].end {
			merged[len(merged)-1].end = interval.end
		}
	}
	return merged
}

func impactedSeconds(intervals []statusInterval, windowStart, windowEnd int64) int64 {
	total := int64(0)
	for _, interval := range intervals {
		end := interval.end
		if end == 0 || end > windowEnd {
			end = windowEnd
		}
		start := max(interval.start, windowStart)
		if end <= start {
			continue
		}
		total += end - start
	}
	return min(total, windowEnd-windowStart)
}
