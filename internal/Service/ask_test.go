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
	if systemPrompt == llm.RewriteSystemPrompt {
		m.rewriteCalls++
		if m.rewriteErr != nil {
			return llm.GenerateResult{}, m.rewriteErr
		}
		return m.rewriteResult, nil
	}
	return m.GenerateWithHistory(context.Background(), systemPrompt, nil, userPrompt)
}

func (m *mockGenerator) GenerateWithHistory(_ context.Context, systemPrompt string, history []llm.ChatMessage, userPrompt string) (llm.GenerateResult, error) {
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

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "sess-1", "Tell me about Gossip.BZ", 5)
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

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "", "What is in sample?", 5)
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

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res1, err := svc.Ask(context.Background(), "auth-chat", "What is the authentication flow?", 5)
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
	res2, err := svc.Ask(context.Background(), "auth-chat", "How do I refresh the token?", 5)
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

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "sess-err", "Follow-up question", 5)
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
	res2, err := svc.Ask(context.Background(), "sess-err", "Another question", 5)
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

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, sessions, 5, 10, 0.75, 0.15, 10)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "sess-empty", "Unrelated question", 5)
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

	svc, err := New(&mockChunker{}, emb, store, gen, semCache, metrics, calc, nil, 5, 10, 0.75, 0.15, 10)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Ask(context.Background(), "", "Question during cache outage", 5)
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

	svc, err := New(&mockChunker{}, &mockEmbedder{}, &mockStore{}, &mockGenerator{}, nil, nil, cache.CostCalculator{}, sessions, 5, 10, 0.75, 0.15, 10)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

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

	svc, err := New(ch, emb, store, gen, semCache, metrics, calc, nil, 5, 10, 0.75, 0.15, 10)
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
