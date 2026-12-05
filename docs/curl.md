## 1. Upload a markdown document
```bash
curl -X POST http://localhost:8080/api/v1/documents \
  -F "file=@testing/sample.md"
```

## 2. Ask a question (cache miss -> full RAG + caches result)
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{"question": "What is this document about?", "topK": 5}'
```

## 3. Ask a semantically similar question (cache hit -> skips LLM)
```bash
curl -X POST http://localhost:8080/api/v1/ask \
  -H "Content-Type: application/json" \
  -d '{"question": "Can you summarize what this document covers?", "topK": 5}'
```

## 4. Check persistent semantic cache metrics
```bash
curl http://localhost:8080/metrics
```
