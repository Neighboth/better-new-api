package model

import (
	"errors"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ArtificialAnalysisModel is one cached model entry fetched from the
// Artificial Analysis API. Payload stores the raw JSON object returned by the
// provider so the console can render every benchmark, price and speed metric
// without a lossy schema.
type ArtificialAnalysisModel struct {
	Id         int    `json:"id" gorm:"primaryKey"`
	ExternalId string `json:"external_id" gorm:"size:191;uniqueIndex"`
	Name       string `json:"name" gorm:"size:255"`
	Creator    string `json:"creator" gorm:"size:255"`
	Payload    string `json:"-" gorm:"type:text"`
	UpdatedAt  int64  `json:"updated_at"`
}

func (ArtificialAnalysisModel) TableName() string { return "artificial_analysis_models" }

// ArtificialAnalysisSyncState stores the daily request budget and the last
// sync result so the 90 requests/day cap survives restarts.
type ArtificialAnalysisSyncState struct {
	Id            int    `json:"id" gorm:"primaryKey"`
	Day           string `json:"day" gorm:"size:10"`
	RequestsToday int    `json:"requests_today"`
	LastAttemptAt int64  `json:"last_attempt_at"`
	LastSuccessAt int64  `json:"last_success_at"`
	LastError     string `json:"last_error" gorm:"type:text"`
	TotalModels   int    `json:"total_models"`
}

func (ArtificialAnalysisSyncState) TableName() string { return "artificial_analysis_sync_state" }

func GetArtificialAnalysisState() (ArtificialAnalysisSyncState, error) {
	if DB == nil {
		return ArtificialAnalysisSyncState{}, errors.New("database unavailable")
	}
	var state ArtificialAnalysisSyncState
	err := DB.First(&state, "id = ?", 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ArtificialAnalysisSyncState{Id: 1}, nil
	}
	if state.Id == 0 {
		state.Id = 1
	}
	return state, err
}

func SaveArtificialAnalysisState(state *ArtificialAnalysisSyncState) error {
	if DB == nil || state == nil {
		return nil
	}
	state.Id = 1
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(state).Error
}

func ReplaceArtificialAnalysisModels(items []ArtificialAnalysisModel, updatedAt int64) error {
	if DB == nil {
		return errors.New("database unavailable")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("1 = 1").Delete(&ArtificialAnalysisModel{}).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		for i := range items {
			items[i].UpdatedAt = updatedAt
		}
		return tx.CreateInBatches(&items, 100).Error
	})
}

func ListArtificialAnalysisModels() ([]ArtificialAnalysisModel, error) {
	if DB == nil {
		return nil, errors.New("database unavailable")
	}
	var items []ArtificialAnalysisModel
	err := DB.Order("name ASC").Find(&items).Error
	return items, err
}

// ExtractArtificialAnalysisID accepts either a raw id/slug or a full
// artificialanalysis.ai model URL and returns the id/slug segment.
func ExtractArtificialAnalysisID(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if idx := strings.IndexAny(value, "?#"); idx >= 0 {
		value = value[:idx]
	}
	value = strings.TrimRight(value, "/")
	if strings.Contains(value, "/") {
		parts := strings.Split(value, "/")
		value = parts[len(parts)-1]
	}
	return strings.TrimSpace(value)
}

func normalizeArtificialAnalysisKey(value string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

// artificialAnalysisPayloadString reads one top-level string field from a cached
// API payload. The V2 API uses a UUID for "id" and a model URL slug for "slug";
// both must be usable as explicit identifiers or model-name matches.
func artificialAnalysisPayloadString(payload, key string) string {
	var parsed map[string]any
	if strings.TrimSpace(payload) == "" || common.UnmarshalJsonStr(payload, &parsed) != nil {
		return ""
	}
	if value, ok := parsed[key].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

func artificialAnalysisAliases(item *ArtificialAnalysisModel) []string {
	return []string{
		item.ExternalId,
		artificialAnalysisPayloadString(item.Payload, "slug"),
		artificialAnalysisPayloadString(item.Payload, "id"),
		item.Name,
	}
}

// FindArtificialAnalysisModel matches a model of this installation against the
// cached Artificial Analysis catalogue. An explicit id/link always wins. Without
// one, the model id, the id without a vendor prefix and the display name are
// compared after removing punctuation and case. Ambiguous keys are skipped so
// two different upstream models can never silently share one benchmark entry.
func FindArtificialAnalysisModel(modelName, explicitID string) (*ArtificialAnalysisModel, bool) {
	items, err := ListArtificialAnalysisModels()
	if err != nil || len(items) == 0 {
		return nil, false
	}
	if explicit := ExtractArtificialAnalysisID(explicitID); explicit != "" {
		explicitNorm := normalizeArtificialAnalysisKey(explicit)
		for i := range items {
			for _, alias := range artificialAnalysisAliases(&items[i]) {
				if strings.EqualFold(alias, explicit) ||
					(explicitNorm != "" && normalizeArtificialAnalysisKey(alias) == explicitNorm) {
					return &items[i], true
				}
			}
		}
		explicitMap := map[string]int{}
		ambiguous := map[string]bool{}
		for i := range items {
			for _, alias := range artificialAnalysisAliases(&items[i]) {
				key := normalizeArtificialAnalysisKey(alias)
				if key == "" {
					continue
				}
				if _, exists := explicitMap[key]; exists && explicitMap[key] != i {
					ambiguous[key] = true
				} else {
					explicitMap[key] = i
				}
			}
		}
		if idx, ok := explicitMap[explicitNorm]; ok && !ambiguous[explicitNorm] {
			return &items[idx], true
		}
		return nil, false
	}

	byKey := map[string]int{}
	ambiguous := map[string]bool{}
	addKey := func(key string, index int) {
		if key == "" {
			return
		}
		if _, exists := byKey[key]; exists && byKey[key] != index {
			ambiguous[key] = true
			return
		}
		byKey[key] = index
	}
	for i := range items {
		for _, alias := range artificialAnalysisAliases(&items[i]) {
			addKey(normalizeArtificialAnalysisKey(alias), i)
		}
	}
	queries := []string{strings.TrimSpace(modelName)}
	if idx := strings.LastIndex(queries[0], "/"); idx >= 0 && idx+1 < len(queries[0]) {
		queries = append(queries, strings.TrimSpace(queries[0][idx+1:]))
	}
	for _, query := range queries {
		key := normalizeArtificialAnalysisKey(query)
		if key == "" || ambiguous[key] {
			continue
		}
		if idx, ok := byKey[key]; ok {
			return &items[idx], true
		}
	}
	// Display names sometimes carry the creator prefix while the model id does
	// not (or the opposite): compare the pairs name|creator and creator+name.
	for _, query := range queries {
		qKey := normalizeArtificialAnalysisKey(query)
		if qKey == "" {
			continue
		}
		for i := range items {
			nameKey := normalizeArtificialAnalysisKey(items[i].Name)
			creatorKey := normalizeArtificialAnalysisKey(items[i].Creator)
			if creatorKey != "" && nameKey != "" && qKey == creatorKey+nameKey {
				return &items[i], true
			}
		}
	}
	return nil, false
}

// MarshalArtificialAnalysisPayload parses the cached payload into a JSON value
// for an API response. Invalid cache rows yield nil instead of failing the read.
func MarshalArtificialAnalysisPayload(payload string) any {
	if strings.TrimSpace(payload) == "" {
		return nil
	}
	var parsed any
	if err := common.UnmarshalJsonStr(payload, &parsed); err != nil {
		return nil
	}
	return parsed
}

// ArtificialAnalysisComparison is a compact snapshot of another cached model
// used by the comparison charts on the model detail panel. Metrics keeps the
// numeric benchmark/price/speed leaves keyed by their payload path.
type ArtificialAnalysisComparison struct {
	ExternalId string             `json:"external_id"`
	Slug       string             `json:"slug"`
	Name       string             `json:"name"`
	Creator    string             `json:"creator"`
	Metrics    map[string]float64 `json:"metrics"`
}

// ArtificialAnalysisComparisonResult bundles the comparison models with the
// current model's Intelligence Index rank among the cached catalogue.
type ArtificialAnalysisComparisonResult struct {
	Comparisons  []ArtificialAnalysisComparison `json:"comparisons"`
	Rank         int                            `json:"rank,omitempty"`
	RankedModels int                            `json:"ranked_models,omitempty"`
}

const (
	artificialAnalysisComparisonDefaultLimit = 12
	artificialAnalysisMetricDepthLimit       = 4
	artificialAnalysisMetricCountLimit       = 200
)

var artificialAnalysisMetricMetadataKeys = map[string]bool{
	"id":            true,
	"slug":          true,
	"name":          true,
	"description":   true,
	"url":           true,
	"model_creator": true,
	"creator":       true,
	"tier":          true,
	"title":         true,
	"label":         true,
	"key":           true,
}

var artificialAnalysisIntelligenceAliases = []string{
	"evaluations.artificial_analysis_intelligence_index",
	"artificial_analysis_intelligence_index",
	"intelligence_index",
}

var artificialAnalysisComparableAliases = [][]string{
	artificialAnalysisIntelligenceAliases,
	{"artificial_analysis_coding_index", "coding_index"},
	{"artificial_analysis_math_index", "math_index"},
	{"artificial_analysis_agentic_index", "agentic_index"},
	{"price_1m_input_tokens", "price_1m_output_tokens", "price_1m_blended_3_to_1"},
	{"median_output_tokens_per_second", "mean_output_tokens_per_second", "output_tokens_per_second"},
	{"median_time_to_first_token_seconds", "time_to_first_token_seconds", "time_to_first_token"},
	{"context_window_tokens", "context_window", "context_length"},
}

func artificialAnalysisPayloadMap(payload string) map[string]any {
	if strings.TrimSpace(payload) == "" {
		return nil
	}
	var parsed map[string]any
	if err := common.UnmarshalJsonStr(payload, &parsed); err != nil {
		return nil
	}
	return parsed
}

func artificialAnalysisPayloadMetrics(payload string) (map[string]any, map[string]float64) {
	parsed := artificialAnalysisPayloadMap(payload)
	metrics := make(map[string]float64)
	if parsed == nil {
		return nil, metrics
	}
	collectArtificialAnalysisNumbers(parsed, "", 0, metrics)
	return parsed, metrics
}

func collectArtificialAnalysisNumbers(value any, prefix string, depth int, out map[string]float64) {
	if len(out) >= artificialAnalysisMetricCountLimit || depth > artificialAnalysisMetricDepthLimit {
		return
	}
	switch typed := value.(type) {
	case float64:
		if prefix == "" || math.IsNaN(typed) || math.IsInf(typed, 0) {
			return
		}
		out[prefix] = typed
	case map[string]any:
		for key, child := range typed {
			if artificialAnalysisMetricMetadataKeys[strings.ToLower(key)] {
				continue
			}
			next := key
			if prefix != "" {
				next = prefix + "." + key
			}
			collectArtificialAnalysisNumbers(child, next, depth+1, out)
		}
	case []any:
		for _, item := range typed {
			object, ok := item.(map[string]any)
			if !ok {
				continue
			}
			label := firstArtificialAnalysisObjectLabel(object)
			numberKey := firstArtificialAnalysisNumberKey(object)
			if label != "" && numberKey != "" && prefix != "" {
				if number, ok := object[numberKey].(float64); ok && !math.IsNaN(number) && !math.IsInf(number, 0) {
					out[prefix+"."+strings.Join(strings.Fields(label), " ")] = number
					continue
				}
			}
			collectArtificialAnalysisNumbers(object, prefix, depth+1, out)
		}
	}
}

func firstArtificialAnalysisObjectLabel(object map[string]any) string {
	for _, key := range []string{"name", "metric", "key", "label", "benchmark", "dimension", "title"} {
		if value, ok := object[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstArtificialAnalysisNumberKey(object map[string]any) string {
	for _, key := range []string{"value", "score", "median", "mean", "result", "price", "tokens_per_second", "output_tokens_per_second"} {
		if _, ok := object[key].(float64); ok {
			return key
		}
	}
	return ""
}

func normalizeArtificialAnalysisMetricKey(value string) string {
	var builder strings.Builder
	lastUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if builder.Len() > 0 && !lastUnderscore {
			builder.WriteByte('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(builder.String(), "_")
}

func artificialAnalysisMetricLeaf(key string) string {
	if idx := strings.LastIndex(key, "."); idx >= 0 && idx+1 < len(key) {
		return key[idx+1:]
	}
	return key
}

func artificialAnalysisMetric(metrics map[string]float64, aliases ...string) (float64, bool) {
	for _, alias := range aliases {
		if value, ok := metrics[alias]; ok {
			return value, true
		}
	}
	normalizedAliases := make(map[string]bool, len(aliases))
	for _, alias := range aliases {
		normalizedAliases[normalizeArtificialAnalysisMetricKey(alias)] = true
	}
	for key, value := range metrics {
		if normalizedAliases[normalizeArtificialAnalysisMetricKey(artificialAnalysisMetricLeaf(key))] {
			return value, true
		}
	}
	return 0, false
}

func hasArtificialAnalysisComparableMetric(metrics map[string]float64) bool {
	for _, aliases := range artificialAnalysisComparableAliases {
		if _, ok := artificialAnalysisMetric(metrics, aliases...); ok {
			return true
		}
	}
	return false
}

func artificialAnalysisPayloadSlug(parsed map[string]any, fallback string) string {
	if parsed != nil {
		if slug, ok := parsed["slug"].(string); ok && strings.TrimSpace(slug) != "" {
			return strings.TrimSpace(slug)
		}
	}
	return strings.TrimSpace(fallback)
}

func artificialAnalysisPayloadCreator(parsed map[string]any) string {
	if parsed == nil {
		return ""
	}
	if creator, ok := parsed["creator"].(string); ok && strings.TrimSpace(creator) != "" {
		return strings.TrimSpace(creator)
	}
	if nested, ok := parsed["model_creator"].(map[string]any); ok {
		for _, key := range []string{"name", "title", "slug"} {
			if value, ok := nested[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

func sameArtificialAnalysisModel(item, current *ArtificialAnalysisModel, currentSlug string) bool {
	if item == nil || current == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(item.ExternalId), strings.TrimSpace(current.ExternalId)) {
		return true
	}
	itemSlug := artificialAnalysisPayloadSlug(artificialAnalysisPayloadMap(item.Payload), item.ExternalId)
	if itemSlug != "" && strings.EqualFold(itemSlug, currentSlug) {
		return true
	}
	return false
}

// BuildArtificialAnalysisComparison selects other cached models for the model
// detail comparison charts: the global leaders, same-creator siblings and
// models with an Intelligence Index close to the current model. The current
// model is never included in Comparisons. At most limit models are returned.
func BuildArtificialAnalysisComparison(current *ArtificialAnalysisModel, limit int) ArtificialAnalysisComparisonResult {
	result := ArtificialAnalysisComparisonResult{Comparisons: make([]ArtificialAnalysisComparison, 0)}
	if current == nil {
		return result
	}
	if limit <= 0 {
		limit = artificialAnalysisComparisonDefaultLimit
	}
	items, err := ListArtificialAnalysisModels()
	if err != nil || len(items) == 0 {
		return result
	}
	currentParsed, currentMetrics := artificialAnalysisPayloadMetrics(current.Payload)
	currentSlug := artificialAnalysisPayloadSlug(currentParsed, current.ExternalId)
	currentCreator := strings.TrimSpace(current.Creator)
	if currentCreator == "" {
		currentCreator = artificialAnalysisPayloadCreator(currentParsed)
	}
	currentIntelligence, hasCurrentIntelligence := artificialAnalysisMetric(currentMetrics, artificialAnalysisIntelligenceAliases...)

	type candidate struct {
		comparison      ArtificialAnalysisComparison
		intelligence    float64
		hasIntelligence bool
	}
	candidates := make([]candidate, 0, len(items))
	ranked := 0
	higher := 0
	for i := range items {
		item := &items[i]
		parsed, metrics := artificialAnalysisPayloadMetrics(item.Payload)
		intelligence, hasIntelligence := artificialAnalysisMetric(metrics, artificialAnalysisIntelligenceAliases...)
		if hasIntelligence {
			ranked++
		}
		if sameArtificialAnalysisModel(item, current, currentSlug) {
			continue
		}
		if hasCurrentIntelligence && hasIntelligence && intelligence > currentIntelligence {
			higher++
		}
		if len(metrics) == 0 || !hasArtificialAnalysisComparableMetric(metrics) {
			continue
		}
		creator := strings.TrimSpace(item.Creator)
		if creator == "" {
			creator = artificialAnalysisPayloadCreator(parsed)
		}
		candidates = append(candidates, candidate{
			comparison: ArtificialAnalysisComparison{
				ExternalId: item.ExternalId,
				Slug:       artificialAnalysisPayloadSlug(parsed, item.ExternalId),
				Name:       item.Name,
				Creator:    creator,
				Metrics:    metrics,
			},
			intelligence:    intelligence,
			hasIntelligence: hasIntelligence,
		})
	}
	if hasCurrentIntelligence && ranked > 0 {
		result.Rank = higher + 1
		result.RankedModels = ranked
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].hasIntelligence != candidates[j].hasIntelligence {
			return candidates[i].hasIntelligence
		}
		if candidates[i].intelligence != candidates[j].intelligence {
			return candidates[i].intelligence > candidates[j].intelligence
		}
		return strings.ToLower(candidates[i].comparison.Name) < strings.ToLower(candidates[j].comparison.Name)
	})

	selected := make([]bool, len(candidates))
	appendCandidate := func(index int) {
		if index < 0 || index >= len(candidates) || selected[index] || len(result.Comparisons) >= limit {
			return
		}
		selected[index] = true
		result.Comparisons = append(result.Comparisons, candidates[index].comparison)
	}

	leaders := limit - 4
	if leaders < 1 {
		leaders = 1
	}
	for i := 0; i < len(candidates) && i < leaders; i++ {
		appendCandidate(i)
	}
	if currentCreator != "" {
		added := 0
		for i := range candidates {
			if added >= 3 || len(result.Comparisons) >= limit {
				break
			}
			if strings.EqualFold(strings.TrimSpace(candidates[i].comparison.Creator), currentCreator) {
				before := len(result.Comparisons)
				appendCandidate(i)
				if len(result.Comparisons) > before {
					added++
				}
			}
		}
	}
	if hasCurrentIntelligence && len(result.Comparisons) < limit {
		type nearCandidate struct {
			index int
			diff  float64
		}
		near := make([]nearCandidate, 0, len(candidates))
		for i := range candidates {
			if selected[i] || !candidates[i].hasIntelligence {
				continue
			}
			near = append(near, nearCandidate{index: i, diff: math.Abs(candidates[i].intelligence - currentIntelligence)})
		}
		sort.SliceStable(near, func(i, j int) bool { return near[i].diff < near[j].diff })
		for i := 0; i < len(near) && i < 2; i++ {
			appendCandidate(near[i].index)
		}
	}
	for i := range candidates {
		if len(result.Comparisons) >= limit {
			break
		}
		appendCandidate(i)
	}
	return result
}
