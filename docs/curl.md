## 0. Start Redis Stack + Redis Agent Memory Server
```bash
docker compose up -d
curl http://localhost:8000/v1/health
```

## 1. Check service health (essential vs. non-critical components + circuit breakers)
```bash
curl http://localhost:8080/health
```

## 2. Upload markdown documents (extracts hierarchical section headings automatically)
```bash
curl -X POST http://localhost:8080/api/v1/documents \
  -F "file=@testing/sample.md"
```

## 3. Hybrid Search — Explicit document & section metadata filter
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{
    "question": "How do we prevent thundering herd failures?",
    "topK": 5,
    "filters": {
      "fileName": "sample.md",
      "section": "Handling Cache Stampedes"
    }
  }'
```

## 4. Hybrid Search — Automatic natural-language filter detection
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{
    "question": "How does vector indexing work in sample.md?",
    "topK": 5
  }'
```
Notice `appliedFilters` in the response showing `fileName: "sample.md"` and `source: "auto_query"`.

## 5. Hybrid Search — Memory-driven automatic section prioritization
```bash
curl -X POST http://localhost:8080/api/v1/users/alice/memories \
  -H "Content-Type: application/json" \
  -d '{
    "text": "User is working on cache eviction and stampede mitigation",
    "memoryType": "semantic",
    "topics": ["eviction", "stampedes"]
  }'

curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{
    "userId": "alice",
    "sessionId": "session-hybrid",
    "question": "What strategies should I consider?",
    "topK": 5
  }'
```
Notice `appliedFilters.memoryBoostTopics` prioritizing chunks from eviction/stampede sections without explicit filters.

## 6. Conversation Summarization (inspect rolling summary + recent messages)
```bash
# Lower SESSION_SUMMARY_TOKEN_THRESHOLD (e.g. 200) in .env to observe compaction after a few turns
curl http://localhost:8080/api/v1/sessions/session-hybrid
```
Returns `{ "sessionId": "...", "summary": "...", "messages": [...], "count": ... }`.

## 7. Graceful Degradation Demo
```bash
# Stop the non-critical agent memory server while keeping Redis + app running
docker compose stop agent-memory-server

# Requests still succeed via essential vector search + LLM; response reports degraded components
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{"userId": "alice", "question": "What eviction policies are mentioned?", "topK": 5}'

# Health endpoint reports 200 OK with status="degraded" and memory circuit breaker state
curl http://localhost:8080/health
```

## 8. Check persistent semantic cache metrics
```bash
curl http://localhost:8080/metrics
```
