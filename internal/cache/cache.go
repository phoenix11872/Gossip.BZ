package cache

import (
	"context"
	"time"

	"Gossipz.BZ/internal/vectorstore"
)

type Entry struct {
	Question         string
	Answer           string
	Sources          []vectorstore.HIT
	Vector           []float32
	FilterKey        string
	PromptTokens     int64
	CompletionTokens int64
	LLMCostMicros    int64
}

type Match struct {
	Entry
	Distance float32
}

type SemanticCache interface {
	EnsureIndex(ctx context.Context) error
	Lookup(ctx context.Context, queryVec []float32, maxDistance float32, filterKey string) (*Match, error)
	Put(ctx context.Context, entry Entry) error
	Invalidate(ctx context.Context) error
	Ping(ctx context.Context) error
}

type MetricsSnapshot struct {
	Hits                    int64   `json:"hits"`
	Misses                  int64   `json:"misses"`
	TotalRequests           int64   `json:"totalRequests"`
	HitRate                 float64 `json:"hitRate"`
	AvgCachedLatencyMs      float64 `json:"avgCachedLatencyMs"`
	AvgUncachedLatencyMs    float64 `json:"avgUncachedLatencyMs"`
	LatencySpeedupFactor    float64 `json:"latencySpeedupFactor"`
	EstimatedCostSavingsUSD float64 `json:"estimatedCostSavingsUsd"`
	TotalLLMCostUSD         float64 `json:"totalLlmCostUsd"`
	SavedPromptTokens       int64   `json:"savedPromptTokens"`
	SavedCompletionTokens   int64   `json:"savedCompletionTokens"`
	SimilarityThreshold     float32 `json:"similarityThreshold"`
}

type MetricsStore interface {
	RecordHit(ctx context.Context, latency time.Duration, savedCostMicros, savedPromptTokens, savedCompletionTokens int64) error
	RecordMiss(ctx context.Context, latency time.Duration, llmCostMicros int64) error
	Snapshot(ctx context.Context) (MetricsSnapshot, error)
}
