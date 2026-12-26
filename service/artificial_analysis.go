package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	artificialAnalysisModelsURL        = "https://artificialanalysis.ai/api/v2/data/llms/models"
	artificialAnalysisMaxDailyRequests = 90
	artificialAnalysisMaxBodyBytes     = 24 << 20
)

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

func artificialAnalysisURL() string {
	if raw := strings.TrimSpace(os.Getenv("ARTIFICIAL_ANALYSIS_API_URL")); raw != "" {
		return raw
	}
	return artificialAnalysisModelsURL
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

func syncArtificialAnalysis(ctx context.Context, now time.Time, setting *operation_setting.ArtificialAnalysisSetting) error {
	artificialAnalysisSyncMu.Lock()
	defer artificialAnalysisSyncMu.Unlock()

	limit := artificialAnalysisDailyLimit(setting)
	today := now.UTC().Format("2006-01-02")
	state, err := model.GetArtificialAnalysisState()
	if err != nil {
		return err
	}
	if state.Day != today {
		state.Day = today
		state.RequestsToday = 0
	}
	if state.RequestsToday >= limit {
		return ErrArtificialAnalysisDailyLimit
	}
	// Persist the request before sending it: a crash after the provider counted
	// the call must not give the next process a fresh request.
	state.RequestsToday++
	state.LastAttemptAt = now.Unix()
	state.LastError = ""
	_ = model.SaveArtificialAnalysisState(&state)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, artificialAnalysisURL(), nil)
	if err != nil {
		return finishArtificialAnalysisFailure(&state, err)
	}
	key := strings.TrimSpace(setting.ApiKey)
	req.Header.Set("x-api-key", key)
	req.Header.Set("Accept", "application/json")
	resp, err := artificialAnalysisClient.Do(req)
	if err != nil {
		return finishArtificialAnalysisFailure(&state, fmt.Errorf("Artificial Analysis request failed: %w", err))
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, artificialAnalysisMaxBodyBytes+1))
	if readErr != nil {
		return finishArtificialAnalysisFailure(&state, fmt.Errorf("Artificial Analysis response could not be read: %w", readErr))
	}
	if len(body) > artificialAnalysisMaxBodyBytes {
		return finishArtificialAnalysisFailure(&state, errors.New("Artificial Analysis response is too large"))
	}
	if resp.StatusCode != http.StatusOK {
		return finishArtificialAnalysisFailure(&state, fmt.Errorf("Artificial Analysis returned HTTP %d", resp.StatusCode))
	}
	entries, parseErr := parseArtificialAnalysisModels(body)
	if parseErr != nil {
		return finishArtificialAnalysisFailure(&state, parseErr)
	}
	if err := model.ReplaceArtificialAnalysisModels(entries, now.Unix()); err != nil {
		return finishArtificialAnalysisFailure(&state, fmt.Errorf("Artificial Analysis cache could not be saved: %w", err))
	}
	state.LastSuccessAt = now.Unix()
	state.LastError = ""
	state.TotalModels = len(entries)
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

func parseArtificialAnalysisModels(body []byte) ([]model.ArtificialAnalysisModel, error) {
	var root any
	if err := common.Unmarshal(body, &root); err != nil {
		return nil, errors.New("Artificial Analysis response is not valid JSON")
	}
	var list []any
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
	}
	if len(list) == 0 {
		return nil, errors.New("Artificial Analysis response contains no models")
	}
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
