package ingest_service

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Gossipz.BZ/internal/cache"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/memory"
	"Gossipz.BZ/internal/vectorstore"
)

type failingEmbedder struct {
	err error
}

func (f *failingEmbedder) EmbedDocuments(_ context.Context, _ []string) ([][]float32, error) {
	return nil, f.err
}

func (f *failingEmbedder) EmbedQuery(_ context.Context, _ string) ([]float32, error) {
	return nil, f.err
}

type failingGenerator struct {
	err error
}

func (f *failingGenerator) Generate(_ context.Context, _, _ string) (llm.GenerateResult, error) {
	return llm.GenerateResult{}, f.err
}

func (f *failingGenerator) GenerateWithHistory(_ context.Context, _ string, _ []llm.ChatMessage, _ string) (llm.GenerateResult, error) {
	return llm.GenerateResult{}, f.err
}

type slowCache struct {
	delay time.Duration
}

func (s *slowCache) EnsureIndex(_ context.Context) error { return nil }
func (s *slowCache) Lookup(ctx context.Context, _ []float32, _ float32, _ string) (*cache.Match, error) {
	select {
	case <-time.After(s.delay):
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (s *slowCache) Put(ctx context.Context, _ cache.Entry) error {
	select {
	case <-time.After(s.delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *slowCache) Invalidate(_ context.Context) error { return nil }
func (s *slowCache) Ping(_ context.Context) error       { return nil }

type slowMemoryStore struct {
	delay time.Duration
}

func (s *slowMemoryStore) Search(ctx context.Context, _ memory.SearchParams) ([]memory.Record, error) {
	select {
	case <-time.After(s.delay):
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (s *slowMemoryStore) Store(_ context.Context, _ []memory.Record) error { return nil }
func (s *slowMemoryStore) Delete(_ context.Context, _ []string) error       { return nil }
func (s *slowMemoryStore) Health(_ context.Context) error                   { return nil }
func (s *slowMemoryStore) Close() error                                     { return nil }

type gatingExtractor struct {
	started   chan struct{}
	release   chan struct{}
	calls     atomic.Int32
	cancelled atomic.Int32
}

func (g *gatingExtractor) Extract(ctx context.Context, _, _ string) ([]memory.Record, error) {
	g.calls.Add(1)
	select {
	case g.started <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
		return []memory.Record{{ID: "mem-1", Text: "User works on Go"}}, nil
	case <-ctx.Done():
		g.cancelled.Add(1)
		return nil, ctx.Err()
	}
}

func TestServiceAsk_FallbackUnfilteredDoesNotPoisonCache(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		fileNames: []string{"incident-runbook.md"},
		searchFn: func(_ context.Context, _ []float32, _ int, filter vectorstore.SearchFilter) ([]vectorstore.HIT, error) {
			if !filter.IsEmpty() {
				return []vectorstore.HIT{}, nil
			}
			return []vectorstore.HIT{
				{DocumentUid: "d1", FileName: "company-handbook.md", SectionHeading: "General", Text: "Fallback chunk.", Index: 0, Distance: 0.2},
			}, nil
		},
	}
	gen := &mockGenerator{
		result: llm.GenerateResult{Answer: "Fallback chunk [company-handbook.md].\nSOURCES_USED: 1"},
	}
	semCache := &mockCache{}

	svc, err := New(
		&mockChunker{}, emb, store, gen, semCache, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "", "What does incident-runbook.md say about lunch?", 5, nil)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if res.AppliedFilters == nil || !res.AppliedFilters.FallbackUnfiltered {
		t.Fatalf("expected FallbackUnfiltered=true, got %+v", res.AppliedFilters)
	}
	if semCache.putCalls != 0 {
		t.Fatalf("expected fallback unfiltered response not to be cached, got putCalls=%d", semCache.putCalls)
	}
}

func TestServiceAsk_CachedEntryReResolvesGrounding(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{}
	gen := &mockGenerator{}
	semCache := &mockCache{
		match: &cache.Match{
			Entry: cache.Entry{
				Question: "What is the SLA?",
				Answer:   "The SLA is 15 minutes [runbook.md].\nSOURCES_USED: 2",
				Sources: []vectorstore.HIT{
					{DocumentUid: "d1", FileName: "other.md", Index: 0, Distance: 0.1},
					{DocumentUid: "d2", FileName: "runbook.md", Index: 1, Distance: 0.15},
				},
			},
			Distance: 0.02,
		},
	}

	svc, err := New(
		&mockChunker{}, emb, store, gen, semCache, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "", "What is the SLA?", 0, nil)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if !res.Cached {
		t.Fatalf("expected cache hit")
	}
	if res.Answer != "The SLA is 15 minutes [runbook.md]." {
		t.Fatalf("expected SOURCES_USED stripped from cached answer, got %q", res.Answer)
	}
	if len(res.Sources) != 1 || res.Sources[0].FileName != "runbook.md" {
		t.Fatalf("expected only source #2 kept, got %+v", res.Sources)
	}
}

func TestServiceAsk_TopKClamping(t *testing.T) {
	var seenK []int
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		searchFn: func(_ context.Context, _ []float32, k int, _ vectorstore.SearchFilter) ([]vectorstore.HIT, error) {
			seenK = append(seenK, k)
			return []vectorstore.HIT{{DocumentUid: "d1", FileName: "doc.md", Text: "ok", Distance: 0.1}}, nil
		},
	}
	gen := &mockGenerator{result: llm.GenerateResult{Answer: "ok [doc.md].\nSOURCES_USED: 1"}}

	svc, err := New(
		&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{},
		3, 7, 0.75, 0.15,
		SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	for _, reqK := range []int{0, -4, 5, 99} {
		if _, err := svc.Ask(context.Background(), "", "", "hello", reqK, nil); err != nil {
			t.Fatalf("Ask(k=%d) error = %v", reqK, err)
		}
	}

	want := []int{3, 3, 5, 7}
	if !slices.Equal(seenK, want) {
		t.Fatalf("seenK = %v, want %v", seenK, want)
	}
}

func TestServiceAsk_SlowNonCriticalDepsTimeoutAndDegrade(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{{DocumentUid: "d1", FileName: "doc.md", Text: "Answer text.", Distance: 0.1}},
	}
	gen := &mockGenerator{result: llm.GenerateResult{Answer: "Answer text [doc.md].\nSOURCES_USED: 1"}}

	svc, err := New(
		&mockChunker{}, emb, store, gen,
		&slowCache{delay: 500 * time.Millisecond},
		nil,
		cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{},
		MemoryOptions{Store: &slowMemoryStore{delay: 500 * time.Millisecond}},
		HybridOptions{},
		ResilienceOptions{
			NonCriticalTimeout:  25 * time.Millisecond,
			MemoryRecallTimeout: 25 * time.Millisecond,
		},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	start := time.Now()
	res, err := svc.Ask(context.Background(), "alice", "", "What is the answer?", 5, nil)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if elapsed >= 400*time.Millisecond {
		t.Fatalf("expected sub-timeouts to bound latency, took %v", elapsed)
	}
	if !slices.Contains(res.Degraded, "semantic_cache") || !slices.Contains(res.Degraded, "long_term_memory") {
		t.Fatalf("expected degraded to contain semantic_cache and long_term_memory, got %v", res.Degraded)
	}
}

func TestServiceAsk_EssentialDependencyFailuresReturnError(t *testing.T) {
	t.Run("embedder failure returns error", func(t *testing.T) {
		sentinel := errors.New("embed down")
		svc, err := New(
			&mockChunker{}, &failingEmbedder{err: sentinel}, &mockStore{}, &mockGenerator{},
			nil, nil, cache.CostCalculator{}, 5, 10, 0.75, 0.15,
			SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		defer svc.Close(context.Background())

		if _, err := svc.Ask(context.Background(), "", "", "question", 5, nil); !errors.Is(err, sentinel) {
			t.Fatalf("expected wrapped embed error, got %v", err)
		}
	})

	t.Run("vector store failure returns error", func(t *testing.T) {
		sentinel := errors.New("redis down")
		store := &mockStore{
			searchFn: func(_ context.Context, _ []float32, _ int, _ vectorstore.SearchFilter) ([]vectorstore.HIT, error) {
				return nil, sentinel
			},
		}
		svc, err := New(
			&mockChunker{}, &mockEmbedder{queryVec: []float32{0.1}}, store, &mockGenerator{},
			nil, nil, cache.CostCalculator{}, 5, 10, 0.75, 0.15,
			SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		defer svc.Close(context.Background())

		if _, err := svc.Ask(context.Background(), "", "", "question", 5, nil); !errors.Is(err, sentinel) {
			t.Fatalf("expected wrapped store error, got %v", err)
		}
	})

	t.Run("llm generator failure returns error", func(t *testing.T) {
		sentinel := errors.New("llm unavailable")
		store := &mockStore{
			hits: []vectorstore.HIT{{DocumentUid: "d1", FileName: "doc.md", Text: "data", Distance: 0.1}},
		}
		svc, err := New(
			&mockChunker{}, &mockEmbedder{queryVec: []float32{0.1}}, store, &failingGenerator{err: sentinel},
			nil, nil, cache.CostCalculator{}, 5, 10, 0.75, 0.15,
			SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		defer svc.Close(context.Background())

		if _, err := svc.Ask(context.Background(), "", "", "question", 5, nil); !errors.Is(err, sentinel) {
			t.Fatalf("expected wrapped generator error, got %v", err)
		}
	})
}

func TestService_MemoryExtractionSemaphoreAndGracefulClose(t *testing.T) {
	t.Run("semaphore drops excess extractions and Close drains in-flight work", func(t *testing.T) {
		memStore := &mockMemoryStore{}
		ext := &gatingExtractor{
			started: make(chan struct{}, 4),
			release: make(chan struct{}),
		}
		svc, err := New(
			&mockChunker{}, &mockEmbedder{queryVec: []float32{0.1}}, &mockStore{}, &mockGenerator{},
			nil, nil, cache.CostCalculator{}, 5, 10, 0.75, 0.15,
			SessionOptions{},
			MemoryOptions{
				Store:                 memStore,
				Extractor:             ext,
				ExtractTimeout:        2 * time.Second,
				MaxConcurrentExtracts: 1,
			},
			HybridOptions{},
			ResilienceOptions{},
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		svc.scheduleMemoryExtraction("alice", "s1", "q1", "a1")
		<-ext.started

		svc.scheduleMemoryExtraction("alice", "s1", "q2", "a2")
		svc.scheduleMemoryExtraction("alice", "s1", "q3", "a3")

		var closeErr error
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			closeErr = svc.Close(context.Background())
		}()

		time.Sleep(15 * time.Millisecond)
		close(ext.release)
		wg.Wait()

		if closeErr != nil {
			t.Fatalf("Close() error = %v", closeErr)
		}
		if ext.calls.Load() != 1 {
			t.Fatalf("expected exactly 1 extraction run while semaphore saturated, got %d", ext.calls.Load())
		}
		if err := svc.Close(context.Background()); err != nil {
			t.Fatalf("second Close() error = %v", err)
		}
		svc.scheduleMemoryExtraction("alice", "s1", "q4", "a4")
		if ext.calls.Load() != 1 {
			t.Fatalf("expected schedule after Close to be ignored, got %d calls", ext.calls.Load())
		}
	})

	t.Run("Close timeout cancels background context and waits for goroutines", func(t *testing.T) {
		memStore := &mockMemoryStore{}
		ext := &gatingExtractor{
			started: make(chan struct{}, 2),
			release: make(chan struct{}),
		}
		svc, err := New(
			&mockChunker{}, &mockEmbedder{queryVec: []float32{0.1}}, &mockStore{}, &mockGenerator{},
			nil, nil, cache.CostCalculator{}, 5, 10, 0.75, 0.15,
			SessionOptions{},
			MemoryOptions{
				Store:                 memStore,
				Extractor:             ext,
				ExtractTimeout:        5 * time.Second,
				MaxConcurrentExtracts: 2,
			},
			HybridOptions{},
			ResilienceOptions{},
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		svc.scheduleMemoryExtraction("alice", "s1", "q1", "a1")
		<-ext.started

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		err = svc.Close(ctx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded from Close, got %v", err)
		}
		if ext.cancelled.Load() != 1 {
			t.Fatalf("expected background extractor to observe cancellation, got %d", ext.cancelled.Load())
		}
	})
}
