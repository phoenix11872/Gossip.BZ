package app

import (
	"context"
	"errors"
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
	"Gossipz.BZ/internal/memory"
	"Gossipz.BZ/internal/session"
	"Gossipz.BZ/internal/vectorstore"
	"Gossipz.BZ/router"

	"github.com/redis/go-redis/v9"
	"google.golang.org/genai"
)

type App struct {
	Server       *http.Server
	rdb          *redis.Client
	memoryClient memory.Store
	svc          *ingest_service.Service
}

func New(ctx context.Context, cfg config.Config) (*App, error) {
	rdb, err := connectRedis(ctx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		return nil, err
	}

	var memClient memory.Store
	var svc *ingest_service.Service

	ok := false
	defer func() {
		if !ok {
			if svc != nil {
				drainCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = svc.Close(drainCtx)
				cancel()
			}
			if memClient != nil {
				_ = memClient.Close()
			}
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

	var memOpts ingest_service.MemoryOptions
	if cfg.MemoryEnabled {
		client, err := memory.NewAgentMemoryClient(cfg.MemoryServerURL, cfg.MemoryNamespace, cfg.MemoryHTTPTimeout)
		if err != nil {
			return nil, fmt.Errorf("create memory client: %w", err)
		}
		memClient = client

		extractor, err := memory.NewLLMExtractor(generator)
		if err != nil {
			return nil, fmt.Errorf("create memory extractor: %w", err)
		}

		healthCtx, cancelHealth := context.WithTimeout(ctx, 3*time.Second)
		if err := client.Health(healthCtx); err != nil {
			log.Printf("warning: agent memory server at %s not reachable yet (will degrade gracefully): %v", cfg.MemoryServerURL, err)
		} else {
			log.Printf("connected to agent memory server at %s", cfg.MemoryServerURL)
		}
		cancelHealth()

		memOpts = ingest_service.MemoryOptions{
			Store:             memClient,
			Extractor:         extractor,
			SearchLimit:       cfg.MemorySearchLimit,
			DistanceThreshold: cfg.MemoryDistanceThreshold,
			ExtractTimeout:    cfg.MemoryExtractTimeout,
		}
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

	svc, err = ingest_service.New(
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
		memOpts,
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
	return &App{
		Server:       srv,
		rdb:          rdb,
		memoryClient: memClient,
		svc:          svc,
	}, nil
}

func (a *App) Close() error {
	var errs []error
	if a.svc != nil {
		drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := a.svc.Close(drainCtx); err != nil {
			errs = append(errs, fmt.Errorf("drain service background tasks: %w", err))
		}
		cancel()
	}
	if a.memoryClient != nil {
		if err := a.memoryClient.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close memory client: %w", err))
		}
	}
	if a.rdb != nil {
		if err := a.rdb.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close redis client: %w", err))
		}
	}
	return errors.Join(errs...)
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
