package model

import (
	"context"
	"fmt"

	"gorm.io/gorm/clause"
)

// TelemetryHistogram uses fixed logarithmic bins (upper bounds, ratio 1.2).
// The final bin is overflow and has no finite percentile value.
type TelemetryHistogram [128]int64

type TelemetryCounters struct {
	Requests         int64              `json:"requests"`
	Failed           int64              `json:"failed"`
	UsageRequests    int64              `json:"usage_requests"`
	PromptTokens     int64              `json:"prompt_tokens"`
	ReasoningTokens  int64              `json:"reasoning_tokens"`
	CompletionTokens int64              `json:"completion_tokens"`
	CacheReadTokens  int64              `json:"cache_read_tokens"`
	CacheObserved    bool               `json:"cache_observed"`
	Ttft             TelemetryHistogram `json:"ttft"`
	Latency          TelemetryHistogram `json:"latency"`
	EndToEnd         TelemetryHistogram `json:"end_to_end"`
	Throughput       TelemetryHistogram `json:"throughput"`
}

func (c *TelemetryCounters) Add(other TelemetryCounters) {
	c.Requests += other.Requests
	c.Failed += other.Failed
	c.UsageRequests += other.UsageRequests
	c.PromptTokens += other.PromptTokens
	c.ReasoningTokens += other.ReasoningTokens
	c.CompletionTokens += other.CompletionTokens
	c.CacheReadTokens += other.CacheReadTokens
	c.CacheObserved = c.CacheObserved || other.CacheObserved
	for i := range c.Ttft {
		c.Ttft[i] += other.Ttft[i]
		c.Latency[i] += other.Latency[i]
		c.EndToEnd[i] += other.EndToEnd[i]
		c.Throughput[i] += other.Throughput[i]
	}
}

// Each process writes one immutable row per completed hourly key. Independent
// rows sum across nodes; the random primary key makes a failed flush retry
// idempotent, without DB-specific JSON updates or read-modify-write races.
type PerfTelemetry struct {
	ID           string `gorm:"size:40;primaryKey"`
	Model        string `gorm:"size:128;index:idx_telemetry_model_ts,priority:1"`
	Group        string `gorm:"size:64"`
	Channel      int
	BucketTs     int64             `gorm:"index:idx_telemetry_model_ts,priority:2;index"`
	Counters     TelemetryCounters `gorm:"type:text;serializer:json"`
	HasOmissions bool
}

func InsertPerfTelemetry(ctx context.Context, rows []PerfTelemetry) error {
	if len(rows) == 0 {
		return nil
	}
	return DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 100).Error
}

func GetPerfTelemetry(ctx context.Context, name string, groups []string, start, end int64) ([]PerfTelemetry, error) {
	rows := make([]PerfTelemetry, 0)
	if len(groups) == 0 {
		return rows, nil
	}
	// Fail instead of returning a silently truncated distribution under extreme
	// node/cardinality counts. The public endpoint is always model/time scoped.
	db := DB.WithContext(ctx)
	selected := db.Where("model = ?", name).Where(map[string]any{"group": groups})
	err := db.Where("bucket_ts >= ? AND bucket_ts <= ?", start, end).
		Where(selected.Or("has_omissions = ?", true)).Limit(50001).Find(&rows).Error
	if err == nil && len(rows) > 50000 {
		return nil, fmt.Errorf("telemetry window exceeds the query limit")
	}
	return rows, err
}

func DeletePerfTelemetryBefore(ctx context.Context, cutoff int64) error {
	return DB.WithContext(ctx).Where("bucket_ts < ?", cutoff).Delete(&PerfTelemetry{}).Error
}
