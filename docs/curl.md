## 0. Start Redis Stack + Redis Agent Memory Server
```bash
# Set GEMINI_API_KEY in .env (copy from .env.example)
docker compose up -d
# Verify Agent Memory Server health
curl http://localhost:8000/v1/health
```

## 1. Upload a markdown document
```bash
curl -X POST http://localhost:8080/api/v1/documents \
  -F "file=@testing/sample.md"
```

## 2. Session 1 — Share user context + ask a question (triggers async long-term memory extraction)
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{
    "userId": "alice",
    "sessionId": "session-1",
    "question": "I am working on the payments microservice in Go. What is the authentication flow?",
    "topK": 5
  }'
```

## 3. Session 1 follow-up (triggers contextual query rewriting + multi-turn session history)
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{
    "userId": "alice",
    "sessionId": "session-1",
    "question": "How do I refresh the token?",
    "topK": 5
  }'
```

## 4. End Session 1, then start a brand-new Session 2 (recalls long-term memory across sessions!)
```bash
curl -X DELETE http://localhost:8080/api/v1/sessions/session-1

curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{
    "userId": "alice",
    "sessionId": "session-2",
    "question": "Show me an example of verifying tokens in my service.",
    "topK": 5
  }'
```
Notice `memoriesUsed` in the JSON response and that the answer tailors examples toward Go and the payments microservice even though `session-2` has zero prior messages.

## 5. Inspect, manually add, or delete a user's long-term memories
```bash
# Search or list long-term memories for alice
curl "http://localhost:8080/api/v1/users/alice/memories?q=payments&limit=5"

# Manually store a long-term memory
curl -X POST http://localhost:8080/api/v1/users/alice/memories \
  -H "Content-Type: application/json" \
  -d '{
    "text": "User prefers concise code snippets with error handling",
    "memoryType": "semantic",
    "topics": ["preferences", "go"]
  }'

# Delete a specific long-term memory by ID
curl -X DELETE http://localhost:8080/api/v1/memories/<memory-id>
```

## 6. Ask a generic (non-personalized) semantically similar question (semantic cache hit -> skips LLM)
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{"question": "Can you summarize the authentication flow?", "topK": 5}'
```

## 7. Inspect conversation history for a session
```bash
curl http://localhost:8080/api/v1/sessions/session-2
```

## 8. Check persistent semantic cache metrics
```bash
curl http://localhost:8080/metrics
```
