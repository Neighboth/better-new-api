package perfmetrics

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/perf_metrics_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTelemetrySeparatesModelsProvidersAndWeightsRequests(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close(); ResetAll() })
	require.NoError(t, db.AutoMigrate(&model.PerfTelemetry{}))
	setting := perf_metrics_setting.GetSetting()
	oldEnabled := setting.Enabled
	setting.Enabled = true
	t.Cleanup(func() { setting.Enabled = oldEnabled })
	ResetAll()
	Record(Sample{Model: "chat-a", Group: "default", ChannelId: 11, Success: true, LatencyMs: 100, EndToEndMs: 500, HasTtft: true, TtftMs: 20, HasUsage: true, PromptTokens: 40, ReasoningTokens: 3, OutputTokens: 10, GenerationMs: 80})
	Record(Sample{Model: "chat-a", Group: "default", ChannelId: 11, Success: false, LatencyMs: 200, EndToEndMs: 600})
	Record(Sample{Model: "chat-a", Group: "premium", ChannelId: 12, Success: true, LatencyMs: 800, EndToEndMs: 900})
	Record(Sample{Model: "other-model", Group: "default", ChannelId: 11, Success: true, LatencyMs: 1})
	result, err := QueryTelemetry("chat-a", []string{"default"}, 24)
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.Total.Requests)
	assert.Equal(t, int64(1), result.Total.Failed)
	assert.Equal(t, int64(40), result.Total.PromptTokens)
	assert.Equal(t, int64(3), result.Total.ReasoningTokens)
	assert.Equal(t, int64(7), result.Total.CompletionTokens)
	assert.Equal(t, int64(1), result.Total.UsageRequests)
	require.Len(t, result.Providers, 1)
	assert.Equal(t, 11, result.Providers[0].ChannelID)
	require.Len(t, result.Providers[0].Series, 1)
	assert.EqualValues(t, 2, result.Providers[0].Series[0].Requests)
	require.NotNil(t, result.Providers[0].Series[0].Availability)
	assert.Equal(t, 50.0, *result.Providers[0].Series[0].Availability)
	assert.Equal(t, 50.0, *result.Total.Availability)
	require.Len(t, result.ProviderTotals, 1)
	assert.Equal(t, int64(2), result.ProviderTotals[0].Requests, "provider totals obey the selected groups")
	require.NotNil(t, result.Total.Percentiles.TtftMs["50"])
	assert.InDelta(t, 20, *result.Total.Percentiles.TtftMs["50"], 4)
	assert.Greater(t, *result.Total.Percentiles.EndToEndMs["50"], *result.Total.Percentiles.LatencyMs["50"])
	// Completed hourly buckets survive a real DB round trip without duplication.
	telemetryMu.Lock()
	completed := make(map[telemetryKey]model.PerfTelemetry, len(telemetryHot))
	for key, bucket := range telemetryHot {
		key.ts = time.Now().Add(-2*time.Hour).Unix() / 3600 * 3600
		bucket.BucketTs = key.ts
		completed[key] = bucket
	}
	telemetryHot = completed
	telemetryMu.Unlock()
	flushTelemetry()
	result, err = QueryTelemetry("chat-a", []string{"default"}, 24)
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.Total.Requests)
	flushTelemetry()
	result, err = QueryTelemetry("chat-a", []string{"default"}, 24)
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.Total.Requests)
}

func TestTelemetryProviderTotalsMergeGroupDistributionsWithoutDoubleCounting(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close(); ResetAll() })
	require.NoError(t, db.AutoMigrate(&model.PerfTelemetry{}))
	ResetAll()
	recordTelemetry(Sample{Model: "grouped", Group: "default", ChannelId: 11, Success: true, LatencyMs: 100, HasTtft: true, TtftMs: 20, OutputTokens: 10, GenerationMs: 100})
	recordTelemetry(Sample{Model: "grouped", Group: "premium", ChannelId: 11, Success: false, LatencyMs: 900})
	recordTelemetry(Sample{Model: "grouped", Group: "all", ChannelId: 11, Success: true, LatencyMs: 300})
	result, err := QueryTelemetry("grouped", []string{"default", "premium", "all"}, 24)
	require.NoError(t, err)
	assert.EqualValues(t, 3, result.Total.Requests)
	require.Len(t, result.Providers, 3)
	require.Len(t, result.ProviderTotals, 1)
	provider := result.ProviderTotals[0]
	assert.EqualValues(t, 3, provider.Requests)
	assert.EqualValues(t, 1, provider.Failed)
	assert.Equal(t, result.Total.Percentiles, provider.Percentiles)
	require.Len(t, provider.Series, 1)
	assert.EqualValues(t, 3, provider.Series[0].Requests)
	assert.InDelta(t, 66.6667, *provider.Availability, 0.001)
}

func TestTelemetryMissingTimingsDoNotBecomeZeroMillisecondMeasurements(t *testing.T) {
	ResetAll()
	t.Cleanup(ResetAll)
	recordTelemetry(Sample{Model: "untimed", Success: true})
	telemetryMu.Lock()
	var total model.TelemetryCounters
	for _, row := range telemetryHot {
		total.Add(row.Counters)
	}
	telemetryMu.Unlock()
	result := telemetryStats(total)
	assert.Equal(t, int64(1), result.Requests)
	for _, percentile := range []string{"50", "75", "90", "95", "99"} {
		assert.Nil(t, result.Percentiles.LatencyMs[percentile])
		assert.Nil(t, result.Percentiles.EndToEndMs[percentile])
	}
}

func TestTelemetryResetDeletesPersistedDistributions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close(); ResetAll() })
	require.NoError(t, db.AutoMigrate(&model.PerfMetric{}, &model.PerfMetricChannel{}, &model.PerfTelemetry{}))
	require.NoError(t, db.Create(&model.PerfTelemetry{ID: "old-row", Model: "chat-a", Counters: model.TelemetryCounters{Requests: 3}}).Error)
	require.NoError(t, model.DeleteAllPerfMetrics())
	var count int64
	require.NoError(t, db.Model(&model.PerfTelemetry{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestTelemetryEmptyDistributionsAreUnavailableNotAverages(t *testing.T) {
	result := telemetryStats(model.TelemetryCounters{})
	assert.Nil(t, result.Availability)
	for _, p := range []string{"50", "75", "90", "95", "99"} {
		assert.Nil(t, result.Percentiles.TtftMs[p])
		assert.Nil(t, result.Percentiles.Throughput[p])
		assert.Nil(t, result.Percentiles.EndToEndMs[p])
	}
}

func TestTelemetryPercentilesReflectTheObservedDistribution(t *testing.T) {
	ResetAll()
	t.Cleanup(ResetAll)
	for _, latency := range []int64{10, 20, 30, 40, 50, 60, 70, 80, 90, 1000} {
		recordTelemetry(Sample{Model: "distributed", Success: true, LatencyMs: latency, EndToEndMs: latency * 2})
	}
	var total model.TelemetryCounters
	for _, row := range telemetryHot {
		total.Add(row.Counters)
	}
	p := telemetryStats(total).Percentiles.LatencyMs
	for key, minimum := range map[string]float64{"50": 50, "75": 80, "90": 90, "95": 1000, "99": 1000} {
		require.NotNil(t, p[key])
		assert.GreaterOrEqual(t, *p[key], minimum)
		assert.LessOrEqual(t, *p[key], minimum*1.2)
	}
}

func TestTelemetryOmissionSurvivesFlushAndExpiredMemoryIsPruned(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close(); ResetAll() })
	require.NoError(t, db.AutoMigrate(&model.PerfTelemetry{}))
	ResetAll()
	hour := time.Now().Unix() / 3600 * 3600
	telemetryOmissions[hour-3600] = model.PerfTelemetry{ID: "omitted-hour", BucketTs: hour - 3600, HasOmissions: true}
	telemetryOmissions[hour-800*3600] = model.PerfTelemetry{ID: "expired", BucketTs: hour - 800*3600, HasOmissions: true}
	recordTelemetry(Sample{Model: "chat-a", Group: "default", Success: true})
	assert.NotContains(t, telemetryOmissions, hour-800*3600, "DB failure must not grow memory beyond the public history window")
	flushTelemetry()
	ResetAll()
	result, err := QueryTelemetry("chat-a", []string{"default"}, 24)
	require.NoError(t, err)
	assert.True(t, result.Incomplete, "capacity loss must not disappear after persistence or restart")
	assert.Zero(t, result.Total.Requests, "an omission marker is not a fabricated request")
}

func TestTelemetryWindowContainsExactlyTheRequestedHourlySlots(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close(); ResetAll() })
	require.NoError(t, db.AutoMigrate(&model.PerfTelemetry{}))
	ResetAll()
	hour := time.Now().Unix() / 3600 * 3600
	require.NoError(t, db.Create(&[]model.PerfTelemetry{
		{ID: "previous-hour", Model: "chat-a", Group: "default", BucketTs: hour - 3600, Counters: model.TelemetryCounters{Requests: 7}},
		{ID: "current-hour", Model: "chat-a", Group: "default", BucketTs: hour, Counters: model.TelemetryCounters{Requests: 2}},
	}).Error)
	result, err := QueryTelemetry("chat-a", []string{"default"}, 1)
	require.NoError(t, err)
	assert.Equal(t, int64(2), result.Total.Requests)
	require.Len(t, result.Series, 1)
	assert.Equal(t, hour, result.Series[0].Ts)
}

func TestPersistentResetPreservesMemoryAndRowsOnFailureAndClearsBothAfterSuccess(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = sqlDB.Close(); ResetAll() })
	ResetAll()
	require.NoError(t, db.AutoMigrate(&model.PerfMetric{}, &model.PerfTelemetry{}))
	require.NoError(t, db.Create(&model.PerfMetric{ModelName: "chat-a", Group: "default", BucketTs: 1, RequestCount: 3}).Error)
	recordTelemetry(Sample{Model: "chat-a", Group: "default", Success: true})
	// Missing channel table makes the multi-table transaction fail after its
	// first DELETE. Neither persisted nor unflushed observations may be lost.
	require.Error(t, ResetPersistent())
	var count int64
	require.NoError(t, db.Model(&model.PerfMetric{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)
	assert.Len(t, telemetryHot, 1)
	require.NoError(t, db.AutoMigrate(&model.PerfMetricChannel{}))
	require.NoError(t, ResetPersistent())
	require.NoError(t, db.Model(&model.PerfMetric{}).Count(&count).Error)
	assert.Zero(t, count)
	assert.Empty(t, telemetryHot)
}
