package ingest_service

import (
	"context"
	"fmt"
	"strings"

	chunking "Gossipz.BZ/internal/Chunking"
	"Gossipz.BZ/internal/cache"
	internalEmbeddings "Gossipz.BZ/internal/embeddings"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/session"
	"Gossipz.BZ/internal/vectorstore"
)

const (
	defaultCacheThreshold      float32 = 0.15
	defaultSessionHistoryLimit int     = 10
)

type Service struct {
	chunker             chunking.Chunker
	embedder            internalEmbeddings.Embedder
	store               vectorstore.VectorStore
	generator           llm.Generator
	cache               cache.SemanticCache
	metrics             cache.MetricsStore
	costCalc            cache.CostCalculator
	sessions            session.Store
	defaultTopK         int
	maxTopK             int
	maxDistance         float32
	cacheThreshold      float32
	sessionHistoryLimit int
}

func New(
	chunker chunking.Chunker,
	embedder internalEmbeddings.Embedder,
	store vectorstore.VectorStore,
	generator llm.Generator,
	semanticCache cache.SemanticCache,
	metrics cache.MetricsStore,
	costCalc cache.CostCalculator,
	sessions session.Store,
	defaultTopK int,
	maxTopK int,
	maxDistance float32,
	cacheThreshold float32,
	sessionHistoryLimit int,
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
	if sessionHistoryLimit <= 0 {
		sessionHistoryLimit = defaultSessionHistoryLimit
	}
	return &Service{
		chunker:             chunker,
		embedder:            embedder,
		store:               store,
		generator:           generator,
		cache:               semanticCache,
		metrics:             metrics,
		costCalc:            costCalc,
		sessions:            sessions,
		defaultTopK:         defaultTopK,
		maxTopK:             maxTopK,
		maxDistance:         maxDistance,
		cacheThreshold:      cacheThreshold,
		sessionHistoryLimit: sessionHistoryLimit,
	}, nil
}

func (s *Service) Metrics(ctx context.Context) (cache.MetricsSnapshot, error) {
	if s.metrics == nil {
		return cache.MetricsSnapshot{SimilarityThreshold: s.cacheThreshold}, nil
	}
	return s.metrics.Snapshot(ctx)
}

func (s *Service) GetSessionHistory(ctx context.Context, sessionID string) ([]session.Message, error) {
	sessionID = strings.TrimSpace(sessionID)
	if err := session.ValidateSessionID(sessionID); err != nil {
		return nil, err
	}
	if s.sessions == nil {
		return []session.Message{}, nil
	}
	return s.sessions.GetHistory(ctx, sessionID, 0)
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