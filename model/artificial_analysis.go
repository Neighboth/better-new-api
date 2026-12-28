package model

import (
	"errors"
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
