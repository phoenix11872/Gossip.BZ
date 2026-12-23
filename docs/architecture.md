# Gossip.BZ Architecture and Data Flow

This document explains how requests, hybrid metadata search, memory-driven prioritization, rolling conversation summarization, semantic caching, document ingestion, circuit breakers, and health checks flow through the codebase.

## End-to-End Request Flow

```mermaid
flowchart TD
    subgraph askFlow [POST /api/v1/ask - Hybrid Search, Summarization, Memory, Cache, and Resilience]
        ClientAsk["POST /api/v1/ask\n(userId, sessionId, question, topK, filters)"] --> AskHandler["handlers.AppHandler.AskQuestion\nhandlers/askquestion.go"]
        AskHandler --> SvcAsk["ingest_service.Service.Ask\ninternal/Service/ask.go"]
        SvcAsk --> LoadSession["breaker(session, 2s): RedisSessionStore.GetState\nPipeline: GET summary + LRANGE messages"]
        LoadSession --> TokenCheck{"EstimateHistoryTokens >\nthreshold?"}
        TokenCheck -->|"Yes"| Compact["8s timeout: SummarizeSystemPrompt\n-> RedisSessionStore.Compact (TxPipeline SET + LTRIM)\nFallback: trim to recent window"]
        TokenCheck -->|"No"| RewriteGate
        Compact --> RewriteGate{"Recent history or\nsummary exists?"}
        RewriteGate -->|"Yes"| RewriteQ["5s timeout: RewriteSystemPrompt\n(summary + recent messages)"]
        RewriteGate -->|"No"| RecallMem
        RewriteQ -->|"Fallback to raw on error"| RecallMem["breaker(memory, 2s): AgentMemoryClient.Search\nPOST /v1/long-term-memory/search"]

        RecallMem --> ResolveHybrid["resolveHybridPlan\ninternal/Service/hybrid.go\n1. Explicit filters\n2. NL filename/section detection\n3. Memory topic/entity boost"]
        ResolveHybrid --> EmbedQ["ESSENTIAL: GeminiEmbedder.EmbedQuery"]

        EmbedQ --> CacheGate{"len(memories) == 0?"}
        CacheGate -->|"Yes"| CacheLookup["breaker(cache, 2s): RedisSemanticCache.Lookup\n(@corpus_version:{v} @filter_key:{fk})=>[KNN 1]"]
        CacheGate -->|"No (Personalized)"| HybridSearch

        CacheLookup -->|"Hit"| RecHit["breaker(metrics): RecordHit\nbreaker(session): Append\nasync MemoryExtract -> Return 200"]
        CacheLookup -->|"Miss or Error"| HybridSearch["ESSENTIAL: executeHybridSearch\n1. Hard pre-filtered KNN on idx:chunks\n2. Auto-fallback if NL filter yields 0 hits\n3. Memory section-boosted KNN + merge"]

        HybridSearch --> HasRelevant{"Relevant chunks > 0?"}
        HasRelevant -->|"No"| FallbackBg["async MemoryExtract\nReturn fallback answer (not cached)"]
        HasRelevant -->|"Yes"| BuildPrompt["llm.BuildRAGUserPrompt\n1. Conversation Summary\n2. Long-Term User Memory\n3. Section-tagged Document Chunks"]
        BuildPrompt --> GenLLM["ESSENTIAL: GeminiGenerator.GenerateWithHistory\n+ Recent verbatim messages"]
        GenLLM --> PostWork["breaker(cache): Put (with filter_key)\nbreaker(metrics): RecordMiss\nbreaker(session): Append\nasync MemoryExtract"]
        PostWork --> ReturnMiss["Return 200 AskResult\n(answer, sources, appliedFilters, degraded)"]
    end

    subgraph ingestFlow [POST /api/v1/documents - Heading Extraction and O(1) Cache Invalidation]
        ClientIngest["POST /api/v1/documents"] --> IngestHandler["handlers.AppHandler.UploadDocument\nhandlers/fileIngestion.go"]
        IngestHandler --> SvcIngest["Service.IngestReader -> Service.Ingest\ninternal/Service/ingest.go"]
        SvcIngest --> Split["MarkDownSplitter.Chunk + extractHeadings\ninternal/Chunking/chunking.go"]
        Split --> EmbedDocs["GeminiEmbedder.EmbedDocuments"]
        EmbedDocs --> UpsertChunks["RedisStore.Upsert\nHSET document_uid, file_name,\nfile_name_text, section_heading, embeddings"]
        UpsertChunks --> InvalidateCache["breaker(cache): SemanticCache.Invalidate\nINCR cache_meta:corpus_version"]
    end

    subgraph healthFlow [GET /health - Component Health and Circuit Breakers]
        ClientHealth["GET /health"] --> HealthHandler["handlers.AppHandler.GetHealth\nhandlers/health.go"]
        HealthHandler --> SvcHealth["Service.Health\ninternal/Service/health.go"]
        SvcHealth --> HealthStatus["200 ok/degraded (essentials up)\n503 unhealthy (essential down)"]
    end
```

## Function-by-Function Breakdown

### 1. Document Ingestion with Section Metadata (`POST /api/v1/documents`)
1. `handlers.AppHandler.UploadDocument` (`handlers/fileIngestion.go`) -> `Service.IngestReader` -> `Service.Ingest` (`internal/Service/ingest.go`).
2. `Splitter.Chunk` (`internal/Chunking/chunking.go`): runs `extractHeadings` (ATX `#`..`######` outside fenced code blocks) and `headingFor` to tag each chunk with its hierarchical `SectionHeading` breadcrumb.
3. `RedisStore.EnsureIndex` (`internal/vectorstore/redis.go`) indexes `document_uid` (TAG), `file_name` (TAG), `file_name_text` (TEXT), `section_heading` (TEXT), `chunk_index` (NUMERIC), `text` (TEXT), and `embeddings` (HNSW FLOAT32 COSINE), using `redisutil.EnsureIndexFields` (`internal/redisutil/index.go`) to `FT.ALTER` existing indexes cleanly.
4. `RedisStore.Upsert` writes chunks + `file_name_text` + `section_heading`, then `Service.Ingest` invalidates the semantic cache behind `cacheBreaker`.

### 2. Hybrid Search & Memory Prioritization (`POST /api/v1/ask`)
1. `handlers.AppHandler.AskQuestion` (`handlers/askquestion.go`) decodes optional `filters` (`documentUid`, `fileName`, `section`) alongside `userId`, `sessionId`, `question`, `topK` and calls `Service.Ask` (`internal/Service/ask.go`).
2. `Service.resolveHybridPlan` (`internal/Service/hybrid.go`):
   - **Tier 1 (Explicit)**: applies caller-supplied `documentUid`, `fileName`, `section`.
   - **Tier 2 (Auto NL)**: matches indexed document names via `store.ListFileNames` (`FT.TAGVALS`), falling back to bounded-timeout `FilterExtractSystemPrompt` when the query contains document/section scope cues.
   - **Tier 3 (Memory-driven)**: extracts topics/entities from `recalledMemories` to prioritize matching sections.
3. `Service.executeHybridSearch` runs pre-filtered KNN via `RedisStore.Search` (`BuildSearchQuery` using `redisutil.EscapeTagValue` and `redisutil.TokenizeTextTerms`). Auto-detected filters automatically fall back to unfiltered KNN if they yield 0 relevant hits; memory topics run a section-boosted KNN merged and deduplicated with base results via `mergeAndPrioritizeHits`.
4. `RedisSemanticCache` (`internal/cache/redis_cache.go`) scopes lookups by `(@corpus_version:{v} @filter_key:{fk})` so filtered and unfiltered responses never cross-contaminate.

### 3. Rolling Conversation Summarization (`internal/session`, `internal/llm/tokens.go`, `internal/Service/ask.go`)
1. `RedisSessionStore.GetState` (`internal/session/redis_session.go`) pipelines `GET session:<id>:summary` and `LRANGE session:<id>:messages`.
2. When `llm.EstimateHistoryTokens("", chatHistory) > sessionSummaryTokenThreshold` and `len(chatHistory) > sessionRecentMessages`, `Service.compactSessionHistory` summarizes older turns (`SummarizeSystemPrompt`) with `sessionSummaryTimeout`, atomically persists via `RedisSessionStore.Compact` (`TxPipeline`: `SET summary` + `LTRIM messages` + `EXPIRE`), and keeps recent turns verbatim.
3. Both `BuildRewriteUserPrompt` and `BuildRAGUserPrompt` (`internal/llm/prompt.go`) receive the rolling summary. `RedisSessionStore.Delete` deletes both `:messages` and `:summary` together.
4. `GET /api/v1/sessions/{id}` (`handlers/session.go`) returns `summary`, `messages`, and `count`.

### 4. Production Hardening, Circuit Breakers, and Health (`internal/resilience/breaker.go`, `internal/app/app.go`, `internal/Service/health.go`)
1. `resilience.Breaker` (`internal/resilience/breaker.go`) provides a lock-safe, zero-goroutine 3-state (`closed`/`open`/`half_open`) circuit breaker for `semantic_cache`, `long_term_memory`, `session_store`, and `metrics_store`.
2. Every non-critical operation runs with a bounded `withSubTimeout` sub-context (`defer cancel()`), silently degrading with logging and populating `AskResult.Degraded`.
3. `app.New` (`internal/app/app.go`) fails fast only on essential dependencies (`Redis` + `vectorstore.EnsureIndex`, `GenAI` + `Embedder` + `Generator`), degrading non-critical startup failures to `nil`.
4. `GET /health` (`handlers/health.go` -> `Service.Health`) returns `200 OK` (`ok` or `degraded`) while essentials are healthy and `503 Service Unavailable` (`unhealthy`) only when an essential dependency is down.
