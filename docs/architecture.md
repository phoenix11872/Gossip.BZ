# Gossip.BZ Architecture and Data Flow

This document explains how requests, embeddings, semantic caching, document ingestion, and persistent metrics flow through the codebase.

## End-to-End Request Flow

```mermaid
flowchart TD
    subgraph askFlow [POST /api/v1/ask - Semantic Cache and RAG]
        ClientAsk["POST /api/v1/ask"] --> AskHandler["handlers.AppHandler.AskQuestion\nhandlers/askquestion.go"]
        AskHandler --> SvcAsk["ingest_service.Service.Ask\ninternal/Service/ask.go"]
        SvcAsk --> EmbedQ["GeminiEmbedder.EmbedQuery\ninternal/embeddings/Utility.go"]
        EmbedQ --> CacheLookup["RedisSemanticCache.Lookup\ninternal/cache/redis_cache.go"]
        CacheLookup --> ReadVersion["GET cache_meta:corpus_version"]
        ReadVersion --> CacheKNN["FT.SEARCH idx:semantic_cache\n(@corpus_version:{v})=>[KNN 1 @embedding $vec AS distance]"]
        CacheKNN --> ThresholdCheck{"Match found and\ndistance <= 0.15?"}

        ThresholdCheck -->|"Yes (Cache Hit)"| RecHit["RedisMetricsStore.RecordHit\nRedis pipeline INCR / INCRBY"]
        RecHit --> ReturnHit["Return AskResult\ncached=true, sources, cacheDistance, latencyMs"]

        ThresholdCheck -->|"No (Cache Miss)"| ChunkSearch["RedisStore.Search\nFT.SEARCH idx:chunks KNN k"]
        ChunkSearch --> FilterHits["filterHits\ninternal/Service/ask.go"]
        FilterHits --> HasRelevant{"Relevant chunks > 0?"}
        HasRelevant -->|"No"| ReturnEmpty["Return fallback answer\n(not cached)"]
        HasRelevant -->|"Yes"| BuildPrompt["llm.BuildRAGUserPrompt\ninternal/llm/prompt.go"]
        BuildPrompt --> GenLLM["GeminiGenerator.Generate\ninternal/llm/gemini.go"]
        GenLLM --> CalcCost["CostCalculator.CalculateMicros\ninternal/cache/cost.go"]
        CalcCost --> CachePut["RedisSemanticCache.Put\nPipeline: HSET cache:uuid + EXPIRE TTL"]
        CachePut --> RecMiss["RedisMetricsStore.RecordMiss\nRedis pipeline INCR / INCRBY"]
        RecMiss --> ReturnMiss["Return AskResult\ncached=false, sources, latencyMs"]
    end

    subgraph ingestFlow [POST /api/v1/documents - Ingestion and O(1) Invalidation]
        ClientIngest["POST /api/v1/documents"] --> IngestHandler["handlers.AppHandler.UploadDocument\nhandlers/fileIngestion.go"]
        IngestHandler --> SvcIngestReader["Service.IngestReader -> Service.Ingest\ninternal/Service/ingest.go"]
        SvcIngestReader --> Split["MarkDownSplitter.Chunk\ninternal/Chunking/chunking.go"]
        Split --> EmbedDocs["GeminiEmbedder.EmbedDocuments\ninternal/embeddings/Utility.go"]
        EmbedDocs --> UpsertChunks["RedisStore.Upsert\nHSET chunk:docUid:index"]
        UpsertChunks --> InvalidateCache["RedisSemanticCache.Invalidate\nINCR cache_meta:corpus_version"]
        InvalidateCache --> ReturnIngest["Return 201 Created IngestResult"]
    end

    subgraph metricsFlow [GET /metrics - Persistent Cache Telemetry]
        ClientMetrics["GET /metrics"] --> MetricsHandler["handlers.AppHandler.GetMetrics\nhandlers/metrics.go"]
        MetricsHandler --> SvcMetrics["Service.Metrics\ninternal/Service/service.go"]
        SvcMetrics --> MetricsSnap["RedisMetricsStore.Snapshot\nMGET metrics:cache:*"]
        MetricsSnap --> DeriveStats["BuildMetricsSnapshot\ninternal/cache/redis_metrics.go"]
        DeriveStats --> ReturnMetrics["Return 200 OK JSON MetricsSnapshot"]
    end
```

## Startup and Wiring Flow

```mermaid
flowchart LR
    Main["main.run\nmain.go"] --> LoadCfg["config.Load\ninternal/config/config.go"]
    LoadCfg --> AppNew["app.New\ninternal/app/app.go"]
    AppNew --> RedisPool["connectRedis\nSingle shared *redis.Client"]
    AppNew --> GenAIClient["newGenAIClient\nSingle shared *genai.Client"]
    RedisPool --> ChunkStore["vectorstore.NewRedisStore\nEnsureIndex(idx:chunks)"]
    RedisPool --> SemCache["cache.NewRedisSemanticCache\nEnsureIndex(idx:semantic_cache)"]
    RedisPool --> MetricsStore["cache.NewRedisMetricsStore"]
    GenAIClient --> Embedder["embeddings.NewGeminiEmbedder"]
    GenAIClient --> Generator["llm.NewGeminiGenerator"]
    ChunkStore --> SvcNew["ingest_service.New\ninternal/Service/service.go"]
    SemCache --> SvcNew
    MetricsStore --> SvcNew
    Embedder --> SvcNew
    Generator --> SvcNew
    SvcNew --> Router["router.ServerRoutes\nrouter/router.go"]
    Router --> HTTPServer["http.Server ListenAndServe\nApp.Close() closes Redis pool"]
```

## Function-by-Function Breakdown

### 1. Ask Question (`POST /api/v1/ask`)
1. `handlers.AppHandler.AskQuestion` (`handlers/askquestion.go`): caps request body at 64 KB, decodes JSON, validates `question`, creates a 30s request context (`defer cancel()`), and calls `h.ingest.Ask`.
2. `ingest_service.Service.Ask` (`internal/Service/ask.go`):
   - Clamps `topK` to `[defaultTopK, maxTopK]` and starts the latency timer.
   - Calls `s.embedder.EmbedQuery(ctx, question)` once (`internal/embeddings/Utility.go`). The resulting 768-dim float32 vector is reused across cache lookup, chunk vector search, and cache insertion.
   - Calls `s.cache.Lookup(ctx, queryVec, s.cacheThreshold)` (`internal/cache/redis_cache.go`), which encodes the vector using `redisutil.Float32ToBlob` (`internal/redisutil/redisutil.go`) and runs a hybrid KNN search scoped to the current `corpus_version`.
   - **On cache hit (`distance <= 0.15`)**: skips both `idx:chunks` and Gemini LLM, records hit latency/saved tokens/saved microdollars via `s.metrics.RecordHit`, and returns `AskResult` with `cached: true`.
   - **On cache miss**: queries `s.store.Search(ctx, queryVec, k)` (`internal/vectorstore/redis.go`), filters by `maxDistance`, and if relevant chunks exist, builds the RAG prompt via `llm.BuildRAGUserPrompt` (`internal/llm/prompt.go`) and calls `s.generator.Generate` (`internal/llm/gemini.go`).
   - Extracts `PromptTokens` and `CompletionTokens` from Gemini `UsageMetadata`, converts them to integer microdollars via `s.costCalc.CalculateMicros` (`internal/cache/cost.go`), writes the cache entry + TTL via `s.cache.Put`, records miss latency/LLM spend via `s.metrics.RecordMiss`, and returns `AskResult` with `cached: false`.
   - **Fallback hygiene**: if no chunks pass `maxDistance`, returns a fallback message without writing to the semantic cache.
   - **Graceful degradation**: Redis cache or metrics failures are logged and never fail the user's question.

### 2. Document Upload and Cache Invalidation (`POST /api/v1/documents`)
1. `handlers.AppHandler.UploadDocument` (`handlers/fileIngestion.go`): enforces a 20 MB upload limit, cleans up multipart temp files (`defer r.MultipartForm.RemoveAll()`), closes the uploaded file (`defer file.Close()`), and calls `h.ingest.IngestReader`.
2. `ingest_service.Service.Ingest` (`internal/Service/ingest.go`): splits markdown via `s.chunker.Chunk`, embeds chunks concurrently via `s.embedder.EmbedDocuments`, pipelines `HSET` writes into `idx:chunks` via `s.store.Upsert`, and calls `s.cache.Invalidate(ctx)`.
3. `RedisSemanticCache.Invalidate` (`internal/cache/redis_cache.go`): executes `INCR cache_meta:corpus_version`. This logically invalidates all cached answers created against earlier document sets in O(1) without blocking Redis with `KEYS`/`SCAN`; old entries expire automatically via TTL.

### 3. Persistent Metrics (`GET /metrics`)
1. `handlers.AppHandler.GetMetrics` (`handlers/metrics.go`): creates a 5s timeout context (`defer cancel()`) and calls `h.ingest.Metrics`.
2. `RedisMetricsStore.Snapshot` (`internal/cache/redis_metrics.go`): executes a single `MGET` across all 8 Redis counter keys and calls `BuildMetricsSnapshot` to derive:
   - `hitRate` = `hits / (hits + misses)`
   - `avgCachedLatencyMs` = `(hit_latency_us / hits) / 1000`
   - `avgUncachedLatencyMs` = `(miss_latency_us / misses) / 1000`
   - `latencySpeedupFactor` = `avgUncachedLatencyMs / avgCachedLatencyMs`
   - `estimatedCostSavingsUsd` = `saved_cost_micros / 1_000_000`
   - `totalLlmCostUsd` = `total_llm_cost_micros / 1_000_000`

## Redis Data Model

- **Chunk Vector Index (`idx:chunks`, prefix `chunk:`)**:
  - Fields: `document_uid` (TAG), `file_name` (TAG), `chunk_index` (NUMERIC), `text` (TEXT), `embeddings` (HNSW FLOAT32 COSINE, dim 768).
- **Semantic Cache Index (`idx:semantic_cache`, prefix `cache:`)**:
  - Fields: `question` (TEXT), `answer` (TEXT), `sources` (TEXT NOINDEX, JSON), `corpus_version` (TAG), `embedding` (HNSW FLOAT32 COSINE, dim 768), `prompt_tokens` (NUMERIC), `completion_tokens` (NUMERIC), `llm_cost_micros` (NUMERIC), `created_at` (NUMERIC).
  - Key expiration: every `cache:<uuid>` hash receives `EXPIRE` (`CACHE_TTL`, default `24h`) in the same pipeline as `HSET`.
- **Corpus Version Counter**:
  - `cache_meta:corpus_version` (non-overlapping prefix outside `cache:`, incremented via `INCR` on ingest).
- **Persistent Telemetry Counters (`INCR` / `INCRBY`)**:
  - `metrics:cache:hits`
  - `metrics:cache:misses`
  - `metrics:cache:hit_latency_us`
  - `metrics:cache:miss_latency_us`
  - `metrics:cache:saved_cost_micros`
  - `metrics:cache:saved_prompt_tokens`
  - `metrics:cache:saved_completion_tokens`
  - `metrics:cache:total_llm_cost_micros`
