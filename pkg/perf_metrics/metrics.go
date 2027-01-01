package perfmetrics

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/uptime"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/perf_metrics_setting"
)

var hotBuckets sync.Map
var metricsLifecycleMu sync.RWMutex

// seriesSchema is a stable client cache/schema marker. Do not change it when
// hiding fields or making response-only privacy hardening changes.
const seriesSchema = "dbcd0a3c01b55203"

func Init() {
	go flushLoop()
}

func RecordRelaySample(info *relaycommon.RelayInfo, success bool, outputTokens int64) {
	RecordRelaySampleAt(info, success, outputTokens, time.Now())
}

func RecordRelaySampleAt(info *relaycommon.RelayInfo, success bool, outputTokens int64, observedAt time.Time) {
	Record(NewRelaySample(info, success, outputTokens, nil, observedAt))
}

// RecordRelayUsage receives the original usage, never billing-normalized data.
func RecordRelayUsage(info *relaycommon.RelayInfo, usage *dto.Usage) {
	RecordRelayUsageAt(info, usage, time.Now())
}

// RecordRelayUsageAt attributes the sample to response completion time. The
// caller captures this before billing/log work queues the recorder.
func RecordRelayUsageAt(info *relaycommon.RelayInfo, usage *dto.Usage, observedAt time.Time) {
	Record(NewRelayUsageSample(info, usage, observedAt))
}

// NewRelayUsageSample copies the original upstream usage and timing at the
// response boundary. Callers can hand the immutable sample to a background
// recorder without billing/log work changing its attribution.
func NewRelayUsageSample(info *relaycommon.RelayInfo, usage *dto.Usage, observedAt time.Time) Sample {
	output := int64(0)
	if usage != nil {
		output = int64(usage.CompletionTokens)
	}
	return NewRelaySample(info, true, output, usage, observedAt)
}

func NewRelayFailureSample(info *relaycommon.RelayInfo, observedAt time.Time) Sample {
	return NewRelaySample(info, false, 0, nil, observedAt)
}

func NewRelaySample(info *relaycommon.RelayInfo, success bool, outputTokens int64, usage *dto.Usage, observedAt time.Time) Sample {
	if info == nil {
		return Sample{}
	}
	modelName := info.RequestedModelName
	if modelName == "" {
		modelName = info.OriginModelName
	}
	now := observedAt
	if now.IsZero() {
		now = time.Now()
	}
	// A successful fallback happens on a later channel attempt: measuring from
	// the request start would count the failed provider's timeout as latency and
	// TTFT of the healthy provider that actually answered.
	start := info.AttemptStartTime
	if start.IsZero() {
		start = info.StartTime
	}
	hasTtft := info.IsStream && info.HasSendResponse()
	ttftMs := int64(0)
	if hasTtft {
		ttftMs = info.FirstResponseTime.Sub(start).Milliseconds()
	}
	latencyMs := int64(0)
	if !start.IsZero() {
		latencyMs = now.Sub(start).Milliseconds()
	}
	generationMs := latencyMs
	if hasTtft {
		generationMs = now.Sub(info.FirstResponseTime).Milliseconds()
	}
	if generationMs <= 0 {
		generationMs = latencyMs
	}
	// Eligibility/quota rejection can finish routing without selecting a
	// channel. Keep model-level failure metrics without inventing a provider.
	channelID := 0
	if info.ChannelMeta != nil {
		channelID = info.ChannelId
	}
	sample := Sample{
		Model:        modelName,
		Group:        info.UsingGroup,
		ChannelId:    channelID,
		LatencyMs:    latencyMs,
		TtftMs:       ttftMs,
		HasTtft:      hasTtft,
		Success:      success,
		OutputTokens: outputTokens,
		GenerationMs: generationMs,
	}
	if !info.StartTime.IsZero() {
		sample.EndToEndMs = now.Sub(info.StartTime).Milliseconds()
	}
	if usage != nil {
		sample.HasUsage = true
		sample.PromptTokens = int64(usage.PromptTokens)
		sample.ReasoningTokens = int64(usage.CompletionTokenDetails.ReasoningTokens)
		sample.CacheReadTokens = int64(usage.PromptTokensDetails.CachedTokens)
		sample.CacheObserved = true
	}
	return sample
}

func Record(sample Sample) {
	metricsLifecycleMu.RLock()
	defer metricsLifecycleMu.RUnlock()
	setting := perf_metrics_setting.GetSetting()
	if !setting.Enabled || sample.Model == "" {
		return
	}
	if sample.Group == "" {
		sample.Group = "default"
	}
	if sample.LatencyMs < 0 {
		sample.LatencyMs = 0
	}
	recordTelemetry(sample)

	key := bucketKey{
		model:    sample.Model,
		group:    sample.Group,
		bucketTs: bucketStart(time.Now().Unix()),
	}
	actual, _ := hotBuckets.LoadOrStore(key, &atomicBucket{})
	actual.(*atomicBucket).add(sample)
	recordRedis(key, sample)
	if sample.ChannelId > 0 {
		channelKey := bucketKey{bucketTs: key.bucketTs, channelId: sample.ChannelId}
		channelActual, _ := hotBuckets.LoadOrStore(channelKey, &atomicBucket{})
		channelActual.(*atomicBucket).add(sample)
		recordRedis(channelKey, sample)
	}
}

func Query(params QueryParams) (QueryResult, error) {
	if params.Hours <= 0 {
		params.Hours = 24
	}
	if params.Hours > 24*30 {
		params.Hours = 24 * 30
	}
	endTs := time.Now().Unix()
	startTs := endTs - int64(params.Hours)*3600

	merged := map[bucketKey]counters{}
	rows, err := model.GetPerfMetrics(params.Model, params.Group, startTs, endTs)
	if err != nil {
		return QueryResult{}, err
	}
	for _, row := range rows {
		mergeCounters(merged, bucketKey{
			model:    row.ModelName,
			group:    row.Group,
			bucketTs: row.BucketTs,
		}, counters{
			requestCount:   row.RequestCount,
			successCount:   row.SuccessCount,
			totalLatencyMs: row.TotalLatencyMs,
			ttftSumMs:      row.TtftSumMs,
			ttftCount:      row.TtftCount,
			outputTokens:   row.OutputTokens,
			generationMs:   row.GenerationMs,
		})
	}

	hotBuckets.Range(func(key, value any) bool {
		k := key.(bucketKey)
		if k.channelId != 0 {
			return true
		}
		if k.model != params.Model || k.bucketTs < startTs || k.bucketTs > endTs {
			return true
		}
		if params.Group != "" && k.group != params.Group {
			return true
		}
		mergeCounters(merged, k, value.(*atomicBucket).snapshot())
		return true
	})

	return buildQueryResult(params.Model, merged), nil
}

func QuerySummaryAll(hours int, groups []string) (SummaryAllResult, error) {
	if hours <= 0 {
		hours = 24
	}
	if hours > 24*30 {
		hours = 24 * 30
	}
	endTs := time.Now().Unix()
	startTs := endTs/3600*3600 - int64(hours-1)*3600
	allowedGroups := allowedGroupSet(groups)

	rows, err := model.GetPerfMetricsSummaryBucketsAll(startTs, endTs, groups)
	if err != nil {
		return SummaryAllResult{}, err
	}

	totals := map[string]counters{}
	modelBuckets := map[string]map[int64]counters{}
	for _, row := range rows {
		value := counters{
			requestCount:   row.RequestCount,
			successCount:   row.SuccessCount,
			totalLatencyMs: row.TotalLatencyMs,
			outputTokens:   row.OutputTokens,
			generationMs:   row.GenerationMs,
		}
		mergeModelTotals(totals, row.ModelName, value)
		mergeModelBucket(modelBuckets, row.ModelName, row.BucketTs, value)
	}

	hotBuckets.Range(func(key, value any) bool {
		k := key.(bucketKey)
		if k.channelId != 0 {
			return true
		}
		if k.bucketTs < startTs || k.bucketTs > endTs {
			return true
		}
		if allowedGroups != nil {
			if _, ok := allowedGroups[k.group]; !ok {
				return true
			}
		}
		snap := value.(*atomicBucket).snapshot()
		if snap.requestCount == 0 {
			return true
		}
		mergeModelTotals(totals, k.model, snap)
		mergeModelBucket(modelBuckets, k.model, k.bucketTs, snap)
		return true
	})

	models := make([]ModelSummary, 0, len(totals))
	for name, total := range totals {
		if total.requestCount == 0 {
			continue
		}
		avgLatency := total.totalLatencyMs / total.requestCount
		avgTps := 0.0
		if total.generationMs > 0 {
			avgTps = float64(total.outputTokens) / (float64(total.generationMs) / 1000.0)
		}
		models = append(models, ModelSummary{
			ModelName:          name,
			AvgLatencyMs:       avgLatency,
			SuccessRate:        availabilityRate(modelBuckets[name]),
			AvgTps:             math.Round(avgTps*100) / 100,
			RecentSuccessRates: recentSuccessRates(modelBuckets[name], 24),
			UptimeBuckets:      alignedModelUptimeBuckets(modelBuckets[name], startTs, endTs, hourSeconds),
			RequestCount:       total.requestCount,
		})
	}
	sort.Slice(models, func(i, j int) bool {
		return models[i].RequestCount > models[j].RequestCount
	})

	return SummaryAllResult{Models: models}, nil
}

func mergeModelTotals(totals map[string]counters, modelName string, value counters) {
	if value.requestCount == 0 {
		return
	}
	current := totals[modelName]
	current.requestCount += value.requestCount
	current.successCount += value.successCount
	current.totalLatencyMs += value.totalLatencyMs
	current.ttftSumMs += value.ttftSumMs
	current.ttftCount += value.ttftCount
	current.outputTokens += value.outputTokens
	current.generationMs += value.generationMs
	totals[modelName] = current
}

func mergeModelBucket(modelBuckets map[string]map[int64]counters, modelName string, bucketTs int64, value counters) {
	if value.requestCount == 0 {
		return
	}
	if _, ok := modelBuckets[modelName]; !ok {
		modelBuckets[modelName] = map[int64]counters{}
	}
	current := modelBuckets[modelName][bucketTs]
	current.requestCount += value.requestCount
	current.successCount += value.successCount
	current.totalLatencyMs += value.totalLatencyMs
	current.ttftSumMs += value.ttftSumMs
	current.ttftCount += value.ttftCount
	current.outputTokens += value.outputTokens
	current.generationMs += value.generationMs
	modelBuckets[modelName][bucketTs] = current
}

func recentSuccessRates(buckets map[int64]counters, limit int) []float64 {
	if len(buckets) == 0 || limit <= 0 {
		return nil
	}
	timestamps := make([]int64, 0, len(buckets))
	for ts := range buckets {
		timestamps = append(timestamps, ts)
	}
	sort.Slice(timestamps, func(i, j int) bool {
		return timestamps[i] < timestamps[j]
	})
	if len(timestamps) > limit {
		timestamps = timestamps[len(timestamps)-limit:]
	}
	rates := make([]float64, 0, len(timestamps))
	for _, ts := range timestamps {
		rates = append(rates, uptime.Percent(buckets[ts].requestCount, unavailableRequests(buckets[ts])))
	}
	return rates
}

// maxUptimeBuckets bounds the answer of the summary, the panel draws a day of
// hours and a month of days and never more than that.
const maxUptimeBuckets = 24 * 31

// hourSeconds is the slot of the timeline of the summary.
//
// The card of a model draws one bar per hour of the day. The setting of the
// metrics can store a minute of counters, the answer of the summary is still a
// day of hours: the counters of the minutes are summed into their hour.
const hourSeconds int64 = 3600

// alignedUptimeBuckets returns every slot of the monitoring window with the
// success rate of the channel, a slot without requests included.
//
// The slots are aligned to the bucket of the setting and they end with the slot
// that is running now, therefore the last slot of the answer is always the
// current state of the channel. The failures of a channel appear at the time
// they happened, the panel does not have to guess where an incident belongs.
func alignedUptimeBuckets(buckets map[int64]counters, startTs int64, endTs int64, slotWidth int64) []UptimeBucket {
	return alignedBuckets(buckets, startTs, endTs, slotWidth, false)
}

// alignedModelUptimeBuckets reports the actual request success rate, not
// whether any provider answered at least once during the slot.
func alignedModelUptimeBuckets(buckets map[int64]counters, startTs int64, endTs int64, slotWidth int64) []UptimeBucket {
	return alignedBuckets(buckets, startTs, endTs, slotWidth, false)
}

func alignedBuckets(buckets map[int64]counters, startTs int64, endTs int64, slotWidth int64, availability bool) []UptimeBucket {
	width := slotWidth
	if width <= 0 {
		// The timeline of the panel is a timeline of hours: the summary is drawn
		// as a day of bars and the stored buckets of a finer setting are summed
		// into the hour that contains them. A window of minutes would cover the
		// first hours of the day only and the panel would show an empty morning
		// for every model.
		width = perf_metrics_setting.GetBucketSeconds()
	}
	if width < 3600 {
		width = 3600
	}
	if endTs <= 0 {
		endTs = time.Now().Unix()
	}
	starts := uptime.SlotStarts(startTs, endTs, width, maxUptimeBuckets)
	if len(starts) == 0 {
		return nil
	}

	// The stored buckets are aligned to the width of the setting of the moment
	// they were written, and the setting can be finer than a slot of the answer
	// (a minute of counters inside an hour of the timeline) or the setting can
	// change while the installation runs. Every stored bucket is therefore
	// summed into the slot that contains its timestamp: a slot is the sum of the
	// requests of the slot and never only the request of the one bucket whose
	// timestamp happens to equal the timestamp of the slot.
	merged := make(map[int64]counters, len(starts))
	first := starts[0]
	last := starts[len(starts)-1]
	for ts, value := range buckets {
		slot := uptime.SlotStart(ts, width)
		if slot < first || slot > last {
			continue
		}
		current := merged[slot]
		current.requestCount += value.requestCount
		current.successCount += value.successCount
		merged[slot] = current
	}

	result := make([]UptimeBucket, 0, len(starts))
	for _, ts := range starts {
		value := merged[ts]
		if availability {
			result = append(result, UptimeBucket{
				Ts:             ts,
				DurationSecond: width,
				SuccessRate:    uptime.Percent(value.requestCount, unavailableRequests(value)),
				RequestCount:   value.requestCount,
				FailedCount:    unavailableRequests(value),
			})
			continue
		}
		failures := value.requestCount - value.successCount
		if failures < 0 {
			// A bucket cannot hold more successes than requests, the guard keeps
			// a broken row from reporting a negative outage.
			failures = 0
		}
		result = append(result, UptimeBucket{
			Ts:             ts,
			DurationSecond: width,
			SuccessRate:    uptime.Percent(value.requestCount, failures),
			RequestCount:   value.requestCount,
			FailedCount:    failures,
		})
	}
	return result
}

// availabilityRate is successful requests / observed requests, weighted across
// buckets. Silence is identified separately by the request count.
func availabilityRate(buckets map[int64]counters) float64 {
	var requests int64
	var available int64
	for _, value := range buckets {
		if value.requestCount <= 0 {
			continue
		}
		requests += value.requestCount
		available += value.requestCount - unavailableRequests(value)
	}
	if requests <= 0 {
		return 0
	}
	return math.Round(float64(available)/float64(requests)*10000) / 100
}

// unavailableRequests clamps malformed stored counters without hiding partial failures.
func unavailableRequests(value counters) int64 {
	if value.requestCount <= 0 {
		return 0
	}
	return min(value.requestCount, max(int64(0), value.requestCount-value.successCount))
}

func allowedGroupSet(groups []string) map[string]struct{} {
	if groups == nil {
		return nil
	}
	allowed := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		allowed[group] = struct{}{}
	}
	return allowed
}

func bucketStart(ts int64) int64 {
	bucketSeconds := perf_metrics_setting.GetBucketSeconds()
	if bucketSeconds <= 0 {
		bucketSeconds = 3600
	}
	return ts - (ts % bucketSeconds)
}

func mergeCounters(merged map[bucketKey]counters, key bucketKey, value counters) {
	if value.requestCount == 0 {
		return
	}
	current := merged[key]
	current.requestCount += value.requestCount
	current.successCount += value.successCount
	current.totalLatencyMs += value.totalLatencyMs
	current.ttftSumMs += value.ttftSumMs
	current.ttftCount += value.ttftCount
	current.outputTokens += value.outputTokens
	current.generationMs += value.generationMs
	merged[key] = current
}

func buildQueryResult(modelName string, merged map[bucketKey]counters) QueryResult {
	groupBuckets := map[string]map[int64]counters{}
	for key, value := range merged {
		if value.requestCount == 0 {
			continue
		}
		if _, ok := groupBuckets[key.group]; !ok {
			groupBuckets[key.group] = map[int64]counters{}
		}
		groupBuckets[key.group][key.bucketTs] = value
	}

	groups := make([]string, 0, len(groupBuckets))
	for group := range groupBuckets {
		groups = append(groups, group)
	}
	sort.Strings(groups)

	results := make([]GroupResult, 0, len(groups))
	for _, group := range groups {
		buckets := groupBuckets[group]
		timestamps := make([]int64, 0, len(buckets))
		for ts := range buckets {
			timestamps = append(timestamps, ts)
		}
		sort.Slice(timestamps, func(i, j int) bool {
			return timestamps[i] < timestamps[j]
		})

		total := counters{}
		series := make([]BucketPoint, 0, len(timestamps))
		for _, ts := range timestamps {
			value := buckets[ts]
			total.requestCount += value.requestCount
			total.successCount += value.successCount
			total.totalLatencyMs += value.totalLatencyMs
			total.ttftSumMs += value.ttftSumMs
			total.ttftCount += value.ttftCount
			total.outputTokens += value.outputTokens
			total.generationMs += value.generationMs
			series = append(series, bucketPoint(ts, value))
		}

		results = append(results, GroupResult{
			Group:        group,
			AvgTtftMs:    avg(total.ttftSumMs, total.ttftCount),
			AvgLatencyMs: avg(total.totalLatencyMs, total.requestCount),
			SuccessRate:  availabilityRate(buckets),
			AvgTps:       avgTps(total),
			Series:       series,
		})
	}

	return QueryResult{
		ModelName:    modelName,
		SeriesSchema: seriesSchema,
		Groups:       results,
	}
}

func bucketPoint(ts int64, value counters) BucketPoint {
	return BucketPoint{
		Ts:           ts,
		AvgTtftMs:    avg(value.ttftSumMs, value.ttftCount),
		AvgLatencyMs: avg(value.totalLatencyMs, value.requestCount),
		SuccessRate:  uptime.Percent(value.requestCount, unavailableRequests(value)),
		AvgTps:       avgTps(value),
		RequestCount: value.requestCount,
		FailedCount:  unavailableRequests(value),
	}
}

func avg(sum int64, count int64) int64 {
	if count <= 0 {
		return 0
	}
	return sum / count
}

func avgTps(value counters) float64 {
	if value.outputTokens <= 0 || value.generationMs <= 0 {
		return 0
	}
	return float64(value.outputTokens) / (float64(value.generationMs) / 1000)
}

func recordRedis(key bucketKey, sample Sample) {
	if !common.RedisEnabled || common.RDB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	redisKey := redisBucketKey(key)
	pipe := common.RDB.TxPipeline()
	pipe.HIncrBy(ctx, redisKey, "req", 1)
	if sample.Success {
		pipe.HIncrBy(ctx, redisKey, "ok", 1)
	}
	if sample.LatencyMs > 0 {
		pipe.HIncrBy(ctx, redisKey, "lat", sample.LatencyMs)
	}
	if sample.HasTtft && sample.TtftMs >= 0 {
		pipe.HIncrBy(ctx, redisKey, "ttft", sample.TtftMs)
		pipe.HIncrBy(ctx, redisKey, "ttft_n", 1)
	}
	if sample.OutputTokens > 0 && sample.GenerationMs > 0 {
		pipe.HIncrBy(ctx, redisKey, "out", sample.OutputTokens)
		pipe.HIncrBy(ctx, redisKey, "gen_ms", sample.GenerationMs)
	}
	pipe.Expire(ctx, redisKey, time.Hour)
	_, _ = pipe.Exec(ctx)
}

func mergeRedisActiveBuckets(merged map[bucketKey]counters, params QueryParams, startTs int64, endTs int64) {
	if !common.RedisEnabled || common.RDB == nil || params.Model == "" || params.Group == "" {
		return
	}
	active := bucketStart(time.Now().Unix())
	if active < startTs || active > endTs {
		return
	}
	key := bucketKey{model: params.Model, group: params.Group, bucketTs: active}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	values, err := common.RDB.HGetAll(ctx, redisBucketKey(key)).Result()
	if err != nil || len(values) == 0 {
		return
	}
	mergeCounters(merged, key, redisCounters(values))
}

func redisBucketKey(key bucketKey) string {
	if key.channelId > 0 {
		return fmt.Sprintf("perf-ch:%d:%d", key.channelId, key.bucketTs)
	}
	return fmt.Sprintf("perf:%s:%s:%d", key.model, key.group, key.bucketTs)
}

// QueryChannelSummaryAll returns the measured uptime and throughput of every
// channel (provider) that served at least one request in the window. Channels
// without a measurement stay absent so the square can show a dash instead of a
// copied model-level number.
func QueryChannelSummaryAll(hours int) (map[int]ChannelSummary, error) {
	if hours <= 0 {
		hours = 24
	}
	if hours > 24*30 {
		hours = 24 * 30
	}
	endTs := time.Now().Unix()
	startTs := endTs - int64(hours)*3600

	rows, err := model.GetPerfMetricChannels(startTs, endTs)
	if err != nil {
		return nil, err
	}
	totals := map[int]counters{}
	buckets := map[int]map[int64]counters{}
	add := func(channelId int, bucketTs int64, value counters) {
		if channelId <= 0 || value.requestCount == 0 {
			return
		}
		current := totals[channelId]
		current.requestCount += value.requestCount
		current.successCount += value.successCount
		current.totalLatencyMs += value.totalLatencyMs
		current.ttftSumMs += value.ttftSumMs
		current.ttftCount += value.ttftCount
		current.outputTokens += value.outputTokens
		current.generationMs += value.generationMs
		totals[channelId] = current
		if _, ok := buckets[channelId]; !ok {
			buckets[channelId] = map[int64]counters{}
		}
		bucket := buckets[channelId][bucketTs]
		bucket.requestCount += value.requestCount
		bucket.successCount += value.successCount
		buckets[channelId][bucketTs] = bucket
	}
	for _, row := range rows {
		add(row.ChannelId, row.BucketTs, counters{
			requestCount: row.RequestCount,
			successCount: row.SuccessCount,
			outputTokens: row.OutputTokens,
			generationMs: row.GenerationMs,
		})
	}
	hotBuckets.Range(func(key, value any) bool {
		k := key.(bucketKey)
		if k.channelId <= 0 || k.bucketTs < startTs || k.bucketTs > endTs {
			return true
		}
		add(k.channelId, k.bucketTs, value.(*atomicBucket).snapshot())
		return true
	})

	summaries := make(map[int]ChannelSummary, len(totals))
	for channelId, total := range totals {
		if total.requestCount == 0 {
			continue
		}
		rate := float64(total.successCount) / float64(total.requestCount) * 100
		summaries[channelId] = ChannelSummary{
			ChannelId:     channelId,
			RequestCount:  total.requestCount,
			SuccessRate:   math.Round(rate*100) / 100,
			AvgTps:        math.Round(avgTps(total)*100) / 100,
			UptimeBuckets: alignedUptimeBuckets(buckets[channelId], startTs, endTs, hourSeconds),
		}
	}
	return summaries, nil
}
func ResetAll() {
	metricsLifecycleMu.Lock()
	defer metricsLifecycleMu.Unlock()
	telemetryFlushMu.Lock()
	defer telemetryFlushMu.Unlock()
	resetMemory()
}

// ResetPersistent serializes recording/flushing with the administrator reset.
// A failed DB transaction leaves the in-memory observations intact.
func ResetPersistent() error {
	metricsLifecycleMu.Lock()
	defer metricsLifecycleMu.Unlock()
	telemetryFlushMu.Lock()
	defer telemetryFlushMu.Unlock()
	if err := model.DeleteAllPerfMetrics(); err != nil {
		return err
	}
	resetMemory()
	return nil
}

func resetMemory() {
	telemetryMu.Lock()
	telemetryHot = map[telemetryKey]model.PerfTelemetry{}
	telemetryOmissions = map[int64]model.PerfTelemetry{}
	telemetryPrunedHour = 0
	telemetryMu.Unlock()
	hotBuckets.Range(func(key, value any) bool {
		hotBuckets.Delete(key)
		return true
	})
}
