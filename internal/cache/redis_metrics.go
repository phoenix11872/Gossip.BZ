package cache

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	metricKeyHits                  = "metrics:cache:hits"
	metricKeyMisses                = "metrics:cache:misses"
	metricKeyHitLatencyUs          = "metrics:cache:hit_latency_us"
	metricKeyMissLatencyUs         = "metrics:cache:miss_latency_us"
	metricKeySavedCostMicros       = "metrics:cache:saved_cost_micros"
	metricKeySavedPromptTokens     = "metrics:cache:saved_prompt_tokens"
	metricKeySavedCompletionTokens = "metrics:cache:saved_completion_tokens"
	metricKeyTotalLLMCostMicros    = "metrics:cache:total_llm_cost_micros"
)

var _ MetricsStore = (*RedisMetricsStore)(nil)

type RawCounters struct {
	Hits                  int64
	Misses                int64
	HitLatencyUs          int64
	MissLatencyUs         int64
	SavedCostMicros       int64
	SavedPromptTokens     int64
	SavedCompletionTokens int64
	TotalLLMCostMicros    int64
}

type RedisMetricsStore struct {
	client    *redis.Client
	threshold float32
}

func NewRedisMetricsStore(client *redis.Client, similarityThreshold float32) (*RedisMetricsStore, error) {
	if client == nil {
		return nil, fmt.Errorf("redis client is required")
	}
	return &RedisMetricsStore{
		client:    client,
		threshold: similarityThreshold,
	}, nil
}

func (m *RedisMetricsStore) RecordHit(
	ctx context.Context,
	latency time.Duration,
	savedCostMicros, savedPromptTokens, savedCompletionTokens int64,
) error {
	latencyUs := max(latency.Microseconds(), 0)
	pipe := m.client.Pipeline()
	pipe.Incr(ctx, metricKeyHits)
	pipe.IncrBy(ctx, metricKeyHitLatencyUs, latencyUs)
	if savedCostMicros > 0 {
		pipe.IncrBy(ctx, metricKeySavedCostMicros, savedCostMicros)
	}
	if savedPromptTokens > 0 {
		pipe.IncrBy(ctx, metricKeySavedPromptTokens, savedPromptTokens)
	}
	if savedCompletionTokens > 0 {
		pipe.IncrBy(ctx, metricKeySavedCompletionTokens, savedCompletionTokens)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("record cache hit metrics: %w", err)
	}
	return nil
}

func (m *RedisMetricsStore) RecordMiss(ctx context.Context, latency time.Duration, llmCostMicros int64) error {
	latencyUs := max(latency.Microseconds(), 0)
	pipe := m.client.Pipeline()
	pipe.Incr(ctx, metricKeyMisses)
	pipe.IncrBy(ctx, metricKeyMissLatencyUs, latencyUs)
	if llmCostMicros > 0 {
		pipe.IncrBy(ctx, metricKeyTotalLLMCostMicros, llmCostMicros)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("record cache miss metrics: %w", err)
	}
	return nil
}

func (m *RedisMetricsStore) Snapshot(ctx context.Context) (MetricsSnapshot, error) {
	vals, err := m.client.MGet(ctx,
		metricKeyHits,
		metricKeyMisses,
		metricKeyHitLatencyUs,
		metricKeyMissLatencyUs,
		metricKeySavedCostMicros,
		metricKeySavedPromptTokens,
		metricKeySavedCompletionTokens,
		metricKeyTotalLLMCostMicros,
	).Result()
	if err != nil {
		return MetricsSnapshot{}, fmt.Errorf("read cache metrics: %w", err)
	}

	raw := RawCounters{
		Hits:                  parseRedisInt64(vals[0]),
		Misses:                parseRedisInt64(vals[1]),
		HitLatencyUs:          parseRedisInt64(vals[2]),
		MissLatencyUs:         parseRedisInt64(vals[3]),
		SavedCostMicros:       parseRedisInt64(vals[4]),
		SavedPromptTokens:     parseRedisInt64(vals[5]),
		SavedCompletionTokens: parseRedisInt64(vals[6]),
		TotalLLMCostMicros:    parseRedisInt64(vals[7]),
	}
	return BuildMetricsSnapshot(raw, m.threshold), nil
}

func BuildMetricsSnapshot(raw RawCounters, threshold float32) MetricsSnapshot {
	total := raw.Hits + raw.Misses

	var hitRate float64
	if total > 0 {
		hitRate = roundTo(float64(raw.Hits)/float64(total), 4)
	}

	var avgCachedMs float64
	if raw.Hits > 0 {
		avgCachedMs = roundTo(float64(raw.HitLatencyUs)/float64(raw.Hits)/1000.0, 2)
	}

	var avgUncachedMs float64
	if raw.Misses > 0 {
		avgUncachedMs = roundTo(float64(raw.MissLatencyUs)/float64(raw.Misses)/1000.0, 2)
	}

	var speedup float64
	if avgCachedMs > 0 && avgUncachedMs > 0 {
		speedup = roundTo(avgUncachedMs/avgCachedMs, 2)
	}

	return MetricsSnapshot{
		Hits:                    raw.Hits,
		Misses:                  raw.Misses,
		TotalRequests:           total,
		HitRate:                 hitRate,
		AvgCachedLatencyMs:      avgCachedMs,
		AvgUncachedLatencyMs:    avgUncachedMs,
		LatencySpeedupFactor:    speedup,
		EstimatedCostSavingsUSD: MicrosToUSD(raw.SavedCostMicros),
		TotalLLMCostUSD:         MicrosToUSD(raw.TotalLLMCostMicros),
		SavedPromptTokens:       raw.SavedPromptTokens,
		SavedCompletionTokens:   raw.SavedCompletionTokens,
		SimilarityThreshold:     threshold,
	}
}

func parseRedisInt64(v interface{}) int64 {
	if v == nil {
		return 0
	}
	switch s := v.(type) {
	case string:
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0
		}
		return n
	case int64:
		return s
	default:
		return 0
	}
}

func roundTo(val float64, decimals int) float64 {
	pow := math.Pow(10, float64(decimals))
	return math.Round(val*pow) / pow
}
