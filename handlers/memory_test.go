package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"Gossipz.BZ/internal/session"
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

type stubVectorStore struct {
	pingErr    error
	lastFilter vectorstore.SearchFilter
}

func (s *stubVectorStore) EnsureIndex(_ context.Context) error { return nil }
func (s *stubVectorStore) Upsert(_ context.Context, _ []vectorstore.ChunkVector) error {
	return nil
}
func (s *stubVectorStore) Search(_ context.Context, _ []float32, _ int, filter vectorstore.SearchFilter) ([]vectorstore.HIT, error) {
	s.lastFilter = filter
	return []vectorstore.HIT{{FileName: "api-reference.md", SectionHeading: "Authentication", Text: "Use OAuth2.", Distance: 0.1}}, nil
}
func (s *stubVectorStore) ListFileNames(_ context.Context) ([]string, error) {
	return []string{"api-reference.md"}, nil
}
func (s *stubVectorStore) Ping(_ context.Context) error {
	return s.pingErr
}

type stubGenerator struct{}

func (s *stubGenerator) Generate(_ context.Context, _, _ string) (llm.GenerateResult, error) {
	return llm.GenerateResult{Answer: "[]"}, nil
}
func (s *stubGenerator) GenerateWithHistory(_ context.Context, _ string, _ []llm.ChatMessage, _ string) (llm.GenerateResult, error) {
	return llm.GenerateResult{Answer: "Use OAuth2 in Go [api-reference.md]."}, nil
}

type stubSessionStore struct {
	summary  string
	messages []session.Message
}

func (s *stubSessionStore) GetHistory(_ context.Context, _ string, _ int) ([]session.Message, error) {
	return s.messages, nil
}
func (s *stubSessionStore) GetState(_ context.Context, _ string, _ int) (session.SessionState, error) {
	return session.SessionState{Summary: s.summary, Messages: s.messages}, nil
}
func (s *stubSessionStore) Append(_ context.Context, _ string, msgs ...session.Message) error {
	s.messages = append(s.messages, msgs...)
	return nil
}
func (s *stubSessionStore) Compact(_ context.Context, _ string, summary string, _ int) error {
	s.summary = summary
	return nil
}
func (s *stubSessionStore) Delete(_ context.Context, _ string) error {
	s.summary = ""
	s.messages = nil
	return nil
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

func newTestRouter(t *testing.T, vs *stubVectorStore, sess session.Store, memStore memory.Store) (http.Handler, *ingest_service.Service) {
	t.Helper()
	if vs == nil {
		vs = &stubVectorStore{}
	}
	svc, err := ingest_service.New(
		&stubChunker{},
		&stubEmbedder{},
		vs,
		&stubGenerator{},
		nil,
		nil,
		cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		ingest_service.SessionOptions{Store: sess, HistoryLimit: 10},
		ingest_service.MemoryOptions{Store: memStore},
		ingest_service.HybridOptions{},
		ingest_service.ResilienceOptions{},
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

func TestAskQuestion_FiltersAndUserIDValidation(t *testing.T) {
	memStore := &inMemoryLongTermStore{
		records: []memory.Record{
			{ID: "m1", UserID: "alice", Text: "User works in Go", MemoryType: memory.MemoryTypeSemantic},
		},
	}
	vs := &stubVectorStore{}
	h, svc := newTestRouter(t, vs, nil, memStore)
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

	t.Run("accepts explicit filters and userId", func(t *testing.T) {
		body := bytes.NewBufferString(`{"userId":"alice","question":"How does auth work?","filters":{"fileName":"api-reference.md","section":"Authentication"}}`)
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
		if res.AppliedFilters == nil || res.AppliedFilters.FileName != "api-reference.md" {
			t.Fatalf("expected applied fileName filter, got %+v", res.AppliedFilters)
		}
	})
}

func TestHealthAndSessionSummaryEndpoints(t *testing.T) {
	vs := &stubVectorStore{}
	sess := &stubSessionStore{
		summary:  "Earlier covered OAuth2 tokens.",
		messages: []session.Message{{Role: session.RoleUser, Content: "Hi"}},
	}
	h, svc := newTestRouter(t, vs, sess, nil)
	defer svc.Close(context.Background())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/sess-1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	var sessResp struct {
		Summary string `json:"summary"`
		Count   int    `json:"count"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&sessResp); err != nil {
		t.Fatalf("decode session response: %v", err)
	}
	if sessResp.Summary != "Earlier covered OAuth2 tokens." || sessResp.Count != 1 {
		t.Fatalf("unexpected session response: %+v", sessResp)
	}

	req = httptest.NewRequest(http.MethodGet, "/health", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for degraded health, got %d: %s", rec.Code, rec.Body.String())
	}

	vs.pingErr = errors.New("vector index unreachable")
	req = httptest.NewRequest(http.MethodGet, "/health", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when essential vector store is down, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestMemoryEndpoints_CRUDAndValidation(t *testing.T) {
	memStore := &inMemoryLongTermStore{}
	h, svc := newTestRouter(t, nil, nil, memStore)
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
