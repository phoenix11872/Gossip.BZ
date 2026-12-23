package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"Gossipz.BZ/handlers"
	chunking "Gossipz.BZ/internal/Chunking"
	ingest_service "Gossipz.BZ/internal/Service"
	"Gossipz.BZ/internal/auth"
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
	authStore    auth.Store
	memoryClient memory.Store
	svc          *ingest_service.Service
}

func New(ctx context.Context, cfg config.Config) (*App, error) {
	rdb, err := connectRedis(ctx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		return nil, err
	}

	var authStore auth.Store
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
			if authStore != nil {
				_ = authStore.Close()
			}
			_ = rdb.Close()
		}
	}()

	pgStore, err := auth.NewPostgresStore(ctx, cfg.PostgresDSN)
	if err != nil {
		return nil, err
	}
	authStore = pgStore

	schemaCtx, cancelSchema := context.WithTimeout(ctx, 10*time.Second)
	defer cancelSchema()
	if err := authStore.EnsureSchema(schemaCtx); err != nil {
		return nil, err
	}

	authSvc, err := auth.NewService(authStore, cfg.AuthSessionTTL)
	if err != nil {
		return nil, fmt.Errorf("create auth service: %w", err)
	}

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

	indexCtx, cancelIndex := context.WithTimeout(ctx, 10*time.Second)
	defer cancelIndex()
	if err := store.EnsureIndex(indexCtx); err != nil {
		return nil, fmt.Errorf("ensure vector index: %w", err)
	}

	var semanticCache cache.SemanticCache
	if sc, err := cache.NewRedisSemanticCache(rdb, cfg.EmbeddingDim, cfg.CacheTTL); err != nil {
		log.Printf("warning: semantic cache init failed (continuing without cache): %v", err)
	} else if err := sc.EnsureIndex(indexCtx); err != nil {
		log.Printf("warning: semantic cache index setup failed (continuing without cache): %v", err)
	} else {
		semanticCache = sc
	}

	var metricsStore cache.MetricsStore
	if ms, err := cache.NewRedisMetricsStore(rdb, cfg.CacheSimilarityThreshold); err != nil {
		log.Printf("warning: metrics store init failed (continuing without metrics): %v", err)
	} else {
		metricsStore = ms
	}

	var sessionStore session.Store
	if ss, err := session.NewRedisSessionStore(rdb, cfg.SessionTTL, cfg.SessionMaxMessages); err != nil {
		log.Printf("warning: session store init failed (continuing statelessly): %v", err)
	} else {
		sessionStore = ss
	}

	var memOpts ingest_service.MemoryOptions
	if cfg.MemoryEnabled {
		client, err := memory.NewAgentMemoryClient(cfg.MemoryServerURL, cfg.MemoryNamespace, cfg.MemoryHTTPTimeout)
		if err != nil {
			log.Printf("warning: memory client init failed (continuing without long-term memory): %v", err)
		} else {
			memClient = client
			extractor, extErr := memory.NewLLMExtractor(generator)
			if extErr != nil {
				log.Printf("warning: memory extractor init failed (continuing without auto extraction): %v", extErr)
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
		cfg.DefaultTopK,
		cfg.MaxTopK,
		cfg.MaxDistance,
		cfg.CacheSimilarityThreshold,
		ingest_service.SessionOptions{
			Store:                 sessionStore,
			HistoryLimit:          cfg.SessionHistoryLimit,
			SummaryTokenThreshold: cfg.SessionSummaryTokenThreshold,
			RecentMessages:        cfg.SessionRecentMessages,
			SummaryTimeout:        cfg.SessionSummaryTimeout,
		},
		memOpts,
		ingest_service.HybridOptions{
			MemorySectionBoost:   cfg.MemorySectionBoost,
			FilterExtractTimeout: cfg.FilterExtractTimeout,
		},
		ingest_service.ResilienceOptions{
			NonCriticalTimeout:      cfg.NonCriticalTimeout,
			RewriteTimeout:          cfg.RewriteTimeout,
			MemoryRecallTimeout:     cfg.MemoryRecallTimeout,
			BreakerFailureThreshold: cfg.BreakerFailureThreshold,
			BreakerCooldown:         cfg.BreakerCooldown,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("create service: %w", err)
	}

	handler, err := router.ServerRoutes(svc, authSvc, router.Options{
		ClientURL: cfg.ClientURL,
		Cookie: handlers.CookieConfig{
			Name:   cfg.AuthCookieName,
			Secure: cfg.AuthCookieSecure,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("build routes: %w", err)
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      3 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}

	ok = true
	return &App{
		Server:       srv,
		rdb:          rdb,
		authStore:    authStore,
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
	if a.authStore != nil {
		if err := a.authStore.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close auth store: %w", err))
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
