package ingest_service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	chunking "Gossipz.BZ/internal/Chunking"
	docs "Gossipz.BZ/internal/Documents"
	"Gossipz.BZ/internal/cache"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/memory"
	"Gossipz.BZ/internal/resilience"
	"Gossipz.BZ/internal/session"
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
	lastQueried string
}

func (m *mockEmbedder) EmbedDocuments(_ context.Context, _ []string) ([][]float32, error) {
	return m.docVecs, nil
}
func (m *mockEmbedder) EmbedQuery(_ context.Context, query string) ([]float32, error) {
	m.queryCalls++
	m.lastQueried = query
	return m.queryVec, nil
}

type mockStore struct {
	hits         []vectorstore.HIT
	searchFn     func(ctx context.Context, query []float32, k int, filter vectorstore.SearchFilter) ([]vectorstore.HIT, error)
	fileNames    []string
	pingErr      error
	searchCalls  int
	upsertCalls  int
	lastFilter   vectorstore.SearchFilter
	allFilters   []vectorstore.SearchFilter
	lastUpserted []vectorstore.ChunkVector
}

func (m *mockStore) EnsureIndex(_ context.Context) error { return nil }
func (m *mockStore) Upsert(_ context.Context, chunks []vectorstore.ChunkVector) error {
	m.upsertCalls++
	m.lastUpserted = append([]vectorstore.ChunkVector(nil), chunks...)
	return nil
}
func (m *mockStore) Search(ctx context.Context, query []float32, k int, filter vectorstore.SearchFilter) ([]vectorstore.HIT, error) {
	m.searchCalls++
	m.lastFilter = filter
	m.allFilters = append(m.allFilters, filter)
	if m.searchFn != nil {
		return m.searchFn(ctx, query, k, filter)
	}
	return m.hits, nil
}
func (m *mockStore) ListFileNames(_ context.Context) ([]string, error) {
	return m.fileNames, nil
}
func (m *mockStore) Ping(_ context.Context) error {
	return m.pingErr
}

type mockGenerator struct {
	mu               sync.Mutex
	result           llm.GenerateResult
	rewriteResult    llm.GenerateResult
	rewriteErr       error
	summarizeResult  llm.GenerateResult
	summarizeErr     error
	filterResult     llm.GenerateResult
	filterErr        error
	calls            int
	rewriteCalls     int
	summarizeCalls   int
	filterCalls      int
	lastHistory      []llm.ChatMessage
	lastSystemPrompt string
	lastUserPrompt   string
	lastRewriteInput string
}

func (m *mockGenerator) Generate(_ context.Context, systemPrompt, userPrompt string) (llm.GenerateResult, error) {
	m.mu.Lock()
	switch systemPrompt {
	case llm.RewriteSystemPrompt:
		m.rewriteCalls++
		m.lastRewriteInput = userPrompt
		err := m.rewriteErr
		res := m.rewriteResult
		m.mu.Unlock()
		if err != nil {
			return llm.GenerateResult{}, err
		}
		return res, nil
	case llm.SummarizeSystemPrompt:
		m.summarizeCalls++
		err := m.summarizeErr
		res := m.summarizeResult
		m.mu.Unlock()
		if err != nil {
			return llm.GenerateResult{}, err
		}
		return res, nil
	case llm.FilterExtractSystemPrompt:
		m.filterCalls++
		err := m.filterErr
		res := m.filterResult
		m.mu.Unlock()
		if err != nil {
			return llm.GenerateResult{}, err
		}
		return res, nil
	}
	m.mu.Unlock()
	return m.GenerateWithHistory(context.Background(), systemPrompt, nil, userPrompt)
}

func (m *mockGenerator) GenerateWithHistory(_ context.Context, systemPrompt string, history []llm.ChatMessage, userPrompt string) (llm.GenerateResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	m.lastSystemPrompt = systemPrompt
	m.lastHistory = append([]llm.ChatMessage(nil), history...)
	m.lastUserPrompt = userPrompt
	return m.result, nil
}

type mockCache struct {
	match           *cache.Match
	lookupErr       error
	putErr          error
	pingErr         error
	lookupCalls     int
	putCalls        int
	invalidateCalls int
	lastFilterKey   string
	lastPut         cache.Entry
}

func (m *mockCache) EnsureIndex(_ context.Context) error { return nil }
func (m *mockCache) Lookup(_ context.Context, _ []float32, _ float32, filterKey string) (*cache.Match, error) {
	m.lookupCalls++
	m.lastFilterKey = filterKey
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
func (m *mockCache) Ping(_ context.Context) error {
	return m.pingErr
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

type mockSessionStore struct {
	histories    map[string][]session.Message
	summaries    map[string]string
	getErr       error
	appendErr    error
	compactErr   error
	deleteErr    error
	getCalls     int
	appendCalls  int
	compactCalls int
	deleteCalls  int
}

func newMockSessionStore() *mockSessionStore {
	return &mockSessionStore{
		histories: make(map[string][]session.Message),
		summaries: make(map[string]string),
	}
}

func (m *mockSessionStore) GetHistory(ctx context.Context, sessionID string, limit int) ([]session.Message, error) {
	state, err := m.GetState(ctx, sessionID, limit)
	if err != nil {
		return nil, err
	}
	return state.Messages, nil
}

func (m *mockSessionStore) GetState(_ context.Context, sessionID string, limit int) (session.SessionState, error) {
	m.getCalls++
	if m.getErr != nil {
		return session.SessionState{}, m.getErr
	}
	msgs := m.histories[sessionID]
	if limit > 0 && len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	out := make([]session.Message, len(msgs))
	copy(out, msgs)
	return session.SessionState{
		Summary:  m.summaries[sessionID],
		Messages: out,
	}, nil
}

func (m *mockSessionStore) Append(_ context.Context, sessionID string, msgs ...session.Message) error {
	m.appendCalls++
	if m.appendErr != nil {
		return m.appendErr
	}
	m.histories[sessionID] = append(m.histories[sessionID], msgs...)
	return nil
}

func (m *mockSessionStore) Compact(_ context.Context, sessionID string, summary string, keepRecent int) error {
	m.compactCalls++
	if m.compactErr != nil {
		return m.compactErr
	}
	m.summaries[sessionID] = summary
	msgs := m.histories[sessionID]
	if keepRecent > 0 && len(msgs) > keepRecent {
		m.histories[sessionID] = append([]session.Message(nil), msgs[len(msgs)-keepRecent:]...)
	}
	return nil
}

func (m *mockSessionStore) Delete(_ context.Context, sessionID string) error {
	m.deleteCalls++
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.histories, sessionID)
	delete(m.summaries, sessionID)
	return nil
}

type mockMemoryStore struct {
	mu          sync.Mutex
	records     []memory.Record
	searchErr   error
	storeErr    error
	deleteErr   error
	healthErr   error
	searchCalls int
	storeCalls  int
	deleteCalls int
	lastSearch  memory.SearchParams
	deletedIDs  []string
}

func (m *mockMemoryStore) Search(_ context.Context, params memory.SearchParams) ([]memory.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.searchCalls++
	m.lastSearch = params
	if m.searchErr != nil {
		return nil, m.searchErr
	}
	var out []memory.Record
	for _, r := range m.records {
		if params.UserID != "" && r.UserID != params.UserID {
			continue
		}
		out = append(out, r)
		if params.Limit > 0 && len(out) >= params.Limit {
			break
		}
	}
	return out, nil
}

func (m *mockMemoryStore) Store(_ context.Context, records []memory.Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.storeCalls++
	if m.storeErr != nil {
		return m.storeErr
	}
	m.records = append(m.records, records...)
	return nil
}

func (m *mockMemoryStore) Delete(_ context.Context, memoryIDs []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteCalls++
	if m.deleteErr != nil {
		return m.deleteErr
	}
	m.deletedIDs = append(m.deletedIDs, memoryIDs...)
	toDelete := make(map[string]struct{}, len(memoryIDs))
	for _, id := range memoryIDs {
		toDelete[id] = struct{}{}
	}
	remaining := m.records[:0]
	for _, r := range m.records {
		if _, ok := toDelete[r.ID]; !ok {
			remaining = append(remaining, r)
		}
	}
	m.records = remaining
	return nil
}

func (m *mockMemoryStore) Health(_ context.Context) error { return m.healthErr }
func (m *mockMemoryStore) Close() error                   { return nil }

type mockMemoryExtractor struct {
	mu      sync.Mutex
	records []memory.Record
	err     error
	calls   int
	delay   time.Duration
}

func (m *mockMemoryExtractor) Extract(ctx context.Context, _, _ string) ([]memory.Record, error) {
	m.mu.Lock()
	m.calls++
	delay := m.delay
	err := m.err
	out := make([]memory.Record, len(m.records))
	copy(out, m.records)
	m.mu.Unlock()

	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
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
	sessions := newMockSessionStore()

	svc, err := New(
		&mockChunker{}, emb, store, gen, semCache, metrics, calc,
		5, 10, 0.75, 0.15,
		SessionOptions{Store: sessions, HistoryLimit: 10},
		MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "sess-1", "Tell me about Gossip.BZ", 5, nil)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}

	if !res.Cached {
		t.Fatalf("expected Cached=true")
	}
	if res.SessionID != "sess-1" {
		t.Fatalf("expected SessionID=sess-1, got %q", res.SessionID)
	}
	if res.Answer != "A RAG service [sample.md]." {
		t.Fatalf("unexpected Answer: %q", res.Answer)
	}
	if res.CacheDistance == nil || *res.CacheDistance != 0.08 {
		t.Fatalf("unexpected CacheDistance: %v", res.CacheDistance)
	}
	if semCache.lastFilterKey != "none" {
		t.Fatalf("expected filterKey=none, got %q", semCache.lastFilterKey)
	}
	if emb.queryCalls != 1 || store.searchCalls != 0 || gen.calls != 0 {
		t.Fatalf("unexpected calls on cache hit: emb=%d search=%d llm=%d", emb.queryCalls, store.searchCalls, gen.calls)
	}
	if metrics.hitCalls != 1 || metrics.lastSavedCost != 300 || metrics.lastSavedPrompt != 1200 {
		t.Fatalf("unexpected hit metrics: %+v", metrics)
	}
	if len(sessions.histories["sess-1"]) != 2 {
		t.Fatalf("expected cache hit turn appended to session history, got %d messages", len(sessions.histories["sess-1"]))
	}
}

func TestServiceAsk_ExplicitHybridFilterAndFilterScopedCache(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-api", FileName: "api-reference.md", SectionHeading: "API Reference > Authentication", Text: "Use Bearer tokens.", Distance: 0.18},
		},
	}
	gen := &mockGenerator{
		result: llm.GenerateResult{Answer: "Use Bearer tokens [api-reference.md].", PromptTokens: 900, CompletionTokens: 150},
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

	res, err := svc.Ask(context.Background(), "", "", "How does auth work?", 5, &AskFilter{
		FileName: "api-reference.md",
		Section:  "Authentication",
	})
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}

	if store.lastFilter.FileName != "api-reference.md" {
		t.Fatalf("expected FileName filter api-reference.md, got %+v", store.lastFilter)
	}
	if len(store.lastFilter.SectionTerms) != 1 || store.lastFilter.SectionTerms[0] != "authentication" {
		t.Fatalf("expected section term authentication, got %+v", store.lastFilter.SectionTerms)
	}
	if res.AppliedFilters == nil || res.AppliedFilters.Source != "explicit" {
		t.Fatalf("expected explicit AppliedFilters, got %+v", res.AppliedFilters)
	}
	if semCache.lastPut.FilterKey == "" || semCache.lastPut.FilterKey == "none" {
		t.Fatalf("expected non-default filter key in semantic cache, got %q", semCache.lastPut.FilterKey)
	}
	if semCache.lastFilterKey != semCache.lastPut.FilterKey {
		t.Fatalf("expected lookup and put filter keys to match: %q vs %q", semCache.lastFilterKey, semCache.lastPut.FilterKey)
	}
}

func TestServiceAsk_AutoNLFileNameDetectionAndFallback(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		fileNames: []string{"api-reference.md", "deployment-guide.md"},
		searchFn: func(_ context.Context, _ []float32, _ int, filter vectorstore.SearchFilter) ([]vectorstore.HIT, error) {
			if filter.FileName == "api-reference.md" {
				return []vectorstore.HIT{
					{DocumentUid: "d1", FileName: "api-reference.md", SectionHeading: "Authentication", Text: "Use OAuth2.", Distance: 0.15},
				}, nil
			}
			return nil, nil
		},
	}
	gen := &mockGenerator{result: llm.GenerateResult{Answer: "OAuth2 [api-reference.md]."}}

	svc, err := New(
		&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "", "How does authentication work in the API reference?", 5, nil)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if res.AppliedFilters == nil || res.AppliedFilters.FileName != "api-reference.md" || res.AppliedFilters.Source != "auto_query" {
		t.Fatalf("expected auto-detected api-reference.md filter, got %+v", res.AppliedFilters)
	}
	if gen.filterCalls != 0 {
		t.Fatalf("expected deterministic match to avoid extra LLM filter call, got %d", gen.filterCalls)
	}

	storeFallback := &mockStore{
		fileNames: []string{"api-reference.md"},
		searchFn: func(_ context.Context, _ []float32, _ int, filter vectorstore.SearchFilter) ([]vectorstore.HIT, error) {
			if !filter.IsEmpty() {
				return []vectorstore.HIT{}, nil
			}
			return []vectorstore.HIT{
				{DocumentUid: "d2", FileName: "general.md", Text: "Fallback hit.", Distance: 0.2},
			}, nil
		},
	}
	svcFallback, err := New(
		&mockChunker{}, emb, storeFallback, gen, nil, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svcFallback.Close(context.Background())

	resFb, err := svcFallback.Ask(context.Background(), "", "", "What does the API reference say about billing?", 5, nil)
	if err != nil {
		t.Fatalf("Ask() fallback error = %v", err)
	}
	if resFb.AppliedFilters == nil || !resFb.AppliedFilters.FallbackUnfiltered {
		t.Fatalf("expected FallbackUnfiltered=true, got %+v", resFb.AppliedFilters)
	}
	if len(resFb.Sources) != 1 || resFb.Sources[0].FileName != "general.md" {
		t.Fatalf("expected fallback source general.md, got %+v", resFb.Sources)
	}
}

func TestServiceAsk_MemoryDrivenSectionPrioritization(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		searchFn: func(_ context.Context, _ []float32, _ int, filter vectorstore.SearchFilter) ([]vectorstore.HIT, error) {
			if filter.SectionMatchAny && len(filter.SectionTerms) > 0 {
				return []vectorstore.HIT{
					{DocumentUid: "d1", FileName: "guide.md", SectionHeading: "Authentication > JWT", Text: "Auth chunk", Index: 2, Distance: 0.26},
				}, nil
			}
			return []vectorstore.HIT{
				{DocumentUid: "d1", FileName: "guide.md", SectionHeading: "Overview", Text: "General chunk", Index: 0, Distance: 0.22},
				{DocumentUid: "d1", FileName: "guide.md", SectionHeading: "Authentication > JWT", Text: "Auth chunk", Index: 2, Distance: 0.26},
			}, nil
		},
	}
	gen := &mockGenerator{result: llm.GenerateResult{Answer: "Prioritized auth answer [guide.md]."}}
	memStore := &mockMemoryStore{
		records: []memory.Record{
			{ID: "m1", UserID: "alice", Text: "User is working on authentication", Topics: []string{"authentication", "jwt"}},
		},
	}

	svc, err := New(
		&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{},
		MemoryOptions{Store: memStore},
		HybridOptions{MemorySectionBoost: 0.10},
		ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "alice", "", "How should I configure middleware?", 5, nil)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if len(res.Sources) != 2 {
		t.Fatalf("expected 2 merged deduplicated sources, got %d", len(res.Sources))
	}
	if res.Sources[0].SectionHeading != "Authentication > JWT" {
		t.Fatalf("expected memory-prioritized auth section first, got %+v", res.Sources)
	}
	if res.AppliedFilters == nil || len(res.AppliedFilters.MemoryBoostTopics) == 0 {
		t.Fatalf("expected MemoryBoostTopics in AppliedFilters, got %+v", res.AppliedFilters)
	}
}

func TestServiceAsk_ConversationSummarizationCompactsLongHistory(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "d1", FileName: "auth.md", Text: "Refresh tokens expire in 7d.", Distance: 0.2},
		},
	}
	gen := &mockGenerator{
		result:          llm.GenerateResult{Answer: "Refresh tokens expire in 7d [auth.md]."},
		rewriteResult:   llm.GenerateResult{Answer: "When do OAuth2 refresh tokens expire?"},
		summarizeResult: llm.GenerateResult{Answer: "User asked about OAuth2 setup and PKCE flow."},
	}
	sessions := newMockSessionStore()
	longText := strings.Repeat("token oauth2 authentication session details ", 12)
	sessions.histories["long-sess"] = []session.Message{
		{Role: session.RoleUser, Content: "Turn 1: " + longText},
		{Role: session.RoleAssistant, Content: "Reply 1: " + longText},
		{Role: session.RoleUser, Content: "Turn 2: " + longText},
		{Role: session.RoleAssistant, Content: "Reply 2: " + longText},
		{Role: session.RoleUser, Content: "Turn 3 recent question"},
		{Role: session.RoleAssistant, Content: "Reply 3 recent answer"},
	}

	svc, err := New(
		&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{
			Store:                 sessions,
			HistoryLimit:          10,
			SummaryTokenThreshold: 50,
			RecentMessages:        2,
		},
		MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "long-sess", "When do they expire?", 5, nil)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if !res.ConversationSummarized {
		t.Fatalf("expected ConversationSummarized=true")
	}
	if gen.summarizeCalls != 1 || sessions.compactCalls != 1 {
		t.Fatalf("expected 1 summarize call and 1 compact call, got sum=%d compact=%d", gen.summarizeCalls, sessions.compactCalls)
	}
	if sessions.summaries["long-sess"] != "User asked about OAuth2 setup and PKCE flow." {
		t.Fatalf("unexpected persisted summary: %q", sessions.summaries["long-sess"])
	}
	if len(gen.lastHistory) != 2 {
		t.Fatalf("expected only 2 recent messages passed verbatim to LLM, got %d", len(gen.lastHistory))
	}
	if !strings.Contains(gen.lastUserPrompt, "Conversation Summary (earlier turns):") {
		t.Fatalf("expected rolling summary injected into RAG user prompt, got:\n%s", gen.lastUserPrompt)
	}
	if !strings.Contains(gen.lastRewriteInput, "Earlier Conversation Summary:") {
		t.Fatalf("expected rolling summary injected into rewrite prompt, got:\n%s", gen.lastRewriteInput)
	}
}

func TestServiceAsk_SummarizationFailureDegradesToRecentWindow(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{{DocumentUid: "d1", FileName: "doc.md", Text: "Content", Distance: 0.2}},
	}
	gen := &mockGenerator{
		result:       llm.GenerateResult{Answer: "Answered gracefully [doc.md]."},
		summarizeErr: errors.New("summarizer timeout"),
	}
	sessions := newMockSessionStore()
	longText := strings.Repeat("details ", 40)
	sessions.histories["s-fail"] = []session.Message{
		{Role: session.RoleUser, Content: longText},
		{Role: session.RoleAssistant, Content: longText},
		{Role: session.RoleUser, Content: "recent user"},
		{Role: session.RoleAssistant, Content: "recent assistant"},
	}

	svc, err := New(
		&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{Store: sessions, SummaryTokenThreshold: 20, RecentMessages: 2},
		MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "s-fail", "Follow up", 5, nil)
	if err != nil {
		t.Fatalf("Ask() should degrade gracefully on summarizer failure: %v", err)
	}
	if res.ConversationSummarized {
		t.Fatalf("expected ConversationSummarized=false on failure")
	}
	if len(gen.lastHistory) != 2 {
		t.Fatalf("expected history trimmed to recent 2 messages on summarizer failure, got %d", len(gen.lastHistory))
	}
	if !containsString(res.Degraded, "session_summarizer") {
		t.Fatalf("expected session_summarizer in Degraded, got %v", res.Degraded)
	}
}

func TestServiceAsk_CircuitBreakerOpensOnCacheAndMemoryOutageAndHealthReportsDegraded(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{{DocumentUid: "d1", FileName: "doc.md", Text: "Essential data", Distance: 0.15}},
	}
	gen := &mockGenerator{result: llm.GenerateResult{Answer: "Essential answer [doc.md]."}}
	semCache := &mockCache{
		lookupErr: errors.New("cache down"),
		putErr:    errors.New("cache down"),
		pingErr:   errors.New("cache down"),
	}
	memStore := &mockMemoryStore{
		searchErr: errors.New("memory down"),
		healthErr: errors.New("memory down"),
	}

	svc, err := New(
		&mockChunker{}, emb, store, gen, semCache, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{},
		MemoryOptions{Store: memStore},
		HybridOptions{},
		ResilienceOptions{BreakerFailureThreshold: 2, BreakerCooldown: time.Minute},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	for i := 0; i < 4; i++ {
		res, err := svc.Ask(context.Background(), "alice", "", "Question during outage", 5, nil)
		if err != nil {
			t.Fatalf("Ask() call %d failed: %v", i, err)
		}
		if res.Answer != "Essential answer [doc.md]." {
			t.Fatalf("unexpected answer: %q", res.Answer)
		}
		if !containsString(res.Degraded, "semantic_cache") || !containsString(res.Degraded, "long_term_memory") {
			t.Fatalf("expected degraded cache and memory reported, got %v", res.Degraded)
		}
	}

	if memStore.searchCalls != 2 {
		t.Fatalf("expected memory circuit breaker to open after 2 failures and short-circuit remaining calls, got %d calls", memStore.searchCalls)
	}
	if semCache.lookupCalls != 1 {
		t.Fatalf("expected cache circuit breaker to open after lookup+put failure (2 total) and short-circuit remaining calls, got %d lookup calls", semCache.lookupCalls)
	}

	report := svc.Health(context.Background())
	if report.Status != "degraded" {
		t.Fatalf("expected overall health=degraded, got %+v", report)
	}
	if report.Components["semanticCache"].Breaker == nil || report.Components["semanticCache"].Breaker.State != resilience.StateOpen {
		t.Fatalf("expected open semanticCache breaker in health report, got %+v", report.Components["semanticCache"])
	}

	store.pingErr = errors.New("redis dead")
	unhealthyReport := svc.Health(context.Background())
	if unhealthyReport.Status != "unhealthy" {
		t.Fatalf("expected overall health=unhealthy when essential vectorStore is down, got %+v", unhealthyReport)
	}
}

func TestServiceAsk_LongTermMemoryPersistsAcrossSessionsAndBypassesGlobalCache(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "auth.md", Text: "Verify JWT signatures using JWKS.", Distance: 0.2},
		},
	}
	gen := &mockGenerator{
		result: llm.GenerateResult{
			Answer:           "Here is how to verify JWTs in Go for your payments microservice [auth.md].",
			PromptTokens:     1200,
			CompletionTokens: 250,
		},
	}
	semCache := &mockCache{
		match: &cache.Match{
			Entry: cache.Entry{
				Question: "How do I verify JWTs?",
				Answer:   "Generic cached answer.",
			},
			Distance: 0.05,
		},
	}
	metrics := &mockMetrics{}
	calc := cache.NewCostCalculator(0.15, 0.60, 0.0005)
	sessions := newMockSessionStore()
	memStore := &mockMemoryStore{}
	extractor := &mockMemoryExtractor{
		records: []memory.Record{
			{
				ID:         "mem-go-payments",
				Text:       "User is working on the payments microservice in Go",
				MemoryType: memory.MemoryTypeSemantic,
				Topics:     []string{"go", "payments"},
				Entities:   []string{"Go"},
			},
		},
	}

	svc, err := New(
		&mockChunker{}, emb, store, gen, semCache, metrics, calc,
		5, 10, 0.75, 0.15,
		SessionOptions{Store: sessions, HistoryLimit: 10},
		MemoryOptions{
			Store:             memStore,
			Extractor:         extractor,
			SearchLimit:       5,
			DistanceThreshold: 0.45,
			ExtractTimeout:    5 * time.Second,
		},
		HybridOptions{},
		ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res1, err := svc.Ask(context.Background(), "alice", "session-1", "I'm working on the payments microservice in Go. How do I verify JWTs?", 5, nil)
	if err != nil {
		t.Fatalf("Session 1 Ask() error = %v", err)
	}
	if res1.UserID != "alice" {
		t.Fatalf("expected UserID=alice, got %q", res1.UserID)
	}
	svc.WaitForBackgroundTasks()

	lookupBefore := semCache.lookupCalls
	putBefore := semCache.putCalls
	res2, err := svc.Ask(context.Background(), "alice", "session-2", "How do I verify JWTs?", 5, nil)
	if err != nil {
		t.Fatalf("Session 2 Ask() error = %v", err)
	}
	svc.WaitForBackgroundTasks()

	if res2.Cached {
		t.Fatalf("expected personalized answer to bypass global semantic cache")
	}
	if semCache.lookupCalls != lookupBefore || semCache.putCalls != putBefore {
		t.Fatalf("expected global semantic cache skipped when long-term memories are present")
	}
	if len(res2.MemoriesUsed) != 1 || !strings.Contains(res2.MemoriesUsed[0].Text, "payments microservice in Go") {
		t.Fatalf("expected recalled memory in AskResult.MemoriesUsed, got %+v", res2.MemoriesUsed)
	}
}

func TestServiceIngest_StoresSectionHeadingAndInvalidatesCache(t *testing.T) {
	ch := &mockChunker{
		chunks: []chunking.Chunk{
			{Text: "hello world", Metadata: chunking.Metadata{DocumentUid: "u1", FileName: "doc.md", SectionHeading: "Intro > Overview", Index: 0}},
		},
	}
	emb := &mockEmbedder{docVecs: [][]float32{{0.1, 0.2, 0.3}}}
	store := &mockStore{}
	gen := &mockGenerator{}
	semCache := &mockCache{}

	svc, err := New(
		ch, emb, store, gen, semCache, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	_, err = svc.Ingest(context.Background(), docs.Document{
		DocumentUid: "u1",
		FileName:    "doc.md",
		Content:     "hello world",
	})
	if err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}
	if store.upsertCalls != 1 || len(store.lastUpserted) != 1 || store.lastUpserted[0].SectionHeading != "Intro > Overview" {
		t.Fatalf("expected SectionHeading persisted on upsert, got %+v", store.lastUpserted)
	}
	if semCache.invalidateCalls != 1 {
		t.Fatalf("expected 1 cache invalidate call on ingest, got %d", semCache.invalidateCalls)
	}
}

func TestServiceSessionAndMemoryLifecycle(t *testing.T) {
	sessions := newMockSessionStore()
	sessions.summaries["demo-1"] = "Earlier summary"
	sessions.histories["demo-1"] = []session.Message{
		{Role: session.RoleUser, Content: "Hi"},
		{Role: session.RoleAssistant, Content: "Hello"},
	}
	memStore := &mockMemoryStore{}

	svc, err := New(
		&mockChunker{}, &mockEmbedder{}, &mockStore{}, &mockGenerator{}, nil, nil, cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		SessionOptions{Store: sessions},
		MemoryOptions{Store: memStore},
		HybridOptions{}, ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	state, err := svc.GetSessionState(context.Background(), "demo-1")
	if err != nil || state.Summary != "Earlier summary" || len(state.Messages) != 2 {
		t.Fatalf("unexpected session state: %+v (err=%v)", state, err)
	}
	if err := svc.ClearSession(context.Background(), "demo-1"); err != nil {
		t.Fatalf("ClearSession() error = %v", err)
	}
	after, err := svc.GetSessionState(context.Background(), "demo-1")
	if err != nil || after.Summary != "" || len(after.Messages) != 0 {
		t.Fatalf("expected cleared session state, got %+v (err=%v)", after, err)
	}

	added, err := svc.AddMemory(context.Background(), "alice", "User prefers Go", "semantic", []string{"go"}, []string{"Go"})
	if err != nil || added.ID == "" {
		t.Fatalf("AddMemory() failed: %+v (err=%v)", added, err)
	}
	if err := svc.DeleteMemory(context.Background(), added.ID); err != nil {
		t.Fatalf("DeleteMemory() error = %v", err)
	}
}

func TestServiceAsk_OmitSourcesWhenDocumentsDoNotContainAnswer(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "company-handbook.md", SectionHeading: "Sick Leave", Text: "10 paid sick days.", Index: 0, Distance: 0.48},
			{DocumentUid: "doc-1", FileName: "company-handbook.md", SectionHeading: "Remote Policy", Text: "Hybrid-first.", Index: 1, Distance: 0.52},
		},
	}

	t.Run("SOURCES_USED NONE returns empty sources and caches empty sources", func(t *testing.T) {
		gen := &mockGenerator{
			result: llm.GenerateResult{
				Answer: "The provided document context does not contain information about the current weather in Paris.\nSOURCES_USED: NONE",
			},
		}
		semCache := &mockCache{}
		sessions := newMockSessionStore()

		svc, err := New(
			&mockChunker{}, emb, store, gen, semCache, nil, cache.CostCalculator{},
			5, 10, 0.75, 0.15,
			SessionOptions{Store: sessions}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		defer svc.Close(context.Background())

		res, err := svc.Ask(context.Background(), "", "sess-weather", "What is the current weather in Paris?", 5, nil)
		if err != nil {
			t.Fatalf("Ask() error = %v", err)
		}
		wantAns := "The provided document context does not contain information about the current weather in Paris."
		if res.Answer != wantAns {
			t.Fatalf("Answer = %q, want %q", res.Answer, wantAns)
		}
		if len(res.Sources) != 0 {
			t.Fatalf("expected 0 sources when answer not in docs, got %d: %+v", len(res.Sources), res.Sources)
		}
		if len(semCache.lastPut.Sources) != 0 {
			t.Fatalf("expected semantic cache entry to store 0 sources, got %d", len(semCache.lastPut.Sources))
		}
		if semCache.lastPut.Answer != wantAns {
			t.Fatalf("expected metadata stripped from cached answer, got %q", semCache.lastPut.Answer)
		}
		if hist := sessions.histories["sess-weather"]; len(hist) != 2 || hist[1].Content != wantAns {
			t.Fatalf("expected metadata stripped from session history, got %+v", hist)
		}
	})

	t.Run("SOURCES_USED subset returns only used chunks", func(t *testing.T) {
		gen := &mockGenerator{
			result: llm.GenerateResult{
				Answer: "Acme Cloud is hybrid-first [company-handbook.md].\nSOURCES_USED: 2",
			},
		}

		svc, err := New(
			&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{},
			5, 10, 0.75, 0.15,
			SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		defer svc.Close(context.Background())

		res, err := svc.Ask(context.Background(), "", "", "What is the remote policy?", 5, nil)
		if err != nil {
			t.Fatalf("Ask() error = %v", err)
		}
		if len(res.Sources) != 1 || res.Sources[0].SectionHeading != "Remote Policy" {
			t.Fatalf("expected only Remote Policy chunk, got %+v", res.Sources)
		}
	})

	t.Run("stale cached refusal entry has sources stripped on cache hit", func(t *testing.T) {
		semCache := &mockCache{
			match: &cache.Match{
				Entry: cache.Entry{
					Question: "What is the current weather in Paris?",
					Answer:   "The provided document context does not contain information about the current weather in Paris.",
					Sources:  store.hits,
				},
				Distance: 0.02,
			},
		}

		svc, err := New(
			&mockChunker{}, emb, store, &mockGenerator{}, semCache, nil, cache.CostCalculator{},
			5, 10, 0.75, 0.15,
			SessionOptions{}, MemoryOptions{}, HybridOptions{}, ResilienceOptions{},
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		defer svc.Close(context.Background())

		res, err := svc.Ask(context.Background(), "", "", "What is the current weather in Paris?", 5, nil)
		if err != nil {
			t.Fatalf("Ask() error = %v", err)
		}
		if !res.Cached {
			t.Fatalf("expected Cached=true")
		}
		if len(res.Sources) != 0 {
			t.Fatalf("expected stale cached refusal sources stripped, got %d", len(res.Sources))
		}
	})
}

func containsString(items []string, target string) bool {
	for _, s := range items {
		if s == target {
			return true
		}
	}
	return false
}
