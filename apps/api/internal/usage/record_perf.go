package usage

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/internal/common"
	"github.com/QuantumNous/new-api/internal/common/dbx"
	relaycommon "github.com/QuantumNous/new-api/internal/relay/common"
)

type Store interface {
	Record(sample Sample)
	Query(params QueryParams) (QueryResult, error)
}

type Sample struct {
	Model        string
	Group        string
	LatencyMs    int64
	TtftMs       int64
	HasTtft      bool
	Success      bool
	OutputTokens int64
	GenerationMs int64
}

type QueryParams struct {
	Model string
	Group string
	Hours int
}

type BucketPoint struct {
	Ts           int64   `json:"ts"`
	AvgTtftMs    int64   `json:"avg_ttft_ms"`
	AvgLatencyMs int64   `json:"avg_latency_ms"`
	SuccessRate  float64 `json:"success_rate"`
	AvgTps       float64 `json:"avg_tps"`
}

type GroupResult struct {
	Group        string        `json:"group"`
	AvgTtftMs    int64         `json:"avg_ttft_ms"`
	AvgLatencyMs int64         `json:"avg_latency_ms"`
	SuccessRate  float64       `json:"success_rate"`
	AvgTps       float64       `json:"avg_tps"`
	Series       []BucketPoint `json:"series"`
}

type QueryResult struct {
	ModelName    string        `json:"model_name"`
	SeriesSchema string        `json:"series_schema"`
	Groups       []GroupResult `json:"groups"`
}

type ModelSummary struct {
	ModelName          string    `json:"model_name"`
	AvgLatencyMs       *int64    `json:"avg_latency_ms"`
	SuccessRate        float64   `json:"success_rate"`
	AvgTps             float64   `json:"avg_tps"`
	RecentSuccessRates []float64 `json:"recent_success_rates,omitempty"`
	// Source identifies the signals used for the summary success rate.
	Source string `json:"source"`
	// RecentSeries is a downsampled latency/success timeline over the query
	// window (last RecentSeriesPoints hourly buckets). It lets the model
	// square draw per-card trend charts from the single summary request.
	RecentSeries []ModelRecentPoint `json:"recent_series,omitempty"`
	RequestCount int64              `json:"-"`
}

// ProbeBucket is one hourly bucket of probe-derived availability outcomes for
// a model. Probes no longer send requests: each bucket aggregates the
// real-traffic outcomes the probe run observed for the unit in that hour.
type ProbeBucket struct {
	Model          string
	BucketTs       int64
	TotalCount     int64
	SuccessCount   int64
	TotalLatencyMs int64
	// AvgLatencyMs is the latency averaged over the observations that carried
	// one, already combined by static route weight across channels. Kept as a
	// direct field so the weighted mean never needs to be smuggled through
	// TotalLatencyMs (which would overflow for large latencies).
	AvgLatencyMs int64
	// AvgTtftMs is the weighted mean first-token latency when upstream
	// reported one; 0 means no TTFT evidence.
	AvgTtftMs int64
	// StaticWeight is the route's static weight for this (channel, model) unit.
	// Zero means no route is configured; WeightedRate then falls back to a
	// plain mean so a channel without weights is not dropped.
	StaticWeight float64
}

// UpstreamHealthPoint is one channel/model request-derived health signal:
// ewma_score from channel_model_health, rescaled to a 0-100 success rate.
// ObservedAt marks the latest score update behind the estimate.
type UpstreamHealthPoint struct {
	Model      string
	ChannelID  int
	Rate       float64 // 0-100
	LatencyMs  int64
	ObservedAt int64   // Unix seconds
	Weight     float64 // static route weight for weighted averaging
}

// ModelRecentPoint is one hourly bucket of a model's latency and success rate.
// Nil values mean the hour has no sample at all; the chart draws a gap rather
// than a fabricated healthy point. Source says which measurement filled it.
type ModelRecentPoint struct {
	Ts          int64    `json:"ts"`
	LatencyMs   *int64   `json:"latency_ms"`
	SuccessRate *float64 `json:"success_rate"`
	Source      string   `json:"source"`
}

type SummaryAllResult struct {
	Models []ModelSummary `json:"models"`
}

type bucketKey struct {
	model    string
	group    string
	bucketTs int64
}

type counters struct {
	requestCount   int64
	successCount   int64
	totalLatencyMs int64
	ttftSumMs      int64
	ttftCount      int64
	outputTokens   int64
	generationMs   int64
}

type atomicBucket struct {
	requestCount   atomic.Int64
	successCount   atomic.Int64
	totalLatencyMs atomic.Int64
	ttftSumMs      atomic.Int64
	ttftCount      atomic.Int64
	outputTokens   atomic.Int64
	generationMs   atomic.Int64
}

func (b *atomicBucket) add(sample Sample) {
	b.requestCount.Add(1)
	if sample.Success {
		b.successCount.Add(1)
	}
	if sample.LatencyMs > 0 {
		b.totalLatencyMs.Add(sample.LatencyMs)
	}
	if sample.HasTtft && sample.TtftMs >= 0 {
		// A first token can never arrive after the request finished, so a TTFT
		// above the sample's own latency is corrupt (e.g. a retry that reused
		// the original StartTime). Drop it instead of poisoning the average.
		if sample.LatencyMs <= 0 || sample.TtftMs <= sample.LatencyMs {
			b.ttftSumMs.Add(sample.TtftMs)
			b.ttftCount.Add(1)
		}
	}
	if sample.OutputTokens > 0 && sample.GenerationMs > 0 {
		b.outputTokens.Add(sample.OutputTokens)
		b.generationMs.Add(sample.GenerationMs)
	}
}

func (b *atomicBucket) snapshot() counters {
	return counters{
		requestCount:   b.requestCount.Load(),
		successCount:   b.successCount.Load(),
		totalLatencyMs: b.totalLatencyMs.Load(),
		ttftSumMs:      b.ttftSumMs.Load(),
		ttftCount:      b.ttftCount.Load(),
		outputTokens:   b.outputTokens.Load(),
		generationMs:   b.generationMs.Load(),
	}
}

func (b *atomicBucket) drain() counters {
	return counters{
		requestCount:   b.requestCount.Swap(0),
		successCount:   b.successCount.Swap(0),
		totalLatencyMs: b.totalLatencyMs.Swap(0),
		ttftSumMs:      b.ttftSumMs.Swap(0),
		ttftCount:      b.ttftCount.Swap(0),
		outputTokens:   b.outputTokens.Swap(0),
		generationMs:   b.generationMs.Swap(0),
	}
}

func (b *atomicBucket) addCounters(c counters) {
	if c.requestCount != 0 {
		b.requestCount.Add(c.requestCount)
	}
	if c.successCount != 0 {
		b.successCount.Add(c.successCount)
	}
	if c.totalLatencyMs != 0 {
		b.totalLatencyMs.Add(c.totalLatencyMs)
	}
	if c.ttftSumMs != 0 {
		b.ttftSumMs.Add(c.ttftSumMs)
	}
	if c.ttftCount != 0 {
		b.ttftCount.Add(c.ttftCount)
	}
	if c.outputTokens != 0 {
		b.outputTokens.Add(c.outputTokens)
	}
	if c.generationMs != 0 {
		b.generationMs.Add(c.generationMs)
	}
}

// PerfMetric stores aggregated relay performance metrics for the model square.
type PerfMetric struct {
	Id             int    `json:"id" gorm:"primaryKey"`
	ModelName      string `json:"model_name" gorm:"size:128;uniqueIndex:idx_perf_model_group_bucket,priority:1"`
	Group          string `json:"group" gorm:"column:group;size:64;uniqueIndex:idx_perf_model_group_bucket,priority:2"`
	BucketTs       int64  `json:"bucket_ts" gorm:"uniqueIndex:idx_perf_model_group_bucket,priority:3;index:idx_perf_bucket_ts"`
	RequestCount   int64  `json:"-" gorm:"default:0"`
	SuccessCount   int64  `json:"-" gorm:"default:0"`
	TotalLatencyMs int64  `json:"-" gorm:"default:0"`
	TtftSumMs      int64  `json:"-" gorm:"default:0"`
	TtftCount      int64  `json:"-" gorm:"default:0"`
	OutputTokens   int64  `json:"-" gorm:"default:0"`
	GenerationMs   int64  `json:"-" gorm:"default:0"`
}

func (PerfMetric) TableName() string {
	return "perf_metrics"
}

type PerfMetricSummary struct {
	ModelName      string `json:"model_name"`
	RequestCount   int64  `json:"request_count"`
	SuccessCount   int64  `json:"success_count"`
	TotalLatencyMs int64  `json:"total_latency_ms"`
	OutputTokens   int64  `json:"output_tokens"`
	GenerationMs   int64  `json:"generation_ms"`
}

type PerfMetricSummaryBucket struct {
	ModelName      string `json:"model_name"`
	BucketTs       int64  `json:"bucket_ts"`
	RequestCount   int64  `json:"request_count"`
	SuccessCount   int64  `json:"success_count"`
	TotalLatencyMs int64  `json:"total_latency_ms"`
	OutputTokens   int64  `json:"output_tokens"`
	GenerationMs   int64  `json:"generation_ms"`
}

// Persistence hooks for flushing and querying aggregated metric buckets.
// They are wired from the perf_metrics store in store_perf_metrics.go.
// Callers may assume the hooks are set before the first flush or query:
// both are triggered after application startup.
var (
	UpsertMetricFn        func(metric *PerfMetric) error
	DeleteMetricsBeforeFn func(cutoffTs int64) error
	QueryMetricRowsFn     func(modelName, group string, startTs, endTs int64) ([]PerfMetric, error)
	QuerySummaryBucketsFn func(startTs, endTs int64, groups []string) ([]PerfMetricSummaryBucket, error)
)

// Records owned by this domain register themselves for AutoMigrate.
func init() {
	dbx.RegisterMigrations(
		dbx.Migration{Model: &PerfMetric{}, Name: "PerfMetric"},
	)
}

var hotBuckets sync.Map

// seriesSchema is a stable client cache/schema marker. Do not change it when
// hiding fields or making response-only privacy hardening changes.
const seriesSchema = "dbcd0a3c01b55203"

func Init() {
	go flushLoop()
}

func RecordRelaySample(info *relaycommon.RelayInfo, success bool, outputTokens int64) {
	if info == nil {
		return
	}
	now := time.Now()
	hasTtft := info.IsStream && info.HasSendResponse()
	ttftMs := int64(0)
	if hasTtft {
		ttftMs = info.FirstResponseTime.Sub(info.StartTime).Milliseconds()
	}
	latencyMs := now.Sub(info.StartTime).Milliseconds()
	generationMs := latencyMs
	if hasTtft {
		generationMs = now.Sub(info.FirstResponseTime).Milliseconds()
	}
	if generationMs <= 0 {
		generationMs = latencyMs
	}
	Record(Sample{
		Model:        info.OriginModelName,
		Group:        info.UsingGroup,
		LatencyMs:    latencyMs,
		TtftMs:       ttftMs,
		HasTtft:      hasTtft,
		Success:      success,
		OutputTokens: outputTokens,
		GenerationMs: generationMs,
	})
}

func Record(sample Sample) {
	setting := GetSetting()
	if !setting.Enabled || sample.Model == "" {
		return
	}
	if sample.Group == "" {
		sample.Group = "default"
	}
	if sample.LatencyMs < 0 {
		sample.LatencyMs = 0
	}

	key := bucketKey{
		model:    sample.Model,
		group:    sample.Group,
		bucketTs: bucketStart(time.Now().Unix()),
	}
	actual, _ := hotBuckets.LoadOrStore(key, &atomicBucket{})
	actual.(*atomicBucket).add(sample)
	recordRedis(key, sample)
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
	rows, err := QueryMetricRowsFn(params.Model, params.Group, startTs, endTs)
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

func QuerySummaryAll(hours int, groups []string, probeBuckets []ProbeBucket, upstreamPoints []UpstreamHealthPoint) (SummaryAllResult, error) {
	if hours <= 0 {
		hours = 24
	}
	if hours > 24*30 {
		hours = 24 * 30
	}
	endTs := time.Now().Unix()
	startTs := endTs - int64(hours)*3600
	allowedGroups := allowedGroupSet(groups)

	rows, err := QuerySummaryBucketsFn(startTs, endTs, groups)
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

	// Upstream health is a request-derived snapshot per (channel, model). Only
	// observations inside the window count. The model rate is the static-weight
	// average of its channel rates: Σ(rate×weight)/Σweight. Zero weight carries
	// no prior in routing, so it carries none in the display either.
	upstreamByModel := map[string][]UpstreamHealthPoint{}
	upstreamLatencySum := map[string]float64{}
	upstreamLatencyCount := map[string]int{}
	for _, point := range upstreamPoints {
		if point.ObservedAt > 0 && (point.ObservedAt < startTs || point.ObservedAt > endTs) {
			continue
		}
		upstreamByModel[point.Model] = append(upstreamByModel[point.Model], point)
		if point.LatencyMs > 0 {
			upstreamLatencySum[point.Model] += float64(point.LatencyMs)
			upstreamLatencyCount[point.Model]++
		}
	}
	upstreamRateByModel := map[string]float64{}
	upstreamLatencyByModel := map[string]*int64{}
	for model, points := range upstreamByModel {
		upstreamRateByModel[model] = UpstreamRateWeighted(points)
		if upstreamLatencyCount[model] > 0 {
			latency := int64(upstreamLatencySum[model] / float64(upstreamLatencyCount[model]))
			upstreamLatencyByModel[model] = &latency
		}
	}
	upstreamCount := make(map[string]int, len(upstreamByModel))
	for model, points := range upstreamByModel {
		upstreamCount[model] = len(points)
	}

	// Pool probe outcomes per model: a probe-only model's rate is its own
	// pooled success ratio, not a sibling's.
	probesByModel := map[string]map[int64]ProbeBucket{}
	probeTotals := map[string]ProbeBucket{}
	for _, probe := range probeBuckets {
		if probe.TotalCount <= 0 {
			continue
		}
		if _, ok := probesByModel[probe.Model]; !ok {
			probesByModel[probe.Model] = map[int64]ProbeBucket{}
		}
		probesByModel[probe.Model][probe.BucketTs] = probe
		total := probeTotals[probe.Model]
		total.TotalCount += probe.TotalCount
		total.SuccessCount += probe.SuccessCount
		total.TotalLatencyMs += probe.AvgLatencyMs * probe.TotalCount
		probeTotals[probe.Model] = total
	}

	modelNames := make([]string, 0, len(totals)+len(probeTotals)+len(upstreamCount))
	seen := make(map[string]struct{}, len(totals)+len(probeTotals)+len(upstreamCount))
	for name := range totals {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		modelNames = append(modelNames, name)
	}
	for name := range probeTotals {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		modelNames = append(modelNames, name)
	}
	for name := range upstreamCount {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		modelNames = append(modelNames, name)
	}

	models := make([]ModelSummary, 0, len(modelNames))
	for _, name := range modelNames {
		total := totals[name]
		var upstreamRate *float64
		if rate, ok := upstreamRateByModel[name]; ok {
			upstreamRate = &rate
		}

		// Success rate = upstream health (static-weight averaged) blended with
		// real request outcomes. Probe requests are gone: they cost upstream
		// tokens and only re-measured what real traffic already reports.
		probe := probeTotals[name]
		var avgLatency *int64
		var successRate float64
		var source string
		var avgTps float64
		switch {
		case total.requestCount > 0:
			realRate := float64(total.successCount) / float64(total.requestCount) * 100
			measuredLatency := total.totalLatencyMs / total.requestCount
			avgLatency = &measuredLatency
			source = "request"
			if upstreamRate != nil {
				if blended := BlendRates(&realRate, upstreamRate); blended != nil {
					successRate = *blended
				}
				source = "request+upstream"
			} else {
				successRate = realRate
			}
			if total.generationMs > 0 {
				avgTps = float64(total.outputTokens) / (float64(total.generationMs) / 1000.0)
			}
		case probe.TotalCount > 0:
			// Probe-only model: its own pooled outcomes are the rate. Latency
			// only from outcomes that carried one (error rows have none).
			probeRate := float64(probe.SuccessCount) / float64(probe.TotalCount) * 100
			if upstreamRate != nil {
				if blended := BlendRates(&probeRate, upstreamRate); blended != nil {
					successRate = *blended
				}
				source = "probe+upstream"
			} else {
				successRate = probeRate
				source = "probe"
			}
			if probe.TotalLatencyMs > 0 && probe.TotalCount > 0 {
				lat := probe.TotalLatencyMs / probe.TotalCount
				avgLatency = &lat
			}
		case upstreamRate != nil:
			source = "upstream"
			successRate = *upstreamRate
			avgLatency = upstreamLatencyByModel[name]
		}

		recentRates := recentSuccessRates(modelBuckets[name], 3)
		if len(recentRates) == 0 {
			probeRates := map[int64]counters{}
			for ts, hour := range probesByModel[name] {
				probeRates[ts] = counters{
					requestCount:   hour.TotalCount,
					successCount:   hour.SuccessCount,
					totalLatencyMs: hour.TotalLatencyMs,
				}
			}
			recentRates = recentSuccessRates(probeRates, 3)
		}
		if len(recentRates) == 0 && upstreamRate != nil {
			recentRates = []float64{*upstreamRate}
		}

		models = append(models, ModelSummary{
			ModelName:          name,
			AvgLatencyMs:       avgLatency,
			SuccessRate:        math.Round(successRate*100) / 100,
			AvgTps:             math.Round(avgTps*100) / 100,
			RecentSuccessRates: recentRates,
			Source:             source,
			RecentSeries:       recentSeries(modelBuckets[name], probesByModel[name], upstreamRate, upstreamLatencyByModel[name], recentSeriesPoints),
			RequestCount:       total.requestCount,
		})
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].RequestCount != models[j].RequestCount {
			return models[i].RequestCount > models[j].RequestCount
		}
		return models[i].ModelName < models[j].ModelName
	})

	return SummaryAllResult{Models: models}, nil
}

// BlendRates averages the available success-rate signals. Nil entries are
// absent sources and are skipped, so a model backed by only one source keeps
// that source's rate instead of being diluted toward zero. Both the chart and
// the probe webhook use this so the two views agree on what "success" means.
func BlendRates(rates ...*float64) *float64 {
	sum := 0.0
	count := 0
	for _, rate := range rates {
		if rate == nil {
			continue
		}
		sum += *rate
		count++
	}
	if count == 0 {
		return nil
	}
	blended := math.Round(sum/float64(count)*100) / 100
	return &blended
}

// WeightedRate averages signals by static route weight: Σ(rate×weight)/Σweight.
// Signals with no positive weight are dropped (a zero-weight route carries no
// share); if every weight is absent it falls back to a plain
// mean so a misconfigured pool still reports evidence instead of nothing.
func WeightedRate(signals []RateWeightSignal) float64 {
	var weighted, total, plainSum float64
	var plainCount int
	for _, signal := range signals {
		if signal.Weight > 0 {
			weighted += signal.Rate * signal.Weight
			total += signal.Weight
			continue
		}
		plainSum += signal.Rate
		plainCount++
	}
	if total > 0 {
		return math.Round(weighted/total*100) / 100
	}
	if plainCount > 0 {
		return math.Round(plainSum/float64(plainCount)*100) / 100
	}
	return 0
}

// RateWeightSignal is one success rate with its static route weight.
type RateWeightSignal struct {
	Rate   float64
	Weight float64
}

// UpstreamRateWeighted averages channel/model health points by static weight.
func UpstreamRateWeighted(points []UpstreamHealthPoint) float64 {
	signals := make([]RateWeightSignal, 0, len(points))
	for _, point := range points {
		signals = append(signals, RateWeightSignal{Rate: point.Rate, Weight: point.Weight})
	}
	return WeightedRate(signals)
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

// recentSeriesPoints is how many hourly buckets the per-card trend carries.
const recentSeriesPoints = 24

// recentSeries renders a fixed-length hourly timeline, oldest first. Real
// request buckets carry their own hour; an hour without a request falls back
// to the request-derived upstream snapshot when one was observed. A point with
// no measurement stays empty so the card draws a gap instead of inventing a
// healthy sample.
func recentSeries(buckets map[int64]counters, probes map[int64]ProbeBucket, upstreamRate *float64, upstreamLatency *int64, limit int) []ModelRecentPoint {
	if limit <= 0 {
		return nil
	}
	newest := int64(0)
	for ts := range buckets {
		if ts > newest {
			newest = ts
		}
	}
	for ts := range probes {
		if ts > newest {
			newest = ts
		}
	}
	if newest == 0 && upstreamRate == nil {
		return nil
	}
	latest := bucketStart(time.Now().Unix())
	if newest > latest {
		latest = newest
	}
	bucketSeconds := GetBucketSeconds()
	if bucketSeconds <= 0 {
		bucketSeconds = 3600
	}

	points := make([]ModelRecentPoint, 0, limit)
	for offset := int64(limit - 1); offset >= 0; offset-- {
		ts := latest - offset*bucketSeconds

		// Two signals for this hour: real requests and statically-weighted
		// upstream probes. Both feed the SAME point — the card shows 24 hourly
		// success rates and 24 hourly latencies, each a blend of what the site
		// actually served and what the upstream health reported.
		var realRate, probeRate *float64
		var realLatency, probeLatency *int64

		if b := buckets[ts]; b.requestCount > 0 {
			r := math.Round(successRate(b)*100) / 100
			realRate = &r
			lat := b.totalLatencyMs / b.requestCount
			realLatency = &lat
		}
		if p := probes[ts]; p.TotalCount > 0 {
			r := math.Round(float64(p.SuccessCount)/float64(p.TotalCount)*10000) / 100
			probeRate = &r
			if p.AvgLatencyMs > 0 {
				lat := p.AvgLatencyMs
				probeLatency = &lat
			}
		}
		// Fall back to the window-wide upstream snapshot only when the hour has
		// NO measurement at all. Blending it into an hour that already has real
		// requests would dilute a measured value with a window-wide estimate.
		if realRate == nil && probeRate == nil && upstreamRate != nil {
			r := math.Round(*upstreamRate*100) / 100
			probeRate = &r
			probeLatency = upstreamLatency
		}

		// Blend available signals with equal weight (the two sources both
		// describe the same hour; WeightedRate already handled the channel
		// dimension inside probeRate).
		blended := BlendRates(realRate, probeRate)
		point := ModelRecentPoint{Ts: ts, Source: "upstream"}
		if blended != nil {
			r := *blended
			point.SuccessRate = &r
		}
		lat := BlendLatency(realLatency, probeLatency)
		if lat != nil {
			point.LatencyMs = lat
		}
		if realRate != nil && probeRate == nil {
			point.Source = "request"
		}
		if blended == nil {
			point.SuccessRate = nil
			point.Source = "none"
		}
		points = append(points, point)
	}
	return points
}

// BlendLatency averages the available latency signals in milliseconds,
// skipping nil gaps rather than treating them as zero.
func BlendLatency(values ...*int64) *int64 {
	var sum int64
	var count int64
	for _, v := range values {
		if v == nil || *v < 0 {
			continue
		}
		sum += *v
		count++
	}
	if count == 0 {
		return nil
	}
	avg := sum / count
	return &avg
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
		rates = append(rates, math.Round(successRate(buckets[ts])*100)/100)
	}
	return rates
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
	bucketSeconds := GetBucketSeconds()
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
			SuccessRate:  successRate(total),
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
		SuccessRate:  successRate(value),
		AvgTps:       avgTps(value),
	}
}

func avg(sum int64, count int64) int64 {
	if count <= 0 {
		return 0
	}
	return sum / count
}

func successRate(value counters) float64 {
	if value.requestCount <= 0 {
		return 0
	}
	return float64(value.successCount) / float64(value.requestCount) * 100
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

func redisBucketKey(key bucketKey) string {
	return fmt.Sprintf("perf:%s:%s:%d", key.model, key.group, key.bucketTs)
}

func flushLoop() {
	for {
		interval := GetFlushIntervalMinutes()
		time.Sleep(time.Duration(interval) * time.Minute)
		setting := GetSetting()
		if !setting.Enabled {
			continue
		}
		flushCompletedBuckets()
		cleanupExpiredMetrics(setting.RetentionDays)
	}
}

func flushCompletedBuckets() {
	currentBucket := bucketStart(time.Now().Unix())
	hotBuckets.Range(func(key, value any) bool {
		k := key.(bucketKey)
		if k.bucketTs >= currentBucket {
			return true
		}

		bucket := value.(*atomicBucket)
		drained := bucket.drain()
		if drained.requestCount == 0 {
			deleteOldEmptyBucket(k, key)
			return true
		}
		err := UpsertMetricFn(&PerfMetric{
			ModelName:      k.model,
			Group:          k.group,
			BucketTs:       k.bucketTs,
			RequestCount:   drained.requestCount,
			SuccessCount:   drained.successCount,
			TotalLatencyMs: drained.totalLatencyMs,
			TtftSumMs:      drained.ttftSumMs,
			TtftCount:      drained.ttftCount,
			OutputTokens:   drained.outputTokens,
			GenerationMs:   drained.generationMs,
		})
		if err != nil {
			bucket.addCounters(drained)
			common.SysError(fmt.Sprintf("failed to flush perf metric bucket model=%s group=%s bucket=%d: %s", k.model, k.group, k.bucketTs, err.Error()))
			return true
		}

		deleteOldEmptyBucket(k, key)
		return true
	})
}

func deleteOldEmptyBucket(k bucketKey, rawKey any) {
	if k.bucketTs < bucketStart(time.Now().Add(-24*time.Hour).Unix()) {
		hotBuckets.Delete(rawKey)
	}
}

func cleanupExpiredMetrics(retentionDays int) {
	if retentionDays <= 0 {
		return
	}
	cutoff := time.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour).Unix()
	if err := DeleteMetricsBeforeFn(cutoff); err != nil {
		common.SysError("failed to cleanup expired perf metrics: " + err.Error())
	}
}

func redisCounters(values map[string]string) counters {
	return counters{
		requestCount:   parseRedisInt(values["req"]),
		successCount:   parseRedisInt(values["ok"]),
		totalLatencyMs: parseRedisInt(values["lat"]),
		ttftSumMs:      parseRedisInt(values["ttft"]),
		ttftCount:      parseRedisInt(values["ttft_n"]),
		outputTokens:   parseRedisInt(values["out"]),
		generationMs:   parseRedisInt(values["gen_ms"]),
	}
}

func parseRedisInt(value string) int64 {
	if value == "" {
		return 0
	}
	parsed, _ := strconv.ParseInt(value, 10, 64)
	return parsed
}
