# Gossip.BZ Architecture and Data Flow

This document explains how requests, session memory, contextual query rewriting, embeddings, semantic caching, document ingestion, and persistent metrics flow through the codebase.

## End-to-End Request Flow

```mermaid
flowchart TD
    subgraph askFlow [POST /api/v1/ask - Session Memory, Query Rewriting, Semantic Cache, and RAG]
        ClientAsk["POST /api/v1/ask"] --> AskHandler["handlers.AppHandler.AskQuestion\nhandlers/askquestion.go"]
        AskHandler --> SvcAsk["ingest_service.Service.Ask\ninternal/Service/ask.go"]
        SvcAsk --> LoadSession["RedisSessionStore.GetHistory\nLRANGE session:id:messages -limit -1"]
        LoadSession --> HasHistory{"Prior history\nexists?"}
        HasHistory -->|"No (Turn 1)"| EmbedQ["GeminiEmbedder.EmbedQuery\ninternal/embeddings/Utility.go"]
        HasHistory -->|"Yes (Follow-up)"| RewriteQ["GeminiGenerator.Generate\nRewriteSystemPrompt"]
        RewriteQ -->|"Fallback to raw on error"| EmbedQ

        EmbedQ --> CacheLookup["RedisSemanticCache.Lookup\ninternal/cache/redis_cache.go"]
        CacheLookup --> ReadVersion["GET cache_meta:corpus_version"]
        ReadVersion --> CacheKNN["FT.SEARCH idx:semantic_cache\n(@corpus_version:{v})=>[KNN 1 @embedding $vec AS distance]"]
        CacheKNN --> ThresholdCheck{"Match found and\ndistance <= 0.15?"}

        ThresholdCheck -->|"Yes (Cache Hit)"| RecHit["RedisMetricsStore.RecordHit\nRedis pipeline INCR / INCRBY"]
        RecHit --> AppendHit["RedisSessionStore.Append\nTxPipeline: RPUSH + LTRIM + EXPIRE 24h"]
        AppendHit --> ReturnHit["Return AskResult\nsessionId, rewrittenQuestion, cached=true"]

        ThresholdCheck -->|"No (Cache Miss)"| ChunkSearch["RedisStore.Search\nFT.SEARCH idx:chunks KNN k"]
        ChunkSearch --> FilterHits["filterHits\ninternal/Service/ask.go"]
        FilterHits --> HasRelevant{"Relevant chunks > 0?"}
        HasRelevant -->|"No"| ReturnEmpty["Return fallback answer\n(not cached or saved)"]
        HasRelevant -->|"Yes"| BuildPrompt["llm.BuildRAGUserPrompt\ninternal/llm/prompt.go"]
        BuildPrompt --> GenLLM["GeminiGenerator.GenerateWithHistory\ninternal/llm/gemini.go"]
        GenLLM --> CalcCost["CostCalculator.CalculateMicros\ninternal/cache/cost.go"]
        CalcCost --> CachePut["RedisSemanticCache.Put\nPipeline: HSET cache:uuid + EXPIRE TTL"]
        CachePut --> RecMiss["RedisMetricsStore.RecordMiss\nRedis pipeline INCR / INCRBY"]
        RecMiss --> AppendMiss["RedisSessionStore.Append\nTxPipeline: RPUSH + LTRIM + EXPIRE 24h"]
        AppendMiss --> ReturnMiss["Return AskResult\nsessionId, rewrittenQuestion, cached=false"]
    end

    subgraph sessionFlow [GET / DELETE /api/v1/sessions/{id} - Session Management]
        ClientSess["GET or DELETE /api/v1/sessions/{id}"] --> SessHandler["handlers.AppHandler.GetSession / DeleteSession\nhandlers/session.go"]
        SessHandler --> SvcSess["Service.GetSessionHistory / ClearSession\ninternal/Service/service.go"]
        SvcSess --> RedisSess["RedisSessionStore.GetHistory / Delete\nLRANGE / DEL session:id:messages"]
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
    RedisPool --> SessionStore["session.NewRedisSessionStore\nRedis Lists + 24h TTL"]
    GenAIClient --> Embedder["embeddings.NewGeminiEmbedder"]
    GenAIClient --> Generator["llm.NewGeminiGenerator"]
    ChunkStore --> SvcNew["ingest_service.New\ninternal/Service/service.go"]
    SemCache --> SvcNew
    MetricsStore --> SvcNew
    SessionStore --> SvcNew
    Embedder --> SvcNew
    Generator --> SvcNew
    SvcNew --> Router["router.ServerRoutes\nrouter/router.go"]
    Router --> HTTPServer["http.Server ListenAndServe\nApp.Close() closes Redis pool"]
```

## Function-by-Function Breakdown

### 1. Ask Question with Session Memory (`POST /api/v1/ask`)
1. `handlers.AppHandler.AskQuestion` (`handlers/askquestion.go`): caps request body at 64 KB, decodes JSON (`question`, optional `sessionId`, optional `topK`), validates `question` and `sessionId` (`session.ValidateSessionID`), creates a 30s request context (`defer cancel()`), and calls `h.ingest.Ask`.
2. `ingest_service.Service.Ask` (`internal/Service/ask.go`):
   - Clamps `topK` to `[defaultTopK, maxTopK]` and starts the latency timer.
   - Resolves `sessionId` (auto-generates a UUID if omitted) and loads recent conversation turns via `s.sessions.GetHistory(ctx, sessionID, s.sessionHistoryLimit)` (`internal/session/redis_session.go`).
   - **Conditional query rewriting**: if prior history exists, calls `s.rewriteQuestion` (`llm.RewriteSystemPrompt` + `llm.BuildRewriteUserPrompt`) to condense pronoun-heavy follow-ups into a self-contained standalone query. Turn 1 and stateless calls skip rewriting with zero overhead.
   - Calls `s.embedder.EmbedQuery(ctx, effectiveQuestion)` once (`internal/embeddings/Utility.go`). The resulting 768-dim float32 vector is reused across cache lookup, chunk vector search, and cache insertion.
   - Calls `s.cache.Lookup(ctx, queryVec, s.cacheThreshold)` (`internal/cache/redis_cache.go`), which encodes the vector using `redisutil.Float32ToBlob` (`internal/redisutil/redisutil.go`) and runs a hybrid KNN search scoped to the current `corpus_version`.
   - **On cache hit (`distance <= 0.15`)**: skips both `idx:chunks` and RAG generation, records hit metrics via `s.metrics.RecordHit`, appends `(question, match.Answer)` to session history via `s.appendSessionTurn`, and returns `AskResult` with `cached: true`.
   - **On cache miss**: queries `s.store.Search(ctx, queryVec, k)` (`internal/vectorstore/redis.go`), filters by `maxDistance`, and if relevant chunks exist, builds the RAG prompt via `llm.BuildRAGUserPrompt` (`internal/llm/prompt.go`) and calls `s.generator.GenerateWithHistory` (`internal/llm/gemini.go`) with native Gemini multi-turn `RoleUser` / `RoleModel` contents.
   - Extracts `PromptTokens` and `CompletionTokens` from Gemini `UsageMetadata`, converts them to integer microdollars via `s.costCalc.CalculateMicros` (`internal/cache/cost.go`), writes the cache entry under `effectiveQuestion` + TTL via `s.cache.Put`, records miss metrics via `s.metrics.RecordMiss`, appends `(question, gen.Answer)` to the session list via `s.appendSessionTurn`, and returns `AskResult`.
   - **Fallback hygiene**: if no chunks pass `maxDistance`, returns a fallback message without writing to the semantic cache or polluting session history.
   - **Graceful degradation**: Redis session, semantic cache, metrics, or query-rewrite failures are logged and never fail the user's question.

### 2. Session Management (`GET / DELETE /api/v1/sessions/{id}`)
1. `handlers.AppHandler.GetSession` / `DeleteSession` (`handlers/session.go`): validates `{id}` with `session.ValidateSessionID`, creates a 5s timeout context (`defer cancel()`), and delegates to `Service.GetSessionHistory` / `Service.ClearSession`.
2. `RedisSessionStore` (`internal/session/redis_session.go`):
   - `GetHistory`: runs `LRANGE session:<id>:messages -limit -1` and decodes chronological JSON messages.
   - `Append`: executes an atomic `TxPipeline` of `RPUSH` + `LTRIM -maxMessages -1` + `EXPIRE ttl` (`SESSION_TTL`, default `24h`) to keep memory bounded and slide the expiration window forward on every turn.
   - `Delete`: executes `DEL session:<id>:messages`.

### 3. Document Upload and Cache Invalidation (`POST /api/v1/documents`)
1. `handlers.AppHandler.UploadDocument` (`handlers/fileIngestion.go`): enforces a 20 MB upload limit, cleans up multipart temp files (`defer r.MultipartForm.RemoveAll()`), closes the uploaded file (`defer file.Close()`), and calls `h.ingest.IngestReader`.
2. `ingest_service.Service.Ingest` (`internal/Service/ingest.go`): splits markdown via `s.chunker.Chunk`, embeds chunks concurrently via `s.embedder.EmbedDocuments`, pipelines `HSET` writes into `idx:chunks` via `s.store.Upsert`, and calls `s.cache.Invalidate(ctx)`.
3. `RedisSemanticCache.Invalidate` (`internal/cache/redis_cache.go`): executes `INCR cache_meta:corpus_version`. This logically invalidates all cached answers created against earlier document sets in O(1) without blocking Redis with `KEYS`/`SCAN`; old entries expire automatically via TTL.

### 4. Persistent Metrics (`GET /metrics`)
1. `handlers.AppHandler.GetMetrics` (`handlers/metrics.go`): creates a 5s timeout context (`defer cancel()`) and calls `h.ingest.Metrics`.
2. `RedisMetricsStore.Snapshot` (`internal/cache/redis_metrics.go`): executes a single `MGET` across all 8 Redis counter keys and calls `BuildMetricsSnapshot` to derive hit rate, average latencies, speedup factor, estimated cost savings, and total LLM spend.

## Redis Data Model

- **Session Memory Lists (`session:<sessionId>:messages`)**:
  - Redis List storing chronological JSON-encoded `session.Message` entries (`role`, `content`, `timestamp`).
  - Bounded via `LTRIM -SESSION_MAX_MESSAGES -1` (default `20` messages = 10 turns) inside an atomic `TxPipeline`.
  - Automatic cleanup via sliding `EXPIRE` (`SESSION_TTL`, default `24h`) refreshed on every append.
- **Chunk Vector Index (`idx:chunks`, prefix `chunk:`)**:
  - Fields: `document_uid` (TAG), `file_name` (TAG), `chunk_index` (NUMERIC), `text` (TEXT), `embeddings` (HNSW FLOAT32 COSINE, dim 768).
- **Semantic Cache Index (`idx:semantic_cache`, prefix `cache:`)**:
  - Fields: `question` (TEXT), `answer` (TEXT), `sources` (TEXT NOINDEX, JSON), `corpus_version` (TAG), `embedding` (HNSW FLOAT32 COSINE, dim 768), `prompt_tokens` (NUMERIC), `completion_tokens` (NUMERIC), `llm_cost_micros` (NUMERIC), `created_at` (NUMERIC).
  - Key expiration: every `cache:<uuid>` hash receives `EXPIRE` (`CACHE_TTL`, default `24h`) in the same pipeline as `HSET`.
- **Corpus Version Counter**:
  - `cache_meta:corpus_version` (non-overlapping prefix outside `cache:`, incremented via `INCR` on ingest).
- **Persistent Telemetry Counters (`INCR` / `INCRBY`)**:
  - `metrics:cache:hits`, `metrics:cache:misses`, `metrics:cache:hit_latency_us`, `metrics:cache:miss_latency_us`, `metrics:cache:saved_cost_micros`, `metrics:cache:saved_prompt_tokens`, `metrics:cache:saved_completion_tokens`, `metrics:cache:total_llm_cost_micros`.
