## 1. Upload a markdown document
```bash
curl -X POST http://localhost:8080/api/v1/documents \
  -F "file=@testing/sample.md"
```

## 2. Start a conversation (Turn 1 — omit `sessionId` to auto-generate one, or supply your own)
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{"sessionId": "demo-session-1", "question": "What is the authentication flow?", "topK": 5}'
```

## 3. Ask a follow-up question in the same session (triggers contextual query rewriting + multi-turn history)
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{"sessionId": "demo-session-1", "question": "How do I refresh the token?", "topK": 5}'
```

## 4. Ask a semantically similar standalone question (cache hit -> skips LLM)
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{"question": "Can you summarize the authentication flow?", "topK": 5}'
```

## 5. Inspect conversation history for a session
```bash
curl http://localhost:8080/api/v1/sessions/demo-session-1
```

## 6. Clear a session's conversation history
```bash
curl -X DELETE http://localhost:8080/api/v1/sessions/demo-session-1
```

## 7. Check persistent semantic cache metrics
```bash
curl http://localhost:8080/metrics
```
