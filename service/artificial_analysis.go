package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const (
	// Artificial Analysis retired /api/v2/data/llms/models on 2026-11-04 (HTTP
	// 410 Gone). The supported V2 language endpoints are used instead; the Pro
	// endpoint is tried first and a 403 (Free-tier key) falls back to /free.
	artificialAnalysisMaxDailyRequests = 90
	artificialAnalysisMaxBodyBytes     = 24 << 20
	artificialAnalysisMaxPages         = 40
)

var (
	artificialAnalysisProURL  = "https://artificialanalysis.ai/api/v2/language/models"
	artificialAnalysisFreeURL = "https://artificialanalysis.ai/api/v2/language/models/free"
)

var errArtificialAnalysisForbidden = errors.New("Artificial Analysis endpoint requires a higher subscription tier")

var (
	ErrArtificialAnalysisNotConfigured = errors.New("Artificial Analysis API key is not configured")
	ErrArtificialAnalysisDailyLimit    = errors.New("Artificial Analysis daily request limit (90) reached")

	artificialAnalysisSyncMu sync.Mutex
	artificialAnalysisClient = &http.Client{Timeout: 30 * time.Second}
)

// ArtificialAnalysisStatus is the live status of the benchmark cache.
type ArtificialAnalysisStatus struct {
	Configured          bool   `json:"configured"`
	SyncIntervalMinutes int    `json:"sync_interval_minutes"`
	DailyLimit          int    `json:"daily_limit"`
	RequestsToday       int    `json:"requests_today"`
	RemainingToday      int    `json:"remaining_today"`
	LastAttemptAt       int64  `json:"last_attempt_at"`
	LastSuccessAt       int64  `json:"last_success_at"`
	LastError           string `json:"last_error"`
	TotalModels         int    `json:"total_models"`
}

func artificialAnalysisOverrideURL() string {
	return strings.TrimSpace(os.Getenv("ARTIFICIAL_ANALYSIS_API_URL"))
}

func artificialAnalysisDailyLimit(setting *operation_setting.ArtificialAnalysisSetting) int {
	limit := 90
	if setting != nil && setting.DailyLimit > 0 && setting.DailyLimit < limit {
		limit = setting.DailyLimit
	}
	return limit
}

func artificialAnalysisInterval(setting *operation_setting.ArtificialAnalysisSetting) time.Duration {
	minutes := 30
	if setting != nil && setting.SyncIntervalMinutes > 0 {
		minutes = setting.SyncIntervalMinutes
	}
	if minutes < 5 {
		minutes = 5
	}
	return time.Duration(minutes) * time.Minute
}

// GetArtificialAnalysisStatus reports the configured schedule, today's request
// budget and the cached model count.
func GetArtificialAnalysisStatus() ArtificialAnalysisStatus {
	setting := operation_setting.GetArtificialAnalysisSetting()
	limit := artificialAnalysisDailyLimit(setting)
	status := ArtificialAnalysisStatus{
		Configured:          setting.Configured(),
		SyncIntervalMinutes: int(artificialAnalysisInterval(setting) / time.Minute),
		DailyLimit:          limit,
		RemainingToday:      limit,
	}
	state, err := model.GetArtificialAnalysisState()
	if err != nil {
		return status
	}
	today := time.Now().UTC().Format("2006-01-02")
	requests := 0
	if state.Day == today {
		requests = state.RequestsToday
	}
	if requests > limit {
		requests = limit
	}
	status.RequestsToday = requests
	status.RemainingToday = limit - requests
	status.LastAttemptAt = state.LastAttemptAt
	status.LastSuccessAt = state.LastSuccessAt
	status.LastError = state.LastError
	status.TotalModels = state.TotalModels
	return status
}

// StartArtificialAnalysisScheduler runs the background Artificial Analysis
// sync loop. Every tick checks the configured interval and the daily budget;
// at most DailyLimit (hard-capped at 90) requests leave the installation per
// UTC day.
func StartArtificialAnalysisScheduler() {
	go func() {
		ctx := context.Background()
		_ = MaybeSyncArtificialAnalysis(ctx, time.Now())
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for now := range ticker.C {
			_ = MaybeSyncArtificialAnalysis(ctx, now)
		}
	}()
}

// MaybeSyncArtificialAnalysis performs a scheduled sync when the interval has
// elapsed and today's budget allows it.
func MaybeSyncArtificialAnalysis(ctx context.Context, now time.Time) error {
	setting := operation_setting.GetArtificialAnalysisSetting()
	if !setting.Configured() {
		return nil
	}
	state, err := model.GetArtificialAnalysisState()
	if err != nil {
		return err
	}
	if state.LastAttemptAt > 0 && state.Day == now.UTC().Format("2006-01-02") {
		last := time.Unix(state.LastAttemptAt, 0)
		if now.Sub(last) < artificialAnalysisInterval(setting) {
			return nil
		}
	}
	return syncArtificialAnalysis(ctx, now, setting)
}

// SyncArtificialAnalysisNow performs one immediate sync if the daily budget
// allows it. It is used by the admin "Sync now" button.
func SyncArtificialAnalysisNow(ctx context.Context) error {
	setting := operation_setting.GetArtificialAnalysisSetting()
	if !setting.Configured() {
		return ErrArtificialAnalysisNotConfigured
	}
	return syncArtificialAnalysis(ctx, time.Now(), setting)
}

// consumeArtificialAnalysisRequest reserves one request of today's budget and
// persists the increment before the HTTP call leaves the process.
func consumeArtificialAnalysisRequest(state *model.ArtificialAnalysisSyncState, now time.Time, limit int) error {
	today := now.UTC().Format("2006-01-02")
	if state.Day != today {
		state.Day = today
		state.RequestsToday = 0
	}
	if state.RequestsToday >= limit {
		return ErrArtificialAnalysisDailyLimit
	}
	state.RequestsToday++
	state.LastAttemptAt = now.Unix()
	state.LastError = ""
	_ = model.SaveArtificialAnalysisState(state)
	return nil
}

func syncArtificialAnalysis(ctx context.Context, now time.Time, setting *operation_setting.ArtificialAnalysisSetting) error {
	artificialAnalysisSyncMu.Lock()
	defer artificialAnalysisSyncMu.Unlock()

	limit := artificialAnalysisDailyLimit(setting)
	state, err := model.GetArtificialAnalysisState()
	if err != nil {
		return err
	}
	key := strings.TrimSpace(setting.ApiKey)
	overridden := artificialAnalysisOverrideURL() != ""
	baseURL := artificialAnalysisProURL
	if overridden {
		baseURL = artificialAnalysisOverrideURL()
	}

	allEntries := make([]model.ArtificialAnalysisModel, 0)
	seen := map[string]bool{}
	for page := 1; page <= artificialAnalysisMaxPages; page++ {
		if err := consumeArtificialAnalysisRequest(&state, now, limit); err != nil {
			if len(allEntries) > 0 {
				break
			}
			return err
		}
		entries, hasMore, fetchErr := fetchArtificialAnalysisPage(ctx, baseURL, key, page)
		if errors.Is(fetchErr, errArtificialAnalysisForbidden) && !overridden && baseURL == artificialAnalysisProURL {
			if err := consumeArtificialAnalysisRequest(&state, now, limit); err != nil {
				return err
			}
			baseURL = artificialAnalysisFreeURL
			entries, hasMore, fetchErr = fetchArtificialAnalysisPage(ctx, baseURL, key, page)
		}
		if fetchErr != nil {
			if len(allEntries) > 0 {
				state.LastError = truncateArtificialAnalysisError(fetchErr.Error())
				_ = model.SaveArtificialAnalysisState(&state)
				break
			}
			return finishArtificialAnalysisFailure(&state, fetchErr)
		}
		for _, entry := range entries {
			key := strings.ToLower(entry.ExternalId)
			if seen[key] {
				continue
			}
			seen[key] = true
			allEntries = append(allEntries, entry)
		}
		if !hasMore {
			break
		}
	}
	if len(allEntries) == 0 {
		return finishArtificialAnalysisFailure(&state, errors.New("Artificial Analysis response contains no models"))
	}
	if err := model.ReplaceArtificialAnalysisModels(allEntries, now.Unix()); err != nil {
		return finishArtificialAnalysisFailure(&state, fmt.Errorf("Artificial Analysis cache could not be saved: %w", err))
	}
	state.LastSuccessAt = now.Unix()
	state.LastError = ""
	state.TotalModels = len(allEntries)
	_ = model.SaveArtificialAnalysisState(&state)
	return nil
}

func finishArtificialAnalysisFailure(state *model.ArtificialAnalysisSyncState, cause error) error {
	if state != nil {
		state.LastError = truncateArtificialAnalysisError(cause.Error())
		_ = model.SaveArtificialAnalysisState(state)
	}
	return cause
}

func truncateArtificialAnalysisError(message string) string {
	message = strings.TrimSpace(message)
	if len(message) > 400 {
		return message[:400]
	}
	return message
}

func fetchArtificialAnalysisPage(ctx context.Context, baseURL, key string, page int) ([]model.ArtificialAnalysisModel, bool, error) {
	parsedURL, err := url.Parse(baseURL)
	if err != nil {
		return nil, false, errors.New("Artificial Analysis API URL is invalid")
	}
	query := parsedURL.Query()
	query.Set("page", strconv.Itoa(page))
	parsedURL.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return nil, false, errors.New("Artificial Analysis request could not be built")
	}
	req.Header.Set("x-api-key", key)
	req.Header.Set("Accept", "application/json")
	resp, err := artificialAnalysisClient.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("Artificial Analysis request failed: %w", err)
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, artificialAnalysisMaxBodyBytes+1))
	if readErr != nil {
		return nil, false, fmt.Errorf("Artificial Analysis response could not be read: %w", readErr)
	}
	if len(body) > artificialAnalysisMaxBodyBytes {
		return nil, false, errors.New("Artificial Analysis response is too large")
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, false, errArtificialAnalysisForbidden
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("Artificial Analysis returned HTTP %d", resp.StatusCode)
	}
	return parseArtificialAnalysisPage(body)
}

func parseArtificialAnalysisPage(body []byte) ([]model.ArtificialAnalysisModel, bool, error) {
	var root any
	if err := common.Unmarshal(body, &root); err != nil {
		return nil, false, errors.New("Artificial Analysis response is not valid JSON")
	}
	var (
		list    []any
		hasMore bool
	)
	switch typed := root.(type) {
	case []any:
		list = typed
	case map[string]any:
		for _, key := range []string{"data", "models", "results", "items"} {
			if arr, ok := typed[key].([]any); ok {
				list = arr
				break
			}
		}
		if pagination, ok := typed["pagination"].(map[string]any); ok {
			if more, ok := pagination["has_more"].(bool); ok {
				hasMore = more
			}
		}
	}
	if len(list) == 0 {
		return nil, false, errors.New("Artificial Analysis response contains no models")
	}
	entries, err := parseArtificialAnalysisEntries(list)
	if err != nil {
		return nil, false, err
	}
	return entries, hasMore, nil
}

func parseArtificialAnalysisEntries(list []any) ([]model.ArtificialAnalysisModel, error) {
	entries := make([]model.ArtificialAnalysisModel, 0, len(list))
	seen := map[string]bool{}
	for _, rawItem := range list {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		externalID := firstArtificialAnalysisString(item, "id", "slug", "model_id", "modelId", "identifier")
		name := firstArtificialAnalysisString(item, "name", "display_name", "title")
		slug := firstArtificialAnalysisString(item, "slug")
		if externalID == "" {
			externalID = slug
		}
		if name == "" {
			name = externalID
		}
		if externalID == "" || name == "" {
			continue
		}
		key := strings.ToLower(externalID)
		if seen[key] {
			continue
		}
		seen[key] = true
		creator := firstArtificialAnalysisString(item, "creator", "model_creator", "provider", "company")
		if creator == "" {
			for _, nestedKey := range []string{"model_creator", "creator", "provider", "company"} {
				if nested, ok := item[nestedKey].(map[string]any); ok {
					creator = firstArtificialAnalysisString(nested, "name", "title", "slug")
					if creator != "" {
						break
					}
				}
			}
		}
		payload, err := common.Marshal(item)
		if err != nil {
			continue
		}
		entries = append(entries, model.ArtificialAnalysisModel{
			ExternalId: externalID,
			Name:       name,
			Creator:    creator,
			Payload:    string(payload),
		})
	}
	if len(entries) == 0 {
		return nil, errors.New("Artificial Analysis response contains no usable models")
	}
	return entries, nil
}

// parseArtificialAnalysisModels keeps the page parser entry point used by the
// regression tests: a single response body is parsed into cached entries.
func parseArtificialAnalysisModels(body []byte) ([]model.ArtificialAnalysisModel, error) {
	entries, _, err := parseArtificialAnalysisPage(body)
	return entries, err
}

func firstArtificialAnalysisString(item map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := item[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
		if value, ok := item[key].(float64); ok {
			return strconv.FormatInt(int64(value), 10)
		}
	}
	return ""
}
