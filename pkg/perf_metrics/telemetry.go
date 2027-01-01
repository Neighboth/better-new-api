package perfmetrics

import (
	"context"
	"math"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type telemetryKey struct {
	model, group string
	channel      int
	ts           int64
}

var telemetryMu sync.Mutex
var telemetryFlushMu sync.RWMutex
var telemetryHot = map[telemetryKey]model.PerfTelemetry{}
var telemetryOmissions = map[int64]model.PerfTelemetry{}
var telemetryPrunedHour int64

// At most 8192 hourly model/group/channel keys (~36 MiB of fixed histograms).
// At capacity new keys are omitted, never attributed to another model/provider.
const maxTelemetryKeys = 8192

type TelemetryPercentiles struct {
	TtftMs     map[string]*float64 `json:"ttft_ms"`
	LatencyMs  map[string]*float64 `json:"latency_ms"`
	EndToEndMs map[string]*float64 `json:"end_to_end_ms"`
	Throughput map[string]*float64 `json:"throughput_tps"`
}

type TelemetryStats struct {
	Requests         int64                `json:"requests"`
	Failed           int64                `json:"failed"`
	UsageRequests    int64                `json:"usage_requests"`
	PromptTokens     int64                `json:"prompt_tokens"`
	ReasoningTokens  int64                `json:"reasoning_tokens"`
	CompletionTokens int64                `json:"completion_tokens"`
	CacheReadTokens  int64                `json:"cache_read_tokens"`
	CacheObserved    bool                 `json:"cache_observed"`
	Availability     *float64             `json:"availability"`
	Percentiles      TelemetryPercentiles `json:"percentiles"`
}

type TelemetryPoint struct {
	Ts int64 `json:"ts"`
	TelemetryStats
}

type TelemetryProvider struct {
	Series    []TelemetryPoint `json:"series"`
	ChannelID int              `json:"channel_id"`
	Group     string           `json:"group"`
	TelemetryStats
}

type TelemetryResult struct {
	Model          string              `json:"model"`
	Method         string              `json:"percentile_method"`
	Total          TelemetryStats      `json:"total"`
	Series         []TelemetryPoint    `json:"series"`
	Providers      []TelemetryProvider `json:"providers"`
	ProviderTotals []TelemetryProvider `json:"provider_totals"`
	Incomplete     bool                `json:"incomplete"`
	Scope          string              `json:"collection_scope"`
}

func recordTelemetry(sample Sample) {
	telemetryMu.Lock()
	defer telemetryMu.Unlock()
	// Timestamp inside the same lock used by flush: a recorder waiting across
	// the hour boundary cannot modify an immutable completed-hour snapshot.
	key := telemetryKey{sample.Model, sample.Group, sample.ChannelId, time.Now().Unix() / 3600 * 3600}
	if key.ts != telemetryPrunedHour {
		// Queries expose at most 720 hours. A prolonged DB outage must not
		// retain expired distributions or an unbounded set of omission markers.
		cutoff := key.ts - 720*3600
		for oldKey := range telemetryHot {
			if oldKey.ts < cutoff {
				delete(telemetryHot, oldKey)
			}
		}
		for ts := range telemetryOmissions {
			if ts < cutoff {
				delete(telemetryOmissions, ts)
			}
		}
		telemetryPrunedHour = key.ts
	}
	row, exists := telemetryHot[key]
	if !exists {
		if len(telemetryHot) >= maxTelemetryKeys {
			if _, exists := telemetryOmissions[key.ts]; !exists {
				// One marker per omitted hour, not one unbounded key per model.
				telemetryOmissions[key.ts] = model.PerfTelemetry{ID: common.GetUUID(), BucketTs: key.ts, HasOmissions: true}
			}
			return
		}
		row = model.PerfTelemetry{ID: common.GetUUID(), Model: key.model, Group: key.group, Channel: key.channel, BucketTs: key.ts}
	}
	c := &row.Counters
	c.Requests++
	if !sample.Success {
		c.Failed++
	}
	if sample.HasUsage && sample.Success {
		c.UsageRequests++
		c.PromptTokens += min(max(sample.PromptTokens, 0), math.MaxInt32)
		reasoning := min(max(sample.ReasoningTokens, 0), max(sample.OutputTokens, 0))
		c.ReasoningTokens += min(reasoning, math.MaxInt32)
		c.CompletionTokens += min(max(sample.OutputTokens-reasoning, 0), math.MaxInt32)
		c.CacheReadTokens += min(max(sample.CacheReadTokens, 0), math.MaxInt32)
		c.CacheObserved = true
	}
	// Latency distributions describe successful completed responses; failures
	// remain in request success counts, not mixed into speed statistics.
	if sample.Success {
		if sample.LatencyMs > 0 {
			observeHistogram(&c.Latency, float64(sample.LatencyMs))
		}
		if sample.EndToEndMs > 0 {
			observeHistogram(&c.EndToEnd, float64(sample.EndToEndMs))
		}
		if sample.HasTtft {
			observeHistogram(&c.Ttft, float64(sample.TtftMs))
		}
		// Non-stream response duration does not measure token generation speed.
		if sample.HasTtft && sample.OutputTokens > 0 && sample.GenerationMs > 0 {
			observeHistogram(&c.Throughput, float64(sample.OutputTokens)*10000/float64(sample.GenerationMs))
		}
	}
	telemetryHot[key] = row
}

func observeHistogram(hist *model.TelemetryHistogram, value float64) {
	if !isFiniteNonnegative(value) {
		return
	}
	index := 0
	if value > 1 {
		index = int(math.Ceil(math.Log(value) / math.Log(1.2)))
	}
	index = min(index, len(hist)-1)
	hist[index]++
}

func isFiniteNonnegative(value float64) bool {
	return value >= 0 && !math.IsInf(value, 0) && !math.IsNaN(value)
}

func histogramPercentiles(hist model.TelemetryHistogram, scale float64) map[string]*float64 {
	result := make(map[string]*float64, 5)
	var count int64
	for _, n := range hist {
		count += n
	}
	for _, p := range []int{50, 75, 90, 95, 99} {
		key := strconv.Itoa(p)
		result[key] = nil
		if count == 0 {
			continue
		}
		rank := int64(math.Ceil(float64(count) * float64(p) / 100))
		var seen int64
		for i, n := range hist {
			seen += n
			if seen < rank {
				continue
			}
			if i < len(hist)-1 {
				value := math.Pow(1.2, float64(i)) / scale
				result[key] = &value
			}
			break
		}
	}
	return result
}

func telemetryStats(c model.TelemetryCounters) TelemetryStats {
	var rate *float64
	if c.Requests > 0 {
		value := float64(c.Requests-c.Failed) / float64(c.Requests) * 100
		rate = &value
	}
	return TelemetryStats{Requests: c.Requests, Failed: c.Failed, UsageRequests: c.UsageRequests,
		PromptTokens: c.PromptTokens, ReasoningTokens: c.ReasoningTokens, CompletionTokens: c.CompletionTokens,
		CacheReadTokens: c.CacheReadTokens, CacheObserved: c.CacheObserved,
		Availability: rate, Percentiles: TelemetryPercentiles{
			TtftMs: histogramPercentiles(c.Ttft, 1), LatencyMs: histogramPercentiles(c.Latency, 1),
			EndToEndMs: histogramPercentiles(c.EndToEnd, 1), Throughput: histogramPercentiles(c.Throughput, 10),
		}}
}

func QueryTelemetry(name string, groups []string, hours int) (TelemetryResult, error) {
	metricsLifecycleMu.RLock()
	defer metricsLifecycleMu.RUnlock()
	hours = min(max(hours, 1), 720)
	end := time.Now().Unix()
	start := end/3600*3600 - int64(hours-1)*3600
	telemetryFlushMu.RLock()
	defer telemetryFlushMu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := model.GetPerfTelemetry(ctx, name, groups, start, end)
	if err != nil {
		return TelemetryResult{}, err
	}
	allowed := allowedGroupSet(groups)
	telemetryMu.Lock()
	incomplete := false
	for ts := range telemetryOmissions {
		incomplete = incomplete || ts >= start && ts <= end
	}
	for key, row := range telemetryHot {
		_, ok := allowed[key.group]
		if key.model == name && ok && key.ts >= start && key.ts <= end {
			rows = append(rows, row)
		}
	}
	telemetryMu.Unlock()
	total := model.TelemetryCounters{}
	byTs := map[int64]model.TelemetryCounters{}
	byProvider := map[telemetryKey]model.TelemetryCounters{}
	providerHours := map[telemetryKey]map[int64]model.TelemetryCounters{}
	for _, row := range rows {
		if row.HasOmissions {
			incomplete = true
			continue
		}
		total.Add(row.Counters)
		point := byTs[row.BucketTs]
		point.Add(row.Counters)
		byTs[row.BucketTs] = point
		if row.Channel > 0 {
			// Merge histograms before calculating channel percentiles across groups.
			for _, key := range []telemetryKey{{channel: row.Channel, group: row.Group}, {channel: row.Channel, group: "all", ts: -1}} {
				provider := byProvider[key]
				provider.Add(row.Counters)
				byProvider[key] = provider
				if providerHours[key] == nil {
					providerHours[key] = map[int64]model.TelemetryCounters{}
				}
				hour := providerHours[key][row.BucketTs]
				hour.Add(row.Counters)
				providerHours[key][row.BucketTs] = hour
			}
		}
	}
	result := TelemetryResult{Model: name, Method: "histogram_upper_bound_20pct", Total: telemetryStats(total),
		Series: []TelemetryPoint{}, Providers: []TelemetryProvider{}, Incomplete: incomplete,
		Scope: "persisted_completed_hours_plus_current_process"}
	result.ProviderTotals = []TelemetryProvider{}
	for ts, value := range byTs {
		result.Series = append(result.Series, TelemetryPoint{ts, telemetryStats(value)})
	}
	sort.Slice(result.Series, func(i, j int) bool { return result.Series[i].Ts < result.Series[j].Ts })
	for key, value := range byProvider {
		provider := TelemetryProvider{ChannelID: key.channel, Group: key.group, TelemetryStats: telemetryStats(value), Series: []TelemetryPoint{}}
		for ts, counters := range providerHours[key] {
			provider.Series = append(provider.Series, TelemetryPoint{ts, telemetryStats(counters)})
		}
		sort.Slice(provider.Series, func(i, j int) bool { return provider.Series[i].Ts < provider.Series[j].Ts })
		if key.ts == -1 {
			result.ProviderTotals = append(result.ProviderTotals, provider)
		} else {
			result.Providers = append(result.Providers, provider)
		}
	}
	sort.Slice(result.Providers, func(i, j int) bool {
		if result.Providers[i].ChannelID == result.Providers[j].ChannelID {
			return result.Providers[i].Group < result.Providers[j].Group
		}
		return result.Providers[i].ChannelID < result.Providers[j].ChannelID
	})
	sort.Slice(result.ProviderTotals, func(i, j int) bool {
		return result.ProviderTotals[i].ChannelID < result.ProviderTotals[j].ChannelID
	})
	return result, nil
}

func flushTelemetry() {
	telemetryFlushMu.Lock()
	defer telemetryFlushMu.Unlock()
	telemetryMu.Lock()
	rows := make([]model.PerfTelemetry, 0)
	keys := make([]telemetryKey, 0)
	current := time.Now().Unix() / 3600 * 3600
	for key, row := range telemetryHot {
		if key.ts < current {
			rows = append(rows, row)
			keys = append(keys, key)
		}
	}
	for ts, row := range telemetryOmissions {
		if ts < current {
			rows = append(rows, row)
		}
	}
	telemetryMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := model.InsertPerfTelemetry(ctx, rows); err != nil {
		common.SysError("failed to persist model telemetry: " + err.Error())
		return
	}
	telemetryMu.Lock()
	for _, key := range keys {
		delete(telemetryHot, key)
	}
	for ts := range telemetryOmissions {
		if ts < current {
			delete(telemetryOmissions, ts)
		}
	}
	telemetryMu.Unlock()
}
