# Gossip.BZ Architecture and Data Flow

This document explains how requests, session memory, long-term agent memory (Redis Agent Memory Server), contextual query rewriting, embeddings, semantic caching, document ingestion, and persistent metrics flow through the codebase.

## End-to-End Request Flow

```mermaid
flowchart TD
    subgraph askFlow [POST /api/v1/ask - Session Memory, Long-Term Memory, Query Rewriting, Semantic Cache, and RAG]
        ClientAsk["POST /api/v1/ask\n(userId, sessionId, question, topK)"] --> AskHandler["handlers.AppHandler.AskQuestion\nhandlers/askquestion.go"]
        AskHandler --> SvcAsk["ingest_service.Service.Ask\ninternal/Service/ask.go"]
        SvcAsk --> LoadSession["RedisSessionStore.GetHistory\nLRANGE session:id:messages -limit -1"]
        LoadSession --> HasHistory{"Prior history\nexists?"}
        HasHistory -->|"No (Turn 1)"| RecallMem["AgentMemoryClient.Search\nPOST /v1/long-term-memory/search\n(user_id eq userId)"]
        HasHistory -->|"Yes (Follow-up)"| RewriteQ["GeminiGenerator.Generate\nRewriteSystemPrompt"]
        RewriteQ -->|"Fallback to raw on error"| RecallMem

        RecallMem -->|"Degrade to nil on error"| EmbedQ["GeminiEmbedder.EmbedQuery\ninternal/embeddings/Utility.go"]
        EmbedQ --> CacheGate{"len(memories) == 0?"}
        CacheGate -->|"Yes (Generic)"| CacheLookup["RedisSemanticCache.Lookup\ninternal/cache/redis_cache.go"]
        CacheGate -->|"No (Personalized)"| ChunkSearch["RedisStore.Search\nFT.SEARCH idx:chunks KNN k"]

        CacheLookup --> ReadVersion["GET cache_meta:corpus_version"]
        ReadVersion --> CacheKNN["FT.SEARCH idx:semantic_cache\n(@corpus_version:{v})=>[KNN 1 @embedding $vec AS distance]"]
        CacheKNN --> ThresholdCheck{"Match found and\ndistance <= 0.15?"}

        ThresholdCheck -->|"Yes (Cache Hit)"| RecHit["RedisMetricsStore.RecordHit\nRedis pipeline INCR / INCRBY"]
        RecHit --> AppendHit["RedisSessionStore.Append\nTxPipeline: RPUSH + LTRIM + EXPIRE 24h"]
        AppendHit --> BgHit["scheduleMemoryExtraction\n(bounded goroutine if userId != '')"]
        BgHit --> ReturnHit["Return AskResult\nuserId, sessionId, rewrittenQuestion, cached=true"]

        ThresholdCheck -->|"No (Cache Miss)"| ChunkSearch
        ChunkSearch --> FilterHits["filterHits\ninternal/Service/ask.go"]
        FilterHits --> HasRelevant{"Relevant chunks > 0?"}
        HasRelevant -->|"No"| FallbackBg["scheduleMemoryExtraction (if userId != '')\nReturn fallback answer (not cached)"]
        HasRelevant -->|"Yes"| BuildPrompt["llm.BuildRAGUserPrompt\n1. Long-Term User Memory\n2. Document Chunks"]
        BuildPrompt --> GenLLM["GeminiGenerator.GenerateWithHistory\n3. Session Chat History (RoleUser/RoleModel)"]
        GenLLM --> CalcCost["CostCalculator.CalculateMicros\ninternal/cache/cost.go"]
        CalcCost --> CachePutGate{"len(memories) == 0?"}
        CachePutGate -->|"Yes"| CachePut["RedisSemanticCache.Put\nPipeline: HSET cache:uuid + EXPIRE TTL"]
        CachePutGate -->|"No (avoid cross-user leak)"| RecMiss
        CachePut --> RecMiss["RedisMetricsStore.RecordMiss\nRedis pipeline INCR / INCRBY"]
        RecMiss --> AppendMiss["RedisSessionStore.Append\nTxPipeline: RPUSH + LTRIM + EXPIRE 24h"]
        AppendMiss --> BgExtract["scheduleMemoryExtraction (bounded goroutine)\nLLMExtractor.Extract -> AgentMemoryClient.Store\nPOST /v1/long-term-memory/"]
        BgExtract --> ReturnMiss["Return AskResult\nuserId, sessionId, memoriesUsed, sources, cached=false"]
    end

    subgraph memoryFlow [GET / POST /api/v1/users/{userId}/memories & DELETE /api/v1/memories/{id}]
        ClientMem["User Memory Management API"] --> MemHandler["handlers.AppHandler.GetUserMemories /\nCreateUserMemory / DeleteMemory\nhandlers/memory.go"]
        MemHandler --> SvcMem["Service.SearchMemories / AddMemory / DeleteMemory\ninternal/Service/service.go"]
        SvcMem --> MemClient["AgentMemoryClient\ninternal/memory/client.go\nRedis Agent Memory Server REST API"]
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

## Startup, Wiring, and Graceful Shutdown Flow

```mermaid
flowchart LR
    Main["main.run\nmain.go\n(signal.NotifyContext)"] --> LoadCfg["config.Load\ninternal/config/config.go"]
    LoadCfg --> AppNew["app.New\ninternal/app/app.go"]
    AppNew --> RedisPool["connectRedis\nSingle shared *redis.Client"]
    AppNew --> GenAIClient["newGenAIClient\nSingle shared *genai.Client"]
    AppNew --> MemClient["memory.NewAgentMemoryClient\nTuned *http.Transport + /v1/health"]
    RedisPool --> ChunkStore["vectorstore.NewRedisStore\nEnsureIndex(idx:chunks)"]
    RedisPool --> SemCache["cache.NewRedisSemanticCache\nEnsureIndex(idx:semantic_cache)"]
    RedisPool --> MetricsStore["cache.NewRedisMetricsStore"]
    RedisPool --> SessionStore["session.NewRedisSessionStore\nRedis Lists + 24h TTL"]
    GenAIClient --> Embedder["embeddings.NewGeminiEmbedder"]
    GenAIClient --> Generator["llm.NewGeminiGenerator"]
    Generator --> MemExtractor["memory.NewLLMExtractor\nReuses GeminiGenerator"]
    ChunkStore --> SvcNew["ingest_service.New\ninternal/Service/service.go"]
    SemCache --> SvcNew
    MetricsStore --> SvcNew
    SessionStore --> SvcNew
    MemClient --> SvcNew
    MemExtractor --> SvcNew
    Embedder --> SvcNew
    Generator --> SvcNew
    SvcNew --> Router["router.ServerRoutes\nrouter/router.go"]
    Router --> HTTPServer["http.Server ListenAndServe\nShutdown -> App.Close():\nService.Close -> MemoryClient.Close -> Redis.Close"]
```

## Function-by-Function Breakdown

### 1. Ask Question with Session + Long-Term Memory (`POST /api/v1/ask`)
1. `handlers.AppHandler.AskQuestion` (`handlers/askquestion.go`): caps request body at 64 KB (`defer r.Body.Close()`), decodes JSON (`userId`, `sessionId`, `question`, `topK`), validates `userId` (`memory.ValidateUserID`) and `sessionId` (`session.ValidateSessionID`) via shared `redisutil.ValidateIdentifier` (`internal/redisutil/redisutil.go`), creates a 30s request context (`defer cancel()`), and calls `h.ingest.Ask`.
2. `ingest_service.Service.Ask` (`internal/Service/ask.go`):
   - Validates `question` and optional `userID`, clamps `topK` to `[defaultTopK, maxTopK]`, and starts the latency timer.
   - Resolves `sessionId` (auto-generates a UUID if omitted) and loads recent conversation turns via `s.sessions.GetHistory` (`internal/session/redis_session.go`).
   - **Conditional query rewriting**: if prior session history exists, calls `s.rewriteQuestion` (`llm.RewriteSystemPrompt` + `llm.BuildRewriteUserPrompt`) to condense follow-ups into a standalone query.
   - **Long-term memory recall**: if `userID != ""` and `s.memories != nil`, calls `s.recallMemories` -> `AgentMemoryClient.Search` (`internal/memory/client.go`), hitting `POST /v1/long-term-memory/search` filtered by `user_id: {eq: userID}` and `namespace: {eq: gossipz}`.
   - Calls `s.embedder.EmbedQuery(ctx, effectiveQuestion)` once (`internal/embeddings/Utility.go`).
   - **Cache personalization isolation**: only consults and populates `s.cache` (`idx:semantic_cache`) when `len(recalledMemories) == 0`. This ensures personalized answers always respect recalled user context and never leak one user's stack/preferences into another user's cache hit.
   - **Three-source prompt assembly**: queries `s.store.Search(ctx, queryVec, k)` (`internal/vectorstore/redis.go`), filters by `maxDistance`, assembles long-term user memories + document chunks via `llm.BuildRAGUserPrompt` (`internal/llm/prompt.go`), and passes recent session messages natively as `history` to `s.generator.GenerateWithHistory` (`internal/llm/gemini.go`).
   - Records cost & cache telemetry, appends `(question, answer)` to session history via `s.appendSessionTurn`, and schedules bounded asynchronous long-term memory extraction via `s.scheduleMemoryExtraction`.
   - **Pure context turn capture**: if no document chunks pass `maxDistance`, returns the fallback without polluting the semantic cache or session history, while still scheduling memory extraction if `userID != ""` so standalone statements like `"I'm working on the payments microservice in Go"` are persisted for future sessions.
   - **Leak-free async extraction**: `scheduleMemoryExtraction` enforces a bounded concurrency semaphore (`extractSem`), tracks goroutines with `extractWG` guarded by `bgMu`, runs `LLMExtractor.Extract` (`internal/memory/extractor.go`) -> `AgentMemoryClient.Store` (`POST /v1/long-term-memory/` with `deduplicate: true`), and drains cleanly on `Service.Close(ctx)` during graceful shutdown.

### 2. Long-Term Memory Management (`GET / POST /api/v1/users/{userId}/memories`, `DELETE /api/v1/memories/{id}`)
1. `handlers.AppHandler.GetUserMemories` / `CreateUserMemory` / `DeleteMemory` (`handlers/memory.go`): validates `userId`/`id` with `memory.ValidateUserID` / `memory.ValidateMemoryID`, caps request body size, creates a 10s context (`defer cancel()`), and delegates to `Service.SearchMemories` / `AddMemory` / `DeleteMemory` (`internal/Service/service.go`).
2. `AgentMemoryClient` (`internal/memory/client.go`): communicates over a dedicated tuned `*http.Client` + `*http.Transport` with bounded response reads (`io.LimitReader`), strict `defer resp.Body.Close()`, and `Close()` releasing idle connections.

### 3. Session Management (`GET / DELETE /api/v1/sessions/{id}`)
1. `handlers.AppHandler.GetSession` / `DeleteSession` (`handlers/session.go`): validates `{id}` with `session.ValidateSessionID`, creates a 5s timeout context (`defer cancel()`), and delegates to `Service.GetSessionHistory` / `ClearSession`.
2. `RedisSessionStore` (`internal/session/redis_session.go`): uses `LRANGE`, atomic `TxPipeline` (`RPUSH` + `LTRIM` + `EXPIRE 24h`), and `DEL`.

### 4. Document Upload and Cache Invalidation (`POST /api/v1/documents`)
1. `handlers.AppHandler.UploadDocument` (`handlers/fileIngestion.go`) -> `Service.IngestReader` -> `Service.Ingest` (`internal/Service/ingest.go`).
2. Splits markdown, embeds chunks concurrently, upserts into `idx:chunks`, and executes `INCR cache_meta:corpus_version` for O(1) cache invalidation.

### 5. Persistent Metrics (`GET /metrics`)
1. `handlers.AppHandler.GetMetrics` (`handlers/metrics.go`) -> `Service.Metrics` -> `RedisMetricsStore.Snapshot` (`internal/cache/redis_metrics.go`).

## Infrastructure and Redis Data Model

- **Docker Compose (`docker-compose.yml`)**:
  - `redis` (`redis/redis-stack:latest`, ports `6379` & `8001`): shared Redis instance backing chunks, semantic cache, metrics, sessions, and Redis Agent Memory Server.
  - `agent-memory-server` (`redislabs/agent-memory-server:0.15.2`, port `8000`): runs with `--task-backend=asyncio`, LiteLLM + Gemini (`GENERATION_MODEL=gemini/gemini-2.5-flash`, `EMBEDDING_MODEL=gemini/gemini-embedding-001`, `REDISVL_VECTOR_DIMENSIONS=3072`), topic extraction, NER, deduplication, and semantic memory search.
- **Session Memory Lists (`session:<sessionId>:messages`)**: bounded Redis List (`LTRIM -SESSION_MAX_MESSAGES -1`) with sliding `EXPIRE` (`24h`).
- **Chunk Vector Index (`idx:chunks`, prefix `chunk:`)**: HNSW FLOAT32 COSINE (dim 768).
- **Semantic Cache Index (`idx:semantic_cache`, prefix `cache:`)**: HNSW FLOAT32 COSINE (dim 768) scoped by `corpus_version` with per-key TTL (`24h`).
- **Long-Term Memory Indices (managed by Redis Agent Memory Server)**: vector-indexed memories with `user_id`, `session_id`, `namespace`, `memory_type` (`semantic` / `episodic`), `topics`, and `entities`.
