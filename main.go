package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	chunking "Gossipz.BZ/internal/Chunking"
	ingest_service "Gossipz.BZ/internal/Service"
	internalEmbeddings "Gossipz.BZ/internal/embeddings"
	"Gossipz.BZ/internal/vectorstore"
	"Gossipz.BZ/router"

	"github.com/redis/go-redis/v9"
	"google.golang.org/genai"
)

const (
	chunkSize        = 1000
	chunkOverlap     = 200
	embeddingModel   = "gemini-embedding-001"
	embeddingDim     = 768 // must match the dim the Redis index is created with
	embedBatchSize   = 100
	embedConcurrency = 4
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	redisAddr := env("REDIS_ADDR", "localhost:6379")
	rdb := redis.NewClient(&redis.Options{
		Addr:     redisAddr,
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       0,
	})
	defer rdb.Close()

	pingCtx, cancelPing := context.WithTimeout(ctx, 5*time.Second)
	err := rdb.Ping(pingCtx).Err()
	cancelPing()
	if err != nil {
		return fmt.Errorf("connect to redis at %s: %w", redisAddr, err)
	}
	log.Printf("connected to redis at %s", redisAddr)

	geminiClient, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:  os.Getenv("GEMINI_API_KEY"),
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return fmt.Errorf("create gemini client: %w", err)
	}

	outputDim := int32(embeddingDim)
	embedder, err := internalEmbeddings.NewGeminiEmbedder(
		geminiClient, embeddingModel, embedBatchSize, &outputDim, embedConcurrency)
	if err != nil {
		return fmt.Errorf("create embedder: %w", err)
	}

	store, err := vectorstore.NewRedisStore(rdb, embeddingDim)
	if err != nil {
		return fmt.Errorf("create vector store: %w", err)
	}

	indexCtx, cancelIndex := context.WithTimeout(ctx, 10*time.Second)
	err = store.EnsureIndex(indexCtx)
	cancelIndex()
	if err != nil {
		return fmt.Errorf("ensure vector index: %w", err)
	}

	svc, err := ingest_service.New(
		chunking.NewMarkDownSplitter(chunkSize, chunkOverlap),
		embedder,
		store,
	)
	if err != nil {
		return fmt.Errorf("create ingest service: %w", err)
	}

	handler, err := router.ServerRoutes(svc)
	if err != nil {
		return fmt.Errorf("build routes: %w", err)
	}

	srv := &http.Server{
		Addr:              ":" + env("PORT", "8080"),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      3 * time.Minute, // must exceed the handler's 2m ingest budget
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		log.Println("shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}