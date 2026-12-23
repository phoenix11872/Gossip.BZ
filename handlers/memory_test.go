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
	"time"

	"Gossipz.BZ/handlers"
	chunking "Gossipz.BZ/internal/Chunking"
	docs "Gossipz.BZ/internal/Documents"
	ingest_service "Gossipz.BZ/internal/Service"
	"Gossipz.BZ/internal/auth"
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
	summary             string
	messages            []session.Message
	ttlSeconds          int64
	remainingTTLSeconds int64
	expiresAt           *time.Time
}

func (s *stubSessionStore) GetHistory(_ context.Context, _ string, _ int) ([]session.Message, error) {
	return s.messages, nil
}
func (s *stubSessionStore) GetState(_ context.Context, _ string, _ int) (session.SessionState, error) {
	return session.SessionState{
		Summary:             s.summary,
		Messages:            s.messages,
		TTLSeconds:          s.ttlSeconds,
		RemainingTTLSeconds: s.remainingTTLSeconds,
		ExpiresAt:           s.expiresAt,
	}, nil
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

type inMemoryAuthStore struct {
	mu       sync.Mutex
	users    map[string]auth.UserRecord
	usersID  map[string]auth.UserRecord
	sessions map[string]struct {
		userID    string
		expiresAt time.Time
	}
	pingErr error
}

func newInMemoryAuthStore() *inMemoryAuthStore {
	return &inMemoryAuthStore{
		users:   make(map[string]auth.UserRecord),
		usersID: make(map[string]auth.UserRecord),
		sessions: make(map[string]struct {
			userID    string
			expiresAt time.Time
		}),
	}
}

func (s *inMemoryAuthStore) EnsureSchema(_ context.Context) error { return nil }

func (s *inMemoryAuthStore) CreateUser(_ context.Context, rec auth.UserRecord) (auth.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.users[rec.Username]; exists {
		return auth.User{}, auth.ErrUsernameTaken
	}
	s.users[rec.Username] = rec
	s.usersID[rec.ID] = rec
	return rec.User, nil
}

func (s *inMemoryAuthStore) GetUserByUsername(_ context.Context, username string) (auth.UserRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.users[username]
	if !ok {
		return auth.UserRecord{}, auth.ErrUserNotFound
	}
	return rec, nil
}

func (s *inMemoryAuthStore) CreateSession(_ context.Context, tokenHash, userID string, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[tokenHash] = struct {
		userID    string
		expiresAt time.Time
	}{userID: userID, expiresAt: expiresAt}
	return nil
}

func (s *inMemoryAuthStore) GetUserBySessionHash(_ context.Context, tokenHash string, now time.Time) (auth.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[tokenHash]
	if !ok || !sess.expiresAt.After(now) {
		return auth.User{}, auth.ErrSessionNotFound
	}
	rec, ok := s.usersID[sess.userID]
	if !ok {
		return auth.User{}, auth.ErrSessionNotFound
	}
	return rec.User, nil
}

func (s *inMemoryAuthStore) DeleteSession(_ context.Context, tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, tokenHash)
	return nil
}

func (s *inMemoryAuthStore) DeleteExpiredSessions(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for hash, sess := range s.sessions {
		if !sess.expiresAt.After(now) {
			delete(s.sessions, hash)
		}
	}
	return nil
}

func (s *inMemoryAuthStore) Ping(_ context.Context) error { return s.pingErr }
func (s *inMemoryAuthStore) Close() error                 { return nil }

func newTestRouter(t *testing.T, vs *stubVectorStore, sess session.Store, memStore memory.Store) (http.Handler, *ingest_service.Service, *inMemoryAuthStore) {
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
	authStore := newInMemoryAuthStore()
	authSvc, err := auth.NewService(authStore, time.Hour)
	if err != nil {
		t.Fatalf("auth.NewService() error = %v", err)
	}
	h, err := router.ServerRoutes(svc, authSvc, router.Options{
		ClientURL: "http://localhost:3000",
		Cookie:    handlers.CookieConfig{Name: "gossipz_session", Secure: false},
	})
	if err != nil {
		t.Fatalf("router.ServerRoutes() error = %v", err)
	}
	return h, svc, authStore
}

func registerUserCookie(t *testing.T, h http.Handler, username, password string) *http.Cookie {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{
		"username": username,
		"password": password,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(payload))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register %q expected 201, got %d: %s", username, rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "gossipz_session" {
			return c
		}
	}
	t.Fatalf("expected session cookie from register")
	return nil
}

func TestAuthEndpointsAndRouteGating(t *testing.T) {
	h, svc, _ := newTestRouter(t, nil, nil, nil)
	defer svc.Close(context.Background())

	protectedRoutes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/auth/me", ""},
		{http.MethodPost, "/api/v1/ask", `{"question":"hello"}`},
		{http.MethodPost, "/api/v1/documents", ""},
		{http.MethodGet, "/api/v1/sessions/sess-1", ""},
		{http.MethodDelete, "/api/v1/sessions/sess-1", ""},
		{http.MethodGet, "/api/v1/users/alice/memories", ""},
		{http.MethodPost, "/api/v1/users/alice/memories", `{"text":"remember me"}`},
		{http.MethodDelete, "/api/v1/memories/m1", ""},
		{http.MethodGet, "/metrics", ""},
	}

	for _, tc := range protectedRoutes {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without auth: expected 401, got %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Register alice and verify HttpOnly cookie + /me
	cookie := registerUserCookie(t, h, "alice", "password123")
	if !cookie.HttpOnly {
		t.Fatalf("expected HttpOnly session cookie")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/me expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Duplicate registration returns 409 Conflict
	dupReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(`{"username":"alice","password":"password123"}`))
	dupRec := httptest.NewRecorder()
	h.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("duplicate register expected 409, got %d", dupRec.Code)
	}

	// Logout invalidates cookie
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logoutReq.AddCookie(cookie)
	logoutRec := httptest.NewRecorder()
	h.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("logout expected 200, got %d", logoutRec.Code)
	}

	afterLogoutReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	afterLogoutReq.AddCookie(cookie)
	afterLogoutRec := httptest.NewRecorder()
	h.ServeHTTP(afterLogoutRec, afterLogoutReq)
	if afterLogoutRec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/auth/me after logout expected 401, got %d", afterLogoutRec.Code)
	}

	// Wrong password fails login
	badLoginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"alice","password":"wrongpassword"}`))
	badLoginRec := httptest.NewRecorder()
	h.ServeHTTP(badLoginRec, badLoginReq)
	if badLoginRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password expected 401, got %d", badLoginRec.Code)
	}

	// Valid login issues working session cookie
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"alice","password":"password123"}`))
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("valid login expected 200, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
	var newCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == "gossipz_session" {
			newCookie = c
		}
	}
	if newCookie == nil {
		t.Fatalf("expected cookie from login")
	}
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.AddCookie(newCookie)
	meRec := httptest.NewRecorder()
	h.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/me after login expected 200, got %d", meRec.Code)
	}
}

func TestAskQuestion_FiltersAndUserIDValidation(t *testing.T) {
	memStore := &inMemoryLongTermStore{
		records: []memory.Record{
			{ID: "m1", UserID: "alice", Text: "User works in Go", MemoryType: memory.MemoryTypeSemantic},
		},
	}
	vs := &stubVectorStore{}
	h, svc, _ := newTestRouter(t, vs, nil, memStore)
	defer svc.Close(context.Background())

	cookie := registerUserCookie(t, h, "alice", "password123")

	t.Run("rejects invalid userId with 400", func(t *testing.T) {
		body := bytes.NewBufferString(`{"userId":"alice:bad","question":"How does auth work?"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ask", body)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects mismatched userId with 403", func(t *testing.T) {
		body := bytes.NewBufferString(`{"userId":"bob","question":"How does auth work?"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ask", body)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects client topK override with 400", func(t *testing.T) {
		body := bytes.NewBufferString(`{"question":"How does auth work?","topK":10}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ask", body)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for topK override, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("accepts explicit filters and uses authenticated userId", func(t *testing.T) {
		body := bytes.NewBufferString(`{"userId":"alice","question":"How does auth work?","filters":{"fileName":"api-reference.md","section":"Authentication"}}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ask", body)
		req.AddCookie(cookie)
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
	exp := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	sess := &stubSessionStore{
		summary:             "Earlier covered OAuth2 tokens.",
		messages:            []session.Message{{Role: session.RoleUser, Content: "Hi"}},
		ttlSeconds:          86400,
		remainingTTLSeconds: 3600,
		expiresAt:           &exp,
	}
	h, svc, authStore := newTestRouter(t, vs, sess, nil)
	defer svc.Close(context.Background())

	cookie := registerUserCookie(t, h, "alice", "password123")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/sess-1", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	var sessResp struct {
		Summary             string     `json:"summary"`
		Count               int        `json:"count"`
		TTLSeconds          int64      `json:"ttlSeconds"`
		RemainingTTLSeconds int64      `json:"remainingTtlSeconds"`
		ExpiresAt           *time.Time `json:"expiresAt"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&sessResp); err != nil {
		t.Fatalf("decode session response: %v", err)
	}
	if sessResp.Summary != "Earlier covered OAuth2 tokens." || sessResp.Count != 1 {
		t.Fatalf("unexpected session response: %+v", sessResp)
	}
	if sessResp.TTLSeconds != 86400 || sessResp.RemainingTTLSeconds != 3600 || sessResp.ExpiresAt == nil {
		t.Fatalf("expected session TTL fields, got %+v", sessResp)
	}

	req = httptest.NewRequest(http.MethodGet, "/health", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for degraded health, got %d: %s", rec.Code, rec.Body.String())
	}

	authStore.pingErr = errors.New("postgres unreachable")
	req = httptest.NewRequest(http.MethodGet, "/health", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when essential auth database is down, got %d: %s", rec.Code, rec.Body.String())
	}
	authStore.pingErr = nil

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
	h, svc, _ := newTestRouter(t, nil, nil, memStore)
	defer svc.Close(context.Background())

	cookie := registerUserCookie(t, h, "alice", "password123")

	createBody := bytes.NewBufferString(`{"text":"User builds microservices in Go","memoryType":"semantic","topics":["go"]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/alice/memories", createBody)
	req.AddCookie(cookie)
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

	// Accessing another user's memories is forbidden
	otherReq := httptest.NewRequest(http.MethodGet, "/api/v1/users/bob/memories", nil)
	otherReq.AddCookie(cookie)
	otherRec := httptest.NewRecorder()
	h.ServeHTTP(otherRec, otherReq)
	if otherRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for accessing another user's memories, got %d", otherRec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/users/alice/memories?q=Go&limit=5", nil)
	req.AddCookie(cookie)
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
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative limit, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/memories/"+created.ID, nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on delete, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/memories/bad:id", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid memory id, got %d", rec.Code)
	}
}
