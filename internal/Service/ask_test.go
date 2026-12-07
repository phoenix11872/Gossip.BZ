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
	mu               sync.Mutex
	result           llm.GenerateResult
	rewriteResult    llm.GenerateResult
	rewriteErr       error
	calls            int
	rewriteCalls     int
	lastHistory      []llm.ChatMessage
	lastSystemPrompt string
	lastUserPrompt   string
}

func (m *mockGenerator) Generate(_ context.Context, systemPrompt, userPrompt string) (llm.GenerateResult, error) {
	m.mu.Lock()
	if systemPrompt == llm.RewriteSystemPrompt {
		m.rewriteCalls++
		err := m.rewriteErr
		res := m.rewriteResult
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

type mockSessionStore struct {
	histories   map[string][]session.Message
	getErr      error
	appendErr   error
	deleteErr   error
	getCalls    int
	appendCalls int
	deleteCalls int
}

func newMockSessionStore() *mockSessionStore {
	return &mockSessionStore{histories: make(map[string][]session.Message)}
}

func (m *mockSessionStore) GetHistory(_ context.Context, sessionID string, limit int) ([]session.Message, error) {
	m.getCalls++
	if m.getErr != nil {
		return nil, m.getErr
	}
	msgs := m.histories[sessionID]
	if limit > 0 && len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	out := make([]session.Message, len(msgs))
	copy(out, msgs)
	return out, nil
}

func (m *mockSessionStore) Append(_ context.Context, sessionID string, msgs ...session.Message) error {
	m.appendCalls++
	if m.appendErr != nil {
		return m.appendErr
	}
	m.histories[sessionID] = append(m.histories[sessionID], msgs...)
	return nil
}

func (m *mockSessionStore) Delete(_ context.Context, sessionID string) error {
	m.deleteCalls++
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.histories, sessionID)
	return nil
}

type mockMemoryStore struct {
	mu          sync.Mutex
	records     []memory.Record
	searchErr   error
	storeErr    error
	deleteErr   error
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

func (m *mockMemoryStore) Health(_ context.Context) error { return nil }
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

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10, MemoryOptions{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "sess-1", "Tell me about Gossip.BZ", 5)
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
	if emb.queryCalls != 1 {
		t.Fatalf("expected 1 embedding call, got %d", emb.queryCalls)
	}
	if store.searchCalls != 0 {
		t.Fatalf("expected 0 vector store searches on cache hit, got %d", store.searchCalls)
	}
	if gen.calls != 0 || gen.rewriteCalls != 0 {
		t.Fatalf("expected 0 LLM calls on turn-1 cache hit, got gen=%d rewrite=%d", gen.calls, gen.rewriteCalls)
	}
	if metrics.hitCalls != 1 || metrics.lastSavedCost != 300 || metrics.lastSavedPrompt != 1200 {
		t.Fatalf("unexpected hit metrics: %+v", metrics)
	}
	if len(sessions.histories["sess-1"]) != 2 {
		t.Fatalf("expected cache hit turn to be appended to session history, got %d messages", len(sessions.histories["sess-1"]))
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
	sessions := newMockSessionStore()

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10, MemoryOptions{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "", "What is in sample?", 5)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}

	if res.Cached {
		t.Fatalf("expected Cached=false")
	}
	if res.SessionID == "" {
		t.Fatalf("expected auto-generated SessionID when omitted")
	}
	if gen.calls != 1 || gen.rewriteCalls != 0 || store.searchCalls != 1 || semCache.putCalls != 1 {
		t.Fatalf("expected 1 search, 1 LLM call, 0 rewrites, 1 cache put; got search=%d llm=%d rewrite=%d put=%d",
			store.searchCalls, gen.calls, gen.rewriteCalls, semCache.putCalls)
	}
	if semCache.lastPut.LLMCostMicros != 600 {
		t.Fatalf("expected cached LLMCostMicros=600, got %d", semCache.lastPut.LLMCostMicros)
	}
	if metrics.missCalls != 1 || metrics.lastMissCost != 600 {
		t.Fatalf("unexpected miss metrics: %+v", metrics)
	}
	if len(sessions.histories[res.SessionID]) != 2 {
		t.Fatalf("expected 2 stored session messages, got %d", len(sessions.histories[res.SessionID]))
	}
}

func TestServiceAsk_MultiTurnFollowUpRewritesQueryAndUsesHistory(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "auth.md", Text: "Use POST /token/refresh with refresh_token.", Distance: 0.2},
		},
	}
	gen := &mockGenerator{
		result: llm.GenerateResult{
			Answer:           "OAuth2 authorization code flow issues access and refresh tokens [auth.md].",
			PromptTokens:     1000,
			CompletionTokens: 200,
		},
		rewriteResult: llm.GenerateResult{
			Answer: "How do I refresh the OAuth2 authentication token?",
		},
	}
	semCache := &mockCache{}
	metrics := &mockMetrics{}
	calc := cache.NewCostCalculator(0.15, 0.60, 0.0005)
	sessions := newMockSessionStore()

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10, MemoryOptions{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res1, err := svc.Ask(context.Background(), "", "auth-chat", "What is the authentication flow?", 5)
	if err != nil {
		t.Fatalf("Turn 1 Ask() error = %v", err)
	}
	if gen.rewriteCalls != 0 {
		t.Fatalf("expected 0 rewrite calls on turn 1, got %d", gen.rewriteCalls)
	}
	if res1.RewrittenQuestion != "" {
		t.Fatalf("expected empty RewrittenQuestion on turn 1, got %q", res1.RewrittenQuestion)
	}

	gen.result.Answer = "Send your refresh_token to POST /token/refresh [auth.md]."
	res2, err := svc.Ask(context.Background(), "", "auth-chat", "How do I refresh the token?", 5)
	if err != nil {
		t.Fatalf("Turn 2 Ask() error = %v", err)
	}
	if gen.rewriteCalls != 1 {
		t.Fatalf("expected 1 rewrite call on turn 2, got %d", gen.rewriteCalls)
	}
	wantRewritten := "How do I refresh the OAuth2 authentication token?"
	if res2.RewrittenQuestion != wantRewritten {
		t.Fatalf("expected RewrittenQuestion=%q, got %q", wantRewritten, res2.RewrittenQuestion)
	}
	if emb.lastQueried != wantRewritten {
		t.Fatalf("expected embedder to embed rewritten query %q, got %q", wantRewritten, emb.lastQueried)
	}
	if semCache.lastPut.Question != wantRewritten {
		t.Fatalf("expected semantic cache to store rewritten query %q, got %q", wantRewritten, semCache.lastPut.Question)
	}
	if len(gen.lastHistory) != 2 {
		t.Fatalf("expected 2 history messages passed to GenerateWithHistory, got %d", len(gen.lastHistory))
	}
	if gen.lastHistory[0].Role != session.RoleUser || gen.lastHistory[1].Role != session.RoleAssistant {
		t.Fatalf("unexpected history roles: %+v", gen.lastHistory)
	}
	if len(sessions.histories["auth-chat"]) != 4 {
		t.Fatalf("expected 4 total stored messages after 2 turns, got %d", len(sessions.histories["auth-chat"]))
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
		&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions,
		5, 10, 0.75, 0.15, 10,
		MemoryOptions{
			Store:             memStore,
			Extractor:         extractor,
			SearchLimit:       5,
			DistanceThreshold: 0.45,
			ExtractTimeout:    5 * time.Second,
		},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res1, err := svc.Ask(context.Background(), "alice", "session-1", "I'm working on the payments microservice in Go. How do I verify JWTs?", 5)
	if err != nil {
		t.Fatalf("Session 1 Ask() error = %v", err)
	}
	if res1.UserID != "alice" {
		t.Fatalf("expected UserID=alice, got %q", res1.UserID)
	}
	svc.WaitForBackgroundTasks()

	memStore.mu.Lock()
	storedCount := len(memStore.records)
	storedUser := ""
	storedSess := ""
	if storedCount > 0 {
		storedUser = memStore.records[0].UserID
		storedSess = memStore.records[0].SessionID
	}
	memStore.mu.Unlock()

	if storedCount != 1 || storedUser != "alice" || storedSess != "session-1" {
		t.Fatalf("expected 1 extracted memory tagged for alice/session-1, got count=%d user=%q sess=%q", storedCount, storedUser, storedSess)
	}

	lookupBefore := semCache.lookupCalls
	putBefore := semCache.putCalls
	res2, err := svc.Ask(context.Background(), "alice", "session-2", "How do I verify JWTs?", 5)
	if err != nil {
		t.Fatalf("Session 2 Ask() error = %v", err)
	}
	svc.WaitForBackgroundTasks()

	if res2.Cached {
		t.Fatalf("expected personalized answer to bypass global semantic cache")
	}
	if semCache.lookupCalls != lookupBefore || semCache.putCalls != putBefore {
		t.Fatalf("expected global semantic cache lookup and put to be skipped when long-term memories are present")
	}
	if len(res2.MemoriesUsed) != 1 || !strings.Contains(res2.MemoriesUsed[0].Text, "payments microservice in Go") {
		t.Fatalf("expected recalled memory in AskResult.MemoriesUsed, got %+v", res2.MemoriesUsed)
	}
	if !strings.Contains(gen.lastUserPrompt, "Long-Term User Memory:") || !strings.Contains(gen.lastUserPrompt, "payments microservice in Go") {
		t.Fatalf("expected long-term memory injected into RAG prompt, got:\n%s", gen.lastUserPrompt)
	}
	if !strings.Contains(gen.lastUserPrompt, "Source: auth.md") {
		t.Fatalf("expected document chunk in RAG prompt, got:\n%s", gen.lastUserPrompt)
	}
}

func TestServiceAsk_CapturesContextEvenWhenNoDocumentsMatch(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "sample.md", Text: "Irrelevant", Distance: 0.95},
		},
	}
	gen := &mockGenerator{}
	memStore := &mockMemoryStore{}
	extractor := &mockMemoryExtractor{
		records: []memory.Record{
			{ID: "mem-py", Text: "User prefers Python examples", MemoryType: memory.MemoryTypeSemantic},
		},
	}

	svc, err := New(
		&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{}, newMockSessionStore(),
		5, 10, 0.75, 0.15, 10,
		MemoryOptions{Store: memStore, Extractor: extractor},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "bob", "sess-ctx", "Remember that I prefer Python examples.", 5)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	svc.WaitForBackgroundTasks()

	if res.Cached || len(res.Sources) != 0 {
		t.Fatalf("expected fallback with 0 sources")
	}
	memStore.mu.Lock()
	defer memStore.mu.Unlock()
	if len(memStore.records) != 1 || memStore.records[0].UserID != "bob" {
		t.Fatalf("expected user context to be stored even when no document chunks matched, got %+v", memStore.records)
	}
}

func TestServiceAsk_GracefulDegradationOnMemoryErrors(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "sample.md", Text: "Chunk", Distance: 0.2},
		},
	}
	gen := &mockGenerator{
		result: llm.GenerateResult{Answer: "Answer despite memory outage"},
	}
	memStore := &mockMemoryStore{
		searchErr: errors.New("memory server down"),
		storeErr:  errors.New("memory server down"),
	}
	extractor := &mockMemoryExtractor{
		err: errors.New("extractor timeout"),
	}

	svc, err := New(
		&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{}, nil,
		5, 10, 0.75, 0.15, 10,
		MemoryOptions{Store: memStore, Extractor: extractor},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "alice", "", "Question during memory outage", 5)
	if err != nil {
		t.Fatalf("Ask() should degrade gracefully when memory server fails, got %v", err)
	}
	svc.WaitForBackgroundTasks()

	if res.Answer != "Answer despite memory outage" {
		t.Fatalf("unexpected Answer: %q", res.Answer)
	}
}

func TestServiceAsk_GracefulDegradationOnSessionAndRewriteErrors(t *testing.T) {
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{
			{DocumentUid: "doc-1", FileName: "sample.md", Text: "Chunk", Distance: 0.2},
		},
	}
	gen := &mockGenerator{
		result:     llm.GenerateResult{Answer: "Answer despite errors"},
		rewriteErr: errors.New("rewrite timeout"),
	}
	semCache := &mockCache{}
	metrics := &mockMetrics{}
	calc := cache.NewCostCalculator(0.15, 0.60, 0.0005)
	sessions := newMockSessionStore()
	sessions.histories["sess-err"] = []session.Message{
		{Role: session.RoleUser, Content: "Earlier question"},
		{Role: session.RoleAssistant, Content: "Earlier answer"},
	}
	sessions.appendErr = errors.New("redis write failed")

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10, MemoryOptions{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "sess-err", "Follow-up question", 5)
	if err != nil {
		t.Fatalf("Ask() should degrade gracefully on rewrite/append errors, got %v", err)
	}
	if res.Answer != "Answer despite errors" {
		t.Fatalf("unexpected Answer: %q", res.Answer)
	}
	if emb.lastQueried != "Follow-up question" {
		t.Fatalf("expected fallback to original question on rewrite error, got %q", emb.lastQueried)
	}

	sessions.getErr = errors.New("redis read timeout")
	res2, err := svc.Ask(context.Background(), "", "sess-err", "Another question", 5)
	if err != nil {
		t.Fatalf("Ask() should degrade gracefully on session read error, got %v", err)
	}
	if res2.Answer != "Answer despite errors" {
		t.Fatalf("unexpected Answer on read error: %q", res2.Answer)
	}
}

func TestServiceAsk_DoesNotCacheOrRecordEmptyFallback(t *testing.T) {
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
	sessions := newMockSessionStore()

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10, MemoryOptions{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "sess-empty", "Unrelated question", 5)
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if res.Cached || gen.calls != 0 || semCache.putCalls != 0 || sessions.appendCalls != 0 {
		t.Fatalf("expected fallback to skip LLM, cache put, and session append; cached=%v llm=%d put=%d append=%d",
			res.Cached, gen.calls, semCache.putCalls, sessions.appendCalls)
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

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, nil, 5, 10, 0.75, 0.15, 10, MemoryOptions{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	res, err := svc.Ask(context.Background(), "", "", "Question during cache outage", 5)
	if err != nil {
		t.Fatalf("Ask() should degrade gracefully, got error: %v", err)
	}
	if res.Answer != "Answer despite cache outage" {
		t.Fatalf("unexpected Answer: %q", res.Answer)
	}
}

func TestServiceSessionLifecycle(t *testing.T) {
	sessions := newMockSessionStore()
	sessions.histories["demo-1"] = []session.Message{
		{Role: session.RoleUser, Content: "Hi"},
		{Role: session.RoleAssistant, Content: "Hello"},
	}

	svc, err := New(&mockChunker{}, &mockEmbedder{}, &mockStore{}, &mockGenerator{}, nil, nil, cache.CostCalculator{}, sessions, 5, 10, 0.75, 0.15, 10, MemoryOptions{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close(context.Background())

	history, err := svc.GetSessionHistory(context.Background(), "demo-1")
	if err != nil {
		t.Fatalf("GetSessionHistory() error = %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(history))
	}

	if err := svc.ClearSession(context.Background(), "demo-1"); err != nil {
		t.Fatalf("ClearSession() error = %v", err)
	}
	historyAfter, err := svc.GetSessionHistory(context.Background(), "demo-1")
	if err != nil {
		t.Fatalf("GetSessionHistory() after clear error = %v", err)
	}
	if len(historyAfter) != 0 {
		t.Fatalf("expected empty history after clear, got %d", len(historyAfter))
	}

	if _, err := svc.GetSessionHistory(context.Background(), "bad:id"); !errors.Is(err, session.ErrInvalidSessionID) {
		t.Fatalf("expected ErrInvalidSessionID for invalid session ID, got %v", err)
	}
}

func TestServiceMemoryLifecycleAndCloseDrain(t *testing.T) {
	memStore := &mockMemoryStore{}
	extractor := &mockMemoryExtractor{
		delay: 40 * time.Millisecond,
		records: []memory.Record{
			{ID: "bg-1", Text: "User builds Go services", MemoryType: memory.MemoryTypeSemantic},
		},
	}
	emb := &mockEmbedder{queryVec: []float32{0.1, 0.2, 0.3}}
	store := &mockStore{
		hits: []vectorstore.HIT{{FileName: "a.md", Text: "info", Distance: 0.1}},
	}
	gen := &mockGenerator{result: llm.GenerateResult{Answer: "ok"}}

	svc, err := New(
		&mockChunker{}, emb, store, gen, nil, nil, cache.CostCalculator{}, nil,
		5, 10, 0.75, 0.15, 10,
		MemoryOptions{Store: memStore, Extractor: extractor, ExtractTimeout: 2 * time.Second},
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	added, err := svc.AddMemory(context.Background(), "alice", "User prefers Go", "semantic", []string{"go"}, []string{"Go"})
	if err != nil {
		t.Fatalf("AddMemory() error = %v", err)
	}
	if added.ID == "" || added.UserID != "alice" {
		t.Fatalf("unexpected added memory: %+v", added)
	}

	found, err := svc.SearchMemories(context.Background(), "alice", "Go", 5)
	if err != nil {
		t.Fatalf("SearchMemories() error = %v", err)
	}
	if len(found) != 1 || found[0].ID != added.ID {
		t.Fatalf("unexpected SearchMemories result: %+v", found)
	}

	if err := svc.DeleteMemory(context.Background(), added.ID); err != nil {
		t.Fatalf("DeleteMemory() error = %v", err)
	}
	afterDel, err := svc.SearchMemories(context.Background(), "alice", "", 5)
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("expected 0 memories after delete, got %+v (err=%v)", afterDel, err)
	}

	if _, err := svc.SearchMemories(context.Background(), "bad:user", "", 5); !errors.Is(err, memory.ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID, got %v", err)
	}
	if err := svc.DeleteMemory(context.Background(), "bad:mem"); !errors.Is(err, memory.ErrInvalidMemoryID) {
		t.Fatalf("expected ErrInvalidMemoryID, got %v", err)
	}

	if _, err := svc.Ask(context.Background(), "alice", "", "I build Go services", 5); err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := svc.Close(closeCtx); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	memStore.mu.Lock()
	bgStored := len(memStore.records)
	memStore.mu.Unlock()
	if bgStored != 1 {
		t.Fatalf("expected Close() to drain background extraction and persist 1 record, got %d", bgStored)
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

	svc, err := New(ch, emb, store, gen, semCache, metrics, calc, nil, 5, 10, 0.75, 0.15, 10, MemoryOptions{})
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
	if store.upsertCalls != 1 {
		t.Fatalf("expected 1 store upsert, got %d", store.upsertCalls)
	}
	if semCache.invalidateCalls != 1 {
		t.Fatalf("expected 1 cache invalidate call on ingest, got %d", semCache.invalidateCalls)
	}
}
