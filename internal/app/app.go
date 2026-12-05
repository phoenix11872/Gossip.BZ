package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	chunking "Gossipz.BZ/internal/Chunking"
	ingest_service "Gossipz.BZ/internal/Service"
	"Gossipz.BZ/internal/cache"
	"Gossipz.BZ/internal/config"
	internalEmbeddings "Gossipz.BZ/internal/embeddings"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/session"
	"Gossipz.BZ/internal/vectorstore"
	"Gossipz.BZ/router"

	"github.com/redis/go-redis/v9"
	"google.golang.org/genai"
)

type App struct {
	Server *http.Server
	rdb    *redis.Client
}

func New(ctx context.Context, cfg config.Config) (*App, error) {
	rdb, err := connectRedis(ctx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		return nil, err
	}

	// Ensure Redis is closed if any later init step fails.
	ok := false
	defer func() {
		if !ok {
			_ = rdb.Close()
		}
	}()

	genaiClient, err := newGenAIClient(ctx, cfg)
	if err != nil {
		return nil, err
	}

	embedder, err := newEmbedder(genaiClient, cfg)
	if err != nil {
		return nil, err
	}

	generator, err := llm.NewGeminiGenerator(genaiClient, cfg.LLMModel, cfg.LLMTemperature)
	if err != nil {
		return nil, fmt.Errorf("create llm generator: %w", err)
	}

	store, err := vectorstore.NewRedisStore(rdb, cfg.EmbeddingDim)
	if err != nil {
		return nil, fmt.Errorf("create vector store: %w", err)
	}

	semanticCache, err := cache.NewRedisSemanticCache(rdb, cfg.EmbeddingDim, cfg.CacheTTL)
	if err != nil {
		return nil, fmt.Errorf("create semantic cache: %w", err)
	}

	metricsStore, err := cache.NewRedisMetricsStore(rdb, cfg.CacheSimilarityThreshold)
	if err != nil {
		return nil, fmt.Errorf("create cache metrics store: %w", err)
	}

	sessionStore, err := session.NewRedisSessionStore(rdb, cfg.SessionTTL, cfg.SessionMaxMessages)
	if err != nil {
		return nil, fmt.Errorf("create session store: %w", err)
	}

	indexCtx, cancelIndex := context.WithTimeout(ctx, 10*time.Second)
	defer cancelIndex()
	if err := store.EnsureIndex(indexCtx); err != nil {
		return nil, fmt.Errorf("ensure vector index: %w", err)
	}
	if err := semanticCache.EnsureIndex(indexCtx); err != nil {
		return nil, fmt.Errorf("ensure semantic cache index: %w", err)
	}

	costCalc := cache.NewCostCalculator(cfg.LLMInputCostPer1M, cfg.LLMOutputCostPer1M, cfg.FallbackLLMCostUSD)

	svc, err := ingest_service.New(
		chunking.NewMarkDownSplitter(cfg.ChunkSize, cfg.ChunkOverlap),
		embedder,
		store,
		generator,
		semanticCache,
		metricsStore,
		costCalc,
		sessionStore,
		cfg.DefaultTopK,
		cfg.MaxTopK,
		cfg.MaxDistance,
		cfg.CacheSimilarityThreshold,
		cfg.SessionHistoryLimit,
	)
	if err != nil {
		return nil, fmt.Errorf("create service: %w", err)
	}
	
	handler, err := router.ServerRoutes(svc)
	if err != nil {
		return nil, fmt.Errorf("build routes: %w", err)
	}
	

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      3 * time.Minute, // must exceed the handler's 2m ingest budget
		IdleTimeout:       60 * time.Second,
	}

	ok = true
	return &App{Server: srv, rdb: rdb}, nil
}

func (a *App) Close() error {
	if a.rdb != nil {
		return a.rdb.Close()
	}
	return nil
}
func newGenAIClient(ctx context.Context, cfg config.Config) (*genai.Client, error) {
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  cfg.GeminiAPIKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return nil, fmt.Errorf("create gemini client: %w", err)
	}
	return client, nil
}

func newEmbedder(client *genai.Client, cfg config.Config) (*internalEmbeddings.GeminiEmbedder, error) {
	dim := int32(cfg.EmbeddingDim)
	embedder, err := internalEmbeddings.NewGeminiEmbedder(
		client, cfg.EmbeddingModel, cfg.EmbedBatchSize, &dim, cfg.EmbedConcurrency,
	)
	if err != nil {
		return nil, fmt.Errorf("create embedder: %w", err)
	}
	return embedder, nil
}
func connectRedis(ctx context.Context, addr, password string) (*redis.Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       0,
	})

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := rdb.Ping(pingCtx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("connect to redis at %s: %w", addr, err)
	}
	log.Printf("connected to redis at %s", addr)
	return rdb, nil
}

