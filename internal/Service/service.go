package ingest_service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	chunking "Gossipz.BZ/internal/Chunking"
	"Gossipz.BZ/internal/cache"
	internalEmbeddings "Gossipz.BZ/internal/embeddings"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/memory"
	"Gossipz.BZ/internal/resilience"
	"Gossipz.BZ/internal/session"
	"Gossipz.BZ/internal/vectorstore"

	"github.com/google/uuid"
)

const (
	defaultCacheThreshold          float32       = 0.15
	defaultSessionHistoryLimit     int           = 10
	defaultSummaryTokenThreshold   int           = 1500
	defaultSessionRecentMessages   int           = 6
	defaultSessionSummaryTimeout   time.Duration = 8 * time.Second
	defaultMemorySearchLimit       int           = 5
	maxMemorySearchLimit           int           = 50
	defaultMemoryExtractTimeout    time.Duration = 15 * time.Second
	defaultMaxConcurrentExtracts   int           = 8
	defaultMemorySectionBoost      float32       = 0.08
	defaultFilterExtractTimeout    time.Duration = 3 * time.Second
	defaultNonCriticalTimeout      time.Duration = 2 * time.Second
	defaultRewriteTimeout          time.Duration = 5 * time.Second
	defaultMemoryRecallTimeout     time.Duration = 2 * time.Second
	defaultBreakerFailureThreshold int           = 3
	defaultBreakerCooldown         time.Duration = 30 * time.Second
)

type SessionOptions struct {
	Store                 session.Store
	HistoryLimit          int
	SummaryTokenThreshold int
	RecentMessages        int
	SummaryTimeout        time.Duration
}

type MemoryOptions struct {
	Store                 memory.Store
	Extractor             memory.Extractor
	SearchLimit           int
	DistanceThreshold     float32
	ExtractTimeout        time.Duration
	MaxConcurrentExtracts int
}

type HybridOptions struct {
	MemorySectionBoost   float32
	FilterExtractTimeout time.Duration
}

type ResilienceOptions struct {
	NonCriticalTimeout      time.Duration
	RewriteTimeout          time.Duration
	MemoryRecallTimeout     time.Duration
	BreakerFailureThreshold int
	BreakerCooldown         time.Duration
}

type Service struct {
	chunker                      chunking.Chunker
	embedder                     internalEmbeddings.Embedder
	store                        vectorstore.VectorStore
	generator                    llm.Generator
	cache                        cache.SemanticCache
	metrics                      cache.MetricsStore
	costCalc                     cache.CostCalculator
	sessions                     session.Store
	memories                     memory.Store
	memoryExtractor              memory.Extractor
	defaultTopK                  int
	maxTopK                      int
	maxDistance                  float32
	cacheThreshold               float32
	sessionHistoryLimit          int
	sessionSummaryTokenThreshold int
	sessionRecentMessages        int
	sessionSummaryTimeout        time.Duration
	memorySearchLimit            int
	memoryDistanceThreshold      float32
	memoryExtractTimeout         time.Duration
	memorySectionBoost           float32
	filterExtractTimeout         time.Duration
	nonCriticalTimeout           time.Duration
	rewriteTimeout               time.Duration
	memoryRecallTimeout          time.Duration

	cacheBreaker   *resilience.Breaker
	memoryBreaker  *resilience.Breaker
	sessionBreaker *resilience.Breaker
	metricsBreaker *resilience.Breaker

	bgMu       sync.RWMutex
	closed     bool
	bgCtx      context.Context
	bgCancel   context.CancelFunc
	extractSem chan struct{}
	extractWG  sync.WaitGroup
}

func New(
	chunker chunking.Chunker,
	embedder internalEmbeddings.Embedder,
	store vectorstore.VectorStore,
	generator llm.Generator,
	semanticCache cache.SemanticCache,
	metrics cache.MetricsStore,
	costCalc cache.CostCalculator,
	defaultTopK int,
	maxTopK int,
	maxDistance float32,
	cacheThreshold float32,
	sessionOpts SessionOptions,
	memOpts MemoryOptions,
	hybridOpts HybridOptions,
	resOpts ResilienceOptions,
) (*Service, error) {
	if chunker == nil {
		return nil, fmt.Errorf("chunker is required")
	}
	if embedder == nil {
		return nil, fmt.Errorf("embedder is required")
	}
	if store == nil {
		return nil, fmt.Errorf("store is required")
	}
	if generator == nil {
		return nil, fmt.Errorf("llm generator is required")
	}
	if defaultTopK <= 0 {
		defaultTopK = 5
	}
	if maxTopK < defaultTopK {
		maxTopK = defaultTopK
	}
	if cacheThreshold <= 0 {
		cacheThreshold = defaultCacheThreshold
	}
	if sessionOpts.HistoryLimit <= 0 {
		sessionOpts.HistoryLimit = defaultSessionHistoryLimit
	}
	if sessionOpts.SummaryTokenThreshold <= 0 {
		sessionOpts.SummaryTokenThreshold = defaultSummaryTokenThreshold
	}
	if sessionOpts.RecentMessages <= 0 {
		sessionOpts.RecentMessages = defaultSessionRecentMessages
	}
	if sessionOpts.SummaryTimeout <= 0 {
		sessionOpts.SummaryTimeout = defaultSessionSummaryTimeout
	}
	memLimit := memOpts.SearchLimit
	if memLimit <= 0 {
		memLimit = defaultMemorySearchLimit
	}
	extractTimeout := memOpts.ExtractTimeout
	if extractTimeout <= 0 {
		extractTimeout = defaultMemoryExtractTimeout
	}
	maxExtracts := memOpts.MaxConcurrentExtracts
	if maxExtracts <= 0 {
		maxExtracts = defaultMaxConcurrentExtracts
	}
	if hybridOpts.MemorySectionBoost <= 0 {
		hybridOpts.MemorySectionBoost = defaultMemorySectionBoost
	}
	if hybridOpts.FilterExtractTimeout <= 0 {
		hybridOpts.FilterExtractTimeout = defaultFilterExtractTimeout
	}
	if resOpts.NonCriticalTimeout <= 0 {
		resOpts.NonCriticalTimeout = defaultNonCriticalTimeout
	}
	if resOpts.RewriteTimeout <= 0 {
		resOpts.RewriteTimeout = defaultRewriteTimeout
	}
	if resOpts.MemoryRecallTimeout <= 0 {
		resOpts.MemoryRecallTimeout = defaultMemoryRecallTimeout
	}
	if resOpts.BreakerFailureThreshold <= 0 {
		resOpts.BreakerFailureThreshold = defaultBreakerFailureThreshold
	}
	if resOpts.BreakerCooldown <= 0 {
		resOpts.BreakerCooldown = defaultBreakerCooldown
	}

	bgCtx, bgCancel := context.WithCancel(context.Background())

	return &Service{
		chunker:                      chunker,
		embedder:                     embedder,
		store:                        store,
		generator:                    generator,
		cache:                        semanticCache,
		metrics:                      metrics,
		costCalc:                     costCalc,
		sessions:                     sessionOpts.Store,
		memories:                     memOpts.Store,
		memoryExtractor:              memOpts.Extractor,
		defaultTopK:                  defaultTopK,
		maxTopK:                      maxTopK,
		maxDistance:                  maxDistance,
		cacheThreshold:               cacheThreshold,
		sessionHistoryLimit:          sessionOpts.HistoryLimit,
		sessionSummaryTokenThreshold: sessionOpts.SummaryTokenThreshold,
		sessionRecentMessages:        sessionOpts.RecentMessages,
		sessionSummaryTimeout:        sessionOpts.SummaryTimeout,
		memorySearchLimit:            memLimit,
		memoryDistanceThreshold:      memOpts.DistanceThreshold,
		memoryExtractTimeout:         extractTimeout,
		memorySectionBoost:           hybridOpts.MemorySectionBoost,
		filterExtractTimeout:         hybridOpts.FilterExtractTimeout,
		nonCriticalTimeout:           resOpts.NonCriticalTimeout,
		rewriteTimeout:               resOpts.RewriteTimeout,
		memoryRecallTimeout:          resOpts.MemoryRecallTimeout,
		cacheBreaker:                 resilience.NewBreaker("semantic_cache", resOpts.BreakerFailureThreshold, resOpts.BreakerCooldown),
		memoryBreaker:                resilience.NewBreaker("long_term_memory", resOpts.BreakerFailureThreshold, resOpts.BreakerCooldown),
		sessionBreaker:               resilience.NewBreaker("session_store", resOpts.BreakerFailureThreshold, resOpts.BreakerCooldown),
		metricsBreaker:               resilience.NewBreaker("metrics_store", resOpts.BreakerFailureThreshold, resOpts.BreakerCooldown),
		bgCtx:                        bgCtx,
		bgCancel:                     bgCancel,
		extractSem:                   make(chan struct{}, maxExtracts),
	}, nil
}

func (s *Service) WaitForBackgroundTasks() {
	s.extractWG.Wait()
}

func (s *Service) Close(ctx context.Context) error {
	s.bgMu.Lock()
	if s.closed {
		s.bgMu.Unlock()
		return nil
	}
	s.closed = true
	s.bgMu.Unlock()

	done := make(chan struct{})
	go func() {
		s.extractWG.Wait()
		close(done)
	}()

	select {
	case <-done:
		s.bgCancel()
		return nil
	case <-ctx.Done():
		s.bgCancel()
		<-done
		return ctx.Err()
	}
}

func (s *Service) Metrics(ctx context.Context) (cache.MetricsSnapshot, error) {
	if s.metrics == nil {
		return cache.MetricsSnapshot{SimilarityThreshold: s.cacheThreshold}, nil
	}
	return s.metrics.Snapshot(ctx)
}

func (s *Service) GetSessionHistory(ctx context.Context, sessionID string) ([]session.Message, error) {
	state, err := s.GetSessionState(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return state.Messages, nil
}

func (s *Service) GetSessionState(ctx context.Context, sessionID string) (session.SessionState, error) {
	sessionID = strings.TrimSpace(sessionID)
	if err := session.ValidateSessionID(sessionID); err != nil {
		return session.SessionState{}, err
	}
	if s.sessions == nil {
		return session.SessionState{Messages: []session.Message{}}, nil
	}
	return s.sessions.GetState(ctx, sessionID, 0)
}

func (s *Service) ClearSession(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if err := session.ValidateSessionID(sessionID); err != nil {
		return err
	}
	if s.sessions == nil {
		return nil
	}
	return s.sessions.Delete(ctx, sessionID)
}

func (s *Service) SearchMemories(ctx context.Context, userID, query string, limit int) ([]memory.Record, error) {
	userID = strings.TrimSpace(userID)
	if err := memory.ValidateUserID(userID); err != nil {
		return nil, err
	}
	if s.memories == nil {
		return []memory.Record{}, nil
	}
	if limit <= 0 {
		limit = s.memorySearchLimit
	}
	if limit > maxMemorySearchLimit {
		limit = maxMemorySearchLimit
	}

	params := memory.SearchParams{
		Query:  strings.TrimSpace(query),
		UserID: userID,
		Limit:  limit,
	}
	if params.Query != "" && s.memoryDistanceThreshold > 0 {
		t := s.memoryDistanceThreshold
		params.DistanceThreshold = &t
	}

	records, err := s.memories.Search(ctx, params)
	if err != nil {
		return nil, err
	}
	if records == nil {
		return []memory.Record{}, nil
	}
	return records, nil
}

func (s *Service) AddMemory(ctx context.Context, userID, text, memoryType string, topics, entities []string) (memory.Record, error) {
	userID = strings.TrimSpace(userID)
	if err := memory.ValidateUserID(userID); err != nil {
		return memory.Record{}, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return memory.Record{}, fmt.Errorf("memory text is required")
	}
	if s.memories == nil {
		return memory.Record{}, fmt.Errorf("long-term memory store is not enabled")
	}

	rec := memory.Record{
		ID:         uuid.NewString(),
		Text:       text,
		UserID:     userID,
		MemoryType: memory.NormalizeMemoryType(memoryType),
		Topics:     memory.SanitizeTags(topics),
		Entities:   memory.SanitizeTags(entities),
	}
	if err := s.memories.Store(ctx, []memory.Record{rec}); err != nil {
		return memory.Record{}, err
	}
	return rec, nil
}

func (s *Service) DeleteMemory(ctx context.Context, memoryID string) error {
	memoryID = strings.TrimSpace(memoryID)
	if err := memory.ValidateMemoryID(memoryID); err != nil {
		return err
	}
	if s.memories == nil {
		return nil
	}
	return s.memories.Delete(ctx, []string{memoryID})
}

func withSubTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, d)
}

type degradedTracker struct {
	seen  map[string]struct{}
	items []string
}

func newDegradedTracker() *degradedTracker {
	return &degradedTracker{seen: make(map[string]struct{})}
}

func (d *degradedTracker) add(component string) {
	if d == nil || component == "" {
		return
	}
	if _, ok := d.seen[component]; ok {
		return
	}
	d.seen[component] = struct{}{}
	d.items = append(d.items, component)
}

func (d *degradedTracker) list() []string {
	if d == nil || len(d.items) == 0 {
		return nil
	}
	out := make([]string, len(d.items))
	copy(out, d.items)
	return out
}
