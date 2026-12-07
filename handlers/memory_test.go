package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	chunking "Gossipz.BZ/internal/Chunking"
	docs "Gossipz.BZ/internal/Documents"
	ingest_service "Gossipz.BZ/internal/Service"
	"Gossipz.BZ/internal/cache"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/memory"
	"Gossipz.BZ/internal/vectorstore"
	"Gossipz.BZ/router"
)

type stubChunker struct{}

func (s *stubChunker) Chunk(_ context.Context, _ docs.Document) ([]chunking.Chunk, error) {
	return nil, nil
}
func (s *stubChunker) Name() string { return "stub" }

type stubEmbedder struct{}

func (s *stubEmbedder) EmbedDocuments(_ context.Context, _ []string) ([][]float32, error) {
	return nil, nil
}
func (s *stubEmbedder) EmbedQuery(_ context.Context, _ string) ([]float32, error) {
	return []float32{0.1, 0.2, 0.3}, nil
}

type stubVectorStore struct{}

func (s *stubVectorStore) EnsureIndex(_ context.Context) error { return nil }
func (s *stubVectorStore) Upsert(_ context.Context, _ []vectorstore.ChunkVector) error {
	return nil
}
func (s *stubVectorStore) Search(_ context.Context, _ []float32, _ int) ([]vectorstore.HIT, error) {
	return []vectorstore.HIT{{FileName: "docs.md", Text: "Use OAuth2.", Distance: 0.1}}, nil
}

type stubGenerator struct{}

func (s *stubGenerator) Generate(_ context.Context, _, _ string) (llm.GenerateResult, error) {
	return llm.GenerateResult{Answer: "[]"}, nil
}
func (s *stubGenerator) GenerateWithHistory(_ context.Context, _ string, _ []llm.ChatMessage, _ string) (llm.GenerateResult, error) {
	return llm.GenerateResult{Answer: "Use OAuth2 in Go [docs.md]."}, nil
}

type inMemoryLongTermStore struct {
	mu      sync.Mutex
	records []memory.Record
}

func (s *inMemoryLongTermStore) Search(_ context.Context, params memory.SearchParams) ([]memory.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []memory.Record
	for _, r := range s.records {
		if params.UserID != "" && r.UserID != params.UserID {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *inMemoryLongTermStore) Store(_ context.Context, records []memory.Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, records...)
	return nil
}

func (s *inMemoryLongTermStore) Delete(_ context.Context, ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	del := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		del[id] = struct{}{}
	}
	kept := s.records[:0]
	for _, r := range s.records {
		if _, ok := del[r.ID]; !ok {
			kept = append(kept, r)
		}
	}
	s.records = kept
	return nil
}

func (s *inMemoryLongTermStore) Health(_ context.Context) error { return nil }
func (s *inMemoryLongTermStore) Close() error                   { return nil }

func newTestRouter(t *testing.T, memStore memory.Store) (http.Handler, *ingest_service.Service) {
	t.Helper()
	svc, err := ingest_service.New(
		&stubChunker{},
		&stubEmbedder{},
		&stubVectorStore{},
		&stubGenerator{},
		nil,
		nil,
		cache.CostCalculator{},
		nil,
		5, 10, 0.75, 0.15, 10,
		ingest_service.MemoryOptions{Store: memStore},
	)
	if err != nil {
		t.Fatalf("ingest_service.New() error = %v", err)
	}
	h, err := router.ServerRoutes(svc)
	if err != nil {
		t.Fatalf("router.ServerRoutes() error = %v", err)
	}
	return h, svc
}

func TestAskQuestion_UserIDValidation(t *testing.T) {
	memStore := &inMemoryLongTermStore{
		records: []memory.Record{
			{ID: "m1", UserID: "alice", Text: "User works in Go", MemoryType: memory.MemoryTypeSemantic},
		},
	}
	h, svc := newTestRouter(t, memStore)
	defer svc.Close(context.Background())

	t.Run("rejects invalid userId with 400", func(t *testing.T) {
		body := bytes.NewBufferString(`{"userId":"alice:bad","question":"How does auth work?"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ask", body)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("accepts valid userId and returns memoriesUsed", func(t *testing.T) {
		body := bytes.NewBufferString(`{"userId":"alice","question":"How does auth work?"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ask", body)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		var res ingest_service.AskResult
		if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if res.UserID != "alice" || len(res.MemoriesUsed) != 1 {
			t.Fatalf("unexpected AskResult: %+v", res)
		}
	})
}

func TestMemoryEndpoints_CRUDAndValidation(t *testing.T) {
	memStore := &inMemoryLongTermStore{}
	h, svc := newTestRouter(t, memStore)
	defer svc.Close(context.Background())

	createBody := bytes.NewBufferString(`{"text":"User builds microservices in Go","memoryType":"semantic","topics":["go"]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/alice/memories", createBody)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}
	var created memory.Record
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode created record: %v", err)
	}
	if created.ID == "" || created.UserID != "alice" {
		t.Fatalf("unexpected created memory: %+v", created)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/users/alice/memories?q=Go&limit=5", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		UserID   string          `json:"userId"`
		Count    int             `json:"count"`
		Memories []memory.Record `json:"memories"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&listResp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if listResp.Count != 1 || listResp.Memories[0].ID != created.ID {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/users/alice/memories?limit=-3", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative limit, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/memories/"+created.ID, nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on delete, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/memories/bad:id", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid memory id, got %d", rec.Code)
	}
}
