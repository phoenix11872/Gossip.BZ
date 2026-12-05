package ingest_service

import (
	"context"
	"errors"
	"testing"
	"time"

	chunking "Gossipz.BZ/internal/Chunking"
	docs "Gossipz.BZ/internal/Documents"
	"Gossipz.BZ/internal/cache"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/vectorstore"
)

type mockChunker struct {
	chunks []chunking.Chunk
}

func (m *mockChunker) Chunk(_ context.Context, _ docs.Document) ([]chunking.Chunk, error) {
	return m.chunks, nil
}
func (m *mockChunker) Name() string { return "mock" }

type mockEmbedder struct {
	queryVec    []float32
	docVecs     [][]float32
	queryCalls  int
}

func (m *mockEmbedder) EmbedDocuments(_ context.Context, _ []string) ([][]float32, error) {
	return m.docVecs, nil
}
func (m *mockEmbedder) EmbedQuery(_ context.Context, _ string) ([]float32, error) {
	m.queryCalls++
	return m.queryVec, nil
}

type mockStore struct {
	hits        []vectorstore.HIT
	searchCalls int
	upsertCalls int
}

func (m *mockStore) EnsureIndex(_ context.Context) error { return nil }
func (m *mockStore) Upsert(_ context.Context, _ []vectorstore.ChunkVector) error {
	m.upsertCalls++
	return nil
}
func (m *mockStore) Search(_ context.Context, _ []float32, _ int) ([]vectorstore.HIT, error) {
	m.searchCalls++
	return m.hits, nil
}

type mockGenerator struct {
	result llm.GenerateResult
	calls  int
}

func (m *mockGenerator) Generate(_ context.Context, _, _ string) (llm.GenerateResult, error) {
	m.calls++
	return m.result, nil
}

type mockCache struct {
	match           *cache.Match
	lookupErr       error
	putErr          error
	lookupCalls     int
	putCalls        int
	invalidateCalls int
	lastPut         cache.Entry
}

func (m *mockCache) EnsureIndex(_ context.Context) error { return nil }
func (m *mockCache) Lookup(_ context.Context, _ []float32, _ float32) (*cache.Match, error) {
	m.lookupCalls++
	return m.match, m.lookupErr
}
func (m *mockCache) Put(_ context.Context, entry cache.Entry) error {
	m.putCalls++
	m.lastPut = entry
	return m.putErr
}
func (m *mockCache) Invalidate(_ context.Context) error {
	m.invalidateCalls++
	return nil
}

type mockMetrics struct {
	hitCalls        int
	missCalls       int
	lastSavedCost   int64
	lastSavedPrompt int64
	lastMissCost    int64
}

func (m *mockMetrics) RecordHit(_ context.Context, _ time.Duration, savedCostMicros, savedPromptTokens, _ int64) error {
	m.hitCalls++
	m.lastSavedCost = savedCostMicros
	m.lastSavedPrompt = savedPromptTokens
	return nil
}
func (m *mockMetrics) RecordMiss(_ context.Context, _ time.Duration, llmCostMicros int64) error {
	m.missCalls++
	m.lastMissCost = llmCostMicros
	return nil
}
func (m *mockMetrics) Snapshot(_ context.Context) (cache.MetricsSnapshot, error) {
	return cache.MetricsSnapshot{Hits: int64(m.hitCalls), Misses: int64(m.missCalls)}, nil
}

func TestServiceAsk_CacheHitSkipsVectorStoreAndLLM(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{}
	gen := &mockGenerator{}
	semCache := &mockCache{
		match: &cache.Match{
			Entry: cache.Entry{
				Question:         "What is Gossip.BZ?",
				Answer:           "A RAG service [sample.md].",
				Sources:          []vectorstore.HIT{{FileName: "sample.md", Text: "info", Distance: 0.2}},
				PromptTokens:     1200,
				CompletionTokens: 200,
				LLMCostMicros:    300,
			},
			Distance: 0.08,
		},
	}
	metrics := &mockMetrics{}
	calc := cache.NewCostCalculator(0.15, 0.60, 0.0005)

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, 5, 10, 0.75, 0.15)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "Tell me about Gossip.BZ", 5)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}

	if !res.Cached {
		t.Fatalf("expected Cached=true")
	}
	if res.Answer != "A RAG service [sample.md]." {
		t.Fatalf("unexpected Answer: %q", res.Answer)
	}
	if res.CacheDistance == nil || *res.CacheDistance != 0.08 {
		t.Fatalf("unexpected CacheDistance: %v", res.CacheDistance)
	}
	if emb.queryCalls != 1 {
		t.Fatalf("expected 1 embedding call, got %d", emb.queryCalls)
	}
	if store.searchCalls != 0 {
		t.Fatalf("expected 0 vector store searches on cache hit, got %d", store.searchCalls)
	}
	if gen.calls != 0 {
		t.Fatalf("expected 0 LLM calls on cache hit, got %d", gen.calls)
	}
	if metrics.hitCalls != 1 || metrics.lastSavedCost != 300 || metrics.lastSavedPrompt != 1200 {
		t.Fatalf("unexpected hit metrics: %+v", metrics)
	}
}

func TestServiceAsk_CacheMissRunsRAGAndPopulatesCache(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "sample.md", Text: "Relevant chunk", Distance: 0.25},
		},
	}
	gen := &mockGenerator{
		result: llm.GenerateResult{
			Answer:           "Fresh answer [sample.md].",
			PromptTokens:     2000,
			CompletionTokens: 500,
		},
	}
	semCache := &mockCache{}
	metrics := &mockMetrics{}
	calc := cache.NewCostCalculator(0.15, 0.60, 0.0005)

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, 5, 10, 0.75, 0.15)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "What is in sample?", 5)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}

	if res.Cached {
		t.Fatalf("expected Cached=false")
	}
	if gen.calls != 1 || store.searchCalls != 1 || semCache.putCalls != 1 {
		t.Fatalf("expected 1 search, 1 LLM call, 1 cache put; got search=%d llm=%d put=%d", store.searchCalls, gen.calls, semCache.putCalls)
	}
	if semCache.lastPut.LLMCostMicros != 600 {
		t.Fatalf("expected cached LLMCostMicros=600, got %d", semCache.lastPut.LLMCostMicros)
	}
	if metrics.missCalls != 1 || metrics.lastMissCost != 600 {
		t.Fatalf("unexpected miss metrics: %+v", metrics)
	}
}

func TestServiceAsk_DoesNotCacheEmptyFallback(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "sample.md", Text: "Irrelevant", Distance: 0.95},
		},
	}
	gen := &mockGenerator{}
	semCache := &mockCache{}
	metrics := &mockMetrics{}
	calc := cache.NewCostCalculator(0.15, 0.60, 0.0005)

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, 5, 10, 0.75, 0.15)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "Unrelated question", 5)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if res.Cached || gen.calls != 0 || semCache.putCalls != 0 {
		t.Fatalf("expected fallback to skip LLM and cache put; cached=%v llm=%d put=%d", res.Cached, gen.calls, semCache.putCalls)
	}
}

func TestServiceAsk_GracefulDegradationOnCacheError(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "sample.md", Text: "Chunk", Distance: 0.2},
		},
	}
	gen := &mockGenerator{
		result: llm.GenerateResult{Answer: "Answer despite cache outage"},
	}
	semCache := &mockCache{
		lookupErr: errors.New("redis timeout"),
		putErr:    errors.New("redis read-only"),
	}
	metrics := &mockMetrics{}
	calc := cache.NewCostCalculator(0.15, 0.60, 0.0005)

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, 5, 10, 0.75, 0.15)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "Question during cache outage", 5)
	if err != nil {
		t.Fatalf("Ask() should degrade gracefully, got error: %v", err)
	}
	if res.Answer != "Answer despite cache outage" {
		t.Fatalf("unexpected Answer: %q", res.Answer)
	}
}

func TestServiceIngest_InvalidatesSemanticCache(t *testing.T) {
	ch := &mockChunker{
		chunks: []chunking.Chunk{
			{Text: "hello world", Metadata: chunking.Metadata{DocumentUid: "u1", FileName: "doc.md", Index: 0}},
		},
	}
	emb := &mockEmbedder{docVecs: [][]float32{{0.1, 0.2, 0.3}}}
	store := &mockStore{}
	gen := &mockGenerator{}
	semCache := &mockCache{}
	metrics := &mockMetrics{}
	calc := cache.NewCostCalculator(0.15, 0.60, 0.0005)

	svc, err := New(ch, emb, store, gen, semCache, metrics, calc, 5, 10, 0.75, 0.15)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = svc.Ingest(context.Background(), docs.Document{
		DocumentUid: "u1",
		FileName:    "doc.md",
		Content:     "hello world",
	})
	if err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}
	if store.upsertCalls != 1 {
		t.Fatalf("expected 1 store upsert, got %d", store.upsertCalls)
	}
	if semCache.invalidateCalls != 1 {
		t.Fatalf("expected 1 cache invalidate call on ingest, got %d", semCache.invalidateCalls)
	}
}
