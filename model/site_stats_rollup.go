package model

import (
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// SiteStatsHourlyRollup stores pre-aggregated hourly metrics for completed UTC
// hours so admin statistics pages load instantaneously without rescanning
// millions of historical rows in `logs`. The current in-progress hour is always
// queried live and merged on top, keeping dashboards 100% real-time.
type SiteStatsHourlyRollup struct {
	BucketHour       int64 `gorm:"primaryKey;column:bucket_hour" json:"bucket_hour"`
	Requests         int64 `gorm:"column:requests" json:"requests"`
	Tokens           int64 `gorm:"column:tokens" json:"tokens"`
	PromptTokens     int64 `gorm:"column:prompt_tokens" json:"prompt_tokens"`
	CompletionTokens int64 `gorm:"column:completion_tokens" json:"completion_tokens"`
	Quota            int64 `gorm:"column:quota" json:"quota"`
	UniqueUsers      int64 `gorm:"column:unique_users" json:"unique_users"`
	ByogRequests     int64 `gorm:"column:byog_requests" json:"byog_requests"`
	Errors           int64 `gorm:"column:errors" json:"errors"`
	TotalUseTime     int64 `gorm:"column:total_use_time" json:"total_use_time"`
	UpdatedAt        int64 `gorm:"column:updated_at;index" json:"updated_at"`
}

func (SiteStatsHourlyRollup) TableName() string {
	return "site_stats_hourly_rollups"
}

var (
	siteStatsRollupMu      sync.Mutex
	siteStatsRollupReady   bool
	siteStatsRollupCutoff  int64 // exclusive upper bound of rolled-up completed hours
)

func (f SiteStatsFilter) isUnfilteredForRollup() bool {
	return len(f.UserIds) == 0 &&
		len(f.ExcludeUserIds) == 0 &&
		f.ModelName == "" &&
		f.ChannelId == 0 &&
		f.Group == ""
}

// SyncSiteStatsHourlyRollup incrementally rolls up completed UTC hours from
// `logs` into `site_stats_hourly_rollups`. Already-rolled hours are skipped so
// each tick only scans newly completed hours.
func SyncSiteStatsHourlyRollup() error {
	if DB == nil || LOG_DB == nil {
		return nil
	}
	if !DB.Migrator().HasTable(&SiteStatsHourlyRollup{}) {
		if err := DB.AutoMigrate(&SiteStatsHourlyRollup{}); err != nil {
			return err
		}
	}

	siteStatsRollupMu.Lock()
	defer siteStatsRollupMu.Unlock()

	now := time.Now().Unix()
	currentHourStart := now - (now % 3600)

	var maxBucket int64
	_ = DB.Model(&SiteStatsHourlyRollup{}).Select("COALESCE(MAX(bucket_hour), 0)").Scan(&maxBucket).Error

	var startHour int64
	if maxBucket > 0 {
		// Re-aggregate the last completed hour once to catch any late writes.
		startHour = maxBucket
	} else {
		firstTs, _ := GetSiteStatsFirstLogTimestamp()
		minAllowed := currentHourStart - 365*86400
		if firstTs <= 0 || firstTs < minAllowed {
			startHour = minAllowed
		} else {
			startHour = firstTs - (firstTs % 3600)
		}
	}
	if startHour >= currentHourStart {
		siteStatsRollupCutoff = currentHourStart
		siteStatsRollupReady = true
		return nil
	}

	// Process in 7-day chunks so individual queries stay fast and memory-light.
	const chunkSpan = int64(7 * 86400)
	for chunkStart := startHour; chunkStart < currentHourStart; chunkStart += chunkSpan {
		chunkEnd := chunkStart + chunkSpan
		if chunkEnd > currentHourStart {
			chunkEnd = currentHourStart
		}
		if err := rollupLogsChunk(chunkStart, chunkEnd, now); err != nil {
			return err
		}
	}

	siteStatsRollupCutoff = currentHourStart
	siteStatsRollupReady = true
	return nil
}

func rollupLogsChunk(startTs, endTs, updatedAt int64) error {
	hourExpr := "created_at - (created_at % 3600)"

	type consumeRow struct {
		BucketHour       int64 `gorm:"column:bucket_hour"`
		Requests         int64 `gorm:"column:requests"`
		Tokens           int64 `gorm:"column:tokens"`
		PromptTokens     int64 `gorm:"column:prompt_tokens"`
		CompletionTokens int64 `gorm:"column:completion_tokens"`
		Quota            int64 `gorm:"column:quota"`
		UniqueUsers      int64 `gorm:"column:unique_users"`
		TotalUseTime     int64 `gorm:"column:total_use_time"`
	}
	var consumeRows []consumeRow
	if err := LOG_DB.Table("logs").
		Select(hourExpr+" AS bucket_hour, COUNT(*) AS requests, "+
			"COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens, "+
			"COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens, "+
			"COALESCE(SUM(completion_tokens), 0) AS completion_tokens, "+
			"COALESCE(SUM(quota), 0) AS quota, "+
			"COUNT(DISTINCT user_id) AS unique_users, "+
			"COALESCE(SUM(use_time), 0) AS total_use_time").
		Where("type = ? AND created_at >= ? AND created_at < ?", LogTypeConsume, startTs, endTs).
		Group(hourExpr).
		Scan(&consumeRows).Error; err != nil {
		return err
	}

	byMap := map[int64]*SiteStatsHourlyRollup{}
	getOrCreate := func(h int64) *SiteStatsHourlyRollup {
		r, ok := byMap[h]
		if !ok {
			r = &SiteStatsHourlyRollup{BucketHour: h, UpdatedAt: updatedAt}
			byMap[h] = r
		}
		return r
	}

	for _, c := range consumeRows {
		r := getOrCreate(c.BucketHour)
		r.Requests = c.Requests
		r.Tokens = c.Tokens
		r.PromptTokens = c.PromptTokens
		r.CompletionTokens = c.CompletionTokens
		r.Quota = c.Quota
		r.UniqueUsers = c.UniqueUsers
		r.TotalUseTime = c.TotalUseTime
	}

	var byogRows []SiteStatsCount
	if err := LOG_DB.Table("logs").
		Select(hourExpr+" AS bucket, COUNT(*) AS count").
		Where("type = ? AND channel_id = 0 AND created_at >= ? AND created_at < ? AND other LIKE ?", LogTypeConsume, startTs, endTs, byogLogLikePattern).
		Group(hourExpr).
		Scan(&byogRows).Error; err == nil {
		for _, b := range byogRows {
			getOrCreate(b.Bucket).ByogRequests = b.Count
		}
	}

	var errRows []SiteStatsCount
	if err := LOG_DB.Table("logs").
		Select(hourExpr+" AS bucket, COUNT(*) AS count").
		Where("type = ? AND created_at >= ? AND created_at < ?", LogTypeError, startTs, endTs).
		Group(hourExpr).
		Scan(&errRows).Error; err == nil {
		for _, e := range errRows {
			getOrCreate(e.Bucket).Errors = e.Count
		}
	}

	if len(byMap) == 0 {
		return nil
	}

	// Upsert each rolled-up hour cleanly across SQLite, MySQL, and PostgreSQL.
	for _, row := range byMap {
		if err := DB.Save(row).Error; err != nil {
			common.SysError(fmt.Sprintf("site stats hourly rollup save failed (hour=%d): %v", row.BucketHour, err))
		}
	}
	return nil
}

// GetSiteStatsRollupCutoff returns the exclusive upper timestamp of completed
// rolled-up hours if the rollup table is populated and ready.
func GetSiteStatsRollupCutoff() (int64, bool) {
	siteStatsRollupMu.Lock()
	defer siteStatsRollupMu.Unlock()
	return siteStatsRollupCutoff, siteStatsRollupReady && siteStatsRollupCutoff > 0
}

// GetSiteStatsSeriesHybrid reads completed hours from site_stats_hourly_rollups
// and merges the current live un-rolled hour directly from `logs`.
func GetSiteStatsSeriesHybrid(f SiteStatsFilter, divSeconds int64) ([]SiteStatsBucket, bool, error) {
	cutoff, ready := GetSiteStatsRollupCutoff()
	if !ready || !f.isUnfilteredForRollup() || f.StartTs <= 0 || f.StartTs >= cutoff {
		return nil, false, nil
	}
	rollupEnd := f.EndTs
	if rollupEnd == 0 || rollupEnd > cutoff {
		rollupEnd = cutoff
	}

	expr := bucketExpr("bucket_hour", f.TzOffsetSec, divSeconds)
	var rollupRows []SiteStatsBucket
	if err := DB.Table("site_stats_hourly_rollups").
		Select(expr+" AS bucket, COALESCE(SUM(requests), 0) AS requests, "+
			"COALESCE(SUM(tokens), 0) AS tokens, "+
			"COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens, "+
			"COALESCE(SUM(completion_tokens), 0) AS completion_tokens, "+
			"COALESCE(SUM(quota), 0) AS quota, "+
			"COALESCE(MAX(unique_users), 0) AS unique_users, "+
			"COALESCE(SUM(byog_requests), 0) AS byog_requests").
		Where("bucket_hour >= ? AND bucket_hour < ?", f.StartTs, rollupEnd).
		Group(expr).
		Order("bucket ASC").
		Scan(&rollupRows).Error; err != nil {
		return nil, false, err
	}

	merged := make(map[int64]*SiteStatsBucket, len(rollupRows)+2)
	order := make([]int64, 0, len(rollupRows)+2)
	for i := range rollupRows {
		r := rollupRows[i]
		merged[r.Bucket] = &r
		order = append(order, r.Bucket)
	}

	// Live delta for the current un-rolled hour(s) so numbers are always 100% real-time.
	if f.EndTs == 0 || f.EndTs > cutoff {
		liveFilter := f
		liveFilter.StartTs = cutoff
		liveRows, err := GetSiteStatsSeries(liveFilter, divSeconds)
		if err != nil {
			return nil, false, err
		}
		for _, lr := range liveRows {
			if existing, ok := merged[lr.Bucket]; ok {
				existing.Requests += lr.Requests
				existing.Tokens += lr.Tokens
				existing.PromptTokens += lr.PromptTokens
				existing.CompletionTokens += lr.CompletionTokens
				existing.Quota += lr.Quota
				if lr.UniqueUsers > existing.UniqueUsers {
					existing.UniqueUsers = lr.UniqueUsers
				}
				existing.ByogRequests += lr.ByogRequests
			} else {
				cp := lr
				merged[lr.Bucket] = &cp
				order = append(order, lr.Bucket)
			}
		}
	}

	out := make([]SiteStatsBucket, 0, len(order))
	for _, b := range order {
		out = append(out, *merged[b])
	}
	return out, true, nil
}

// GetSiteStatsErrorsHybrid merges rolled-up completed hourly errors with live current-hour errors.
func GetSiteStatsErrorsHybrid(f SiteStatsFilter, divSeconds int64) ([]SiteStatsCount, bool, error) {
	cutoff, ready := GetSiteStatsRollupCutoff()
	if !ready || !f.isUnfilteredForRollup() || f.StartTs <= 0 || f.StartTs >= cutoff {
		return nil, false, nil
	}
	rollupEnd := f.EndTs
	if rollupEnd == 0 || rollupEnd > cutoff {
		rollupEnd = cutoff
	}
	expr := bucketExpr("bucket_hour", f.TzOffsetSec, divSeconds)
	var rows []SiteStatsCount
	if err := DB.Table("site_stats_hourly_rollups").
		Select(expr+" AS bucket, COALESCE(SUM(errors), 0) AS count").
		Where("bucket_hour >= ? AND bucket_hour < ? AND errors > 0", f.StartTs, rollupEnd).
		Group(expr).
		Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	merged := make(map[int64]int64, len(rows)+2)
	for _, r := range rows {
		merged[r.Bucket] += r.Count
	}
	if f.EndTs == 0 || f.EndTs > cutoff {
		liveFilter := f
		liveFilter.StartTs = cutoff
		if liveRows, err := GetSiteStatsErrorSeries(liveFilter, divSeconds); err == nil {
			for _, lr := range liveRows {
				merged[lr.Bucket] += lr.Count
			}
		}
	}
	out := make([]SiteStatsCount, 0, len(merged))
	for b, c := range merged {
		out = append(out, SiteStatsCount{Bucket: b, Count: c})
	}
	return out, true, nil
}

// GetSiteStatsHourOfDayHybrid merges rolled-up completed hours with live current-hour counts.
func GetSiteStatsHourOfDayHybrid(f SiteStatsFilter) ([]SiteStatsCount, bool, error) {
	cutoff, ready := GetSiteStatsRollupCutoff()
	if !ready || !f.isUnfilteredForRollup() || f.StartTs <= 0 || f.StartTs >= cutoff {
		return nil, false, nil
	}
	rollupEnd := f.EndTs
	if rollupEnd == 0 || rollupEnd > cutoff {
		rollupEnd = cutoff
	}
	expr := hourOfDayExpr("bucket_hour", f.TzOffsetSec)
	var rows []SiteStatsCount
	if err := DB.Table("site_stats_hourly_rollups").
		Select(expr+" AS bucket, COALESCE(SUM(requests), 0) AS count").
		Where("bucket_hour >= ? AND bucket_hour < ?", f.StartTs, rollupEnd).
		Group(expr).
		Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	merged := make(map[int64]int64, 24)
	for _, r := range rows {
		merged[r.Bucket] += r.Count
	}
	if f.EndTs == 0 || f.EndTs > cutoff {
		liveFilter := f
		liveFilter.StartTs = cutoff
		if liveRows, err := GetSiteStatsHourOfDay(liveFilter); err == nil {
			for _, lr := range liveRows {
				merged[lr.Bucket] += lr.Count
			}
		}
	}
	out := make([]SiteStatsCount, 0, len(merged))
	for b, c := range merged {
		out = append(out, SiteStatsCount{Bucket: b, Count: c})
	}
	return out, true, nil
}
