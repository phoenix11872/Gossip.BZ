package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Gossipz.BZ/handlers"
	chunking "Gossipz.BZ/internal/Chunking"
	docs "Gossipz.BZ/internal/Documents"
	ingest_service "Gossipz.BZ/internal/Service"
	"Gossipz.BZ/internal/auth"
	"Gossipz.BZ/internal/cache"
	"Gossipz.BZ/router"
)

type uploadStubChunker struct {
	err error
}

func (u *uploadStubChunker) Chunk(_ context.Context, doc docs.Document) ([]chunking.Chunk, error) {
	if u.err != nil {
		return nil, u.err
	}
	return []chunking.Chunk{
		{
			DocumentUid:    doc.DocumentUid,
			FileName:       doc.FileName,
			SectionHeading: "Intro",
			Text:           doc.Content,
			Index:          0,
		},
	}, nil
}

func (u *uploadStubChunker) Name() string { return "upload-stub" }

type uploadStubEmbedder struct{}

func (u *uploadStubEmbedder) EmbedDocuments(_ context.Context, chunks []string) ([][]float32, error) {
	out := make([][]float32, len(chunks))
	for i := range chunks {
		out[i] = []float32{0.1, 0.2, 0.3}
	}
	return out, nil
}

func (u *uploadStubEmbedder) EmbedQuery(_ context.Context, _ string) ([]float32, error) {
	return []float32{0.1, 0.2, 0.3}, nil
}

type stubMetricsStore struct {
	snapshot cache.MetricsSnapshot
	err      error
}

func (s *stubMetricsStore) RecordHit(_ context.Context, _ time.Duration, _, _, _ int64) error {
	return nil
}
func (s *stubMetricsStore) RecordMiss(_ context.Context, _ time.Duration, _ int64) error {
	return nil
}
func (s *stubMetricsStore) Snapshot(_ context.Context) (cache.MetricsSnapshot, error) {
	if s.err != nil {
		return cache.MetricsSnapshot{}, s.err
	}
	return s.snapshot, nil
}

type failingAuthLookupStore struct {
	*inMemoryAuthStore
	lookupErr error
}

func (f *failingAuthLookupStore) GetUserBySessionHash(ctx context.Context, tokenHash string, now time.Time) (auth.User, error) {
	if f.lookupErr != nil {
		return auth.User{}, f.lookupErr
	}
	return f.inMemoryAuthStore.GetUserBySessionHash(ctx, tokenHash, now)
}

func buildMultipartFile(t *testing.T, fieldName, fileName string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("CreateFormFile() error = %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("part.Write() error = %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer.Close() error = %v", err)
	}
	return &body, writer.FormDataContentType()
}

func TestUploadDocumentContract(t *testing.T) {
	chunker := &uploadStubChunker{}
	svc, err := ingest_service.New(
		chunker,
		&uploadStubEmbedder{},
		&stubVectorStore{},
		&stubGenerator{},
		nil,
		nil,
		cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		ingest_service.SessionOptions{},
		ingest_service.MemoryOptions{},
		ingest_service.HybridOptions{},
		ingest_service.ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("ingest_service.New() error = %v", err)
	}
	defer svc.Close(context.Background())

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
	cookie := registerUserCookie(t, h, "uploader", "password123")

	t.Run("valid multipart upload sanitizes path traversal filename", func(t *testing.T) {
		body, ct := buildMultipartFile(t, "file", "../../etc/notes.md", []byte("# Notes\nHello world"))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/documents", body)
		req.Header.Set("Content-Type", ct)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
		}
		var res ingest_service.IngestResult
		if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
			t.Fatalf("decode IngestResult: %v", err)
		}
		if res.FileName != "notes.md" || res.ChunkCount != 1 || res.DocumentUid == "" {
			t.Fatalf("unexpected upload result: %+v", res)
		}
	})

	t.Run("missing file field returns 400", func(t *testing.T) {
		body, ct := buildMultipartFile(t, "wrong_field", "doc.md", []byte("# Content"))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/documents", body)
		req.Header.Set("Content-Type", ct)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("malformed multipart body returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/documents", strings.NewReader("not-multipart"))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=broken")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ingestion failure returns 422", func(t *testing.T) {
		body, ct := buildMultipartFile(t, "file", "empty.md", []byte("   \n\t  "))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/documents", body)
		req.Header.Set("Content-Type", ct)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 Unprocessable Entity, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}

func TestAskQuestionBodyContract(t *testing.T) {
	h, svc, _ := newTestRouter(t, nil, nil, nil)
	defer svc.Close(context.Background())
	cookie := registerUserCookie(t, h, "asker", "password123")

	cases := []struct {
		name string
		body string
	}{
		{
			name: "unknown json field rejected",
			body: `{"question":"hello","extraField":true}`,
		},
		{
			name: "empty question rejected",
			body: `{"question":"   "}`,
		},
		{
			name: "oversized body over 64KB rejected",
			body: `{"question":"` + strings.Repeat("a", (64<<10)+100) + `"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/ask", strings.NewReader(tc.body))
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestMetricsEndpointContract(t *testing.T) {
	metricsStore := &stubMetricsStore{
		snapshot: cache.MetricsSnapshot{
			Hits:                12,
			Misses:              4,
			TotalRequests:       16,
			HitRate:             0.75,
			SimilarityThreshold: 0.15,
		},
	}
	svc, err := ingest_service.New(
		&stubChunker{},
		&stubEmbedder{},
		&stubVectorStore{},
		&stubGenerator{},
		nil,
		metricsStore,
		cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		ingest_service.SessionOptions{},
		ingest_service.MemoryOptions{},
		ingest_service.HybridOptions{},
		ingest_service.ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("ingest_service.New() error = %v", err)
	}
	defer svc.Close(context.Background())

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
	cookie := registerUserCookie(t, h, "observer", "password123")

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}
	var snap cache.MetricsSnapshot
	if err := json.NewDecoder(rec.Body).Decode(&snap); err != nil {
		t.Fatalf("decode metrics snapshot: %v", err)
	}
	if snap.Hits != 12 || snap.Misses != 4 || snap.TotalRequests != 16 {
		t.Fatalf("unexpected metrics snapshot: %+v", snap)
	}

	metricsStore.err = errors.New("redis metrics down")
	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 Internal Server Error, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAuthMiddlewareDegradationCookiesAndHealth(t *testing.T) {
	baseStore := newInMemoryAuthStore()
	authStore := &failingAuthLookupStore{inMemoryAuthStore: baseStore}
	authSvc, err := auth.NewService(authStore, time.Hour)
	if err != nil {
		t.Fatalf("auth.NewService() error = %v", err)
	}
	svc, err := ingest_service.New(
		&stubChunker{},
		&stubEmbedder{},
		&stubVectorStore{},
		&stubGenerator{},
		nil,
		nil,
		cache.CostCalculator{},
		5, 10, 0.75, 0.15,
		ingest_service.SessionOptions{},
		ingest_service.MemoryOptions{},
		ingest_service.HybridOptions{},
		ingest_service.ResilienceOptions{},
	)
	if err != nil {
		t.Fatalf("ingest_service.New() error = %v", err)
	}
	defer svc.Close(context.Background())

	h, err := router.ServerRoutes(svc, authSvc, router.Options{
		ClientURL: "http://localhost:3000",
		Cookie:    handlers.CookieConfig{Name: "gossipz_session", Secure: true},
	})
	if err != nil {
		t.Fatalf("router.ServerRoutes() error = %v", err)
	}

	regPayload := `{"username":"secuser","password":"password123"}`
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(regPayload))
	regRec := httptest.NewRecorder()
	h.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", regRec.Code, regRec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range regRec.Result().Cookies() {
		if c.Name == "gossipz_session" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || !sessionCookie.Secure || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" {
		t.Fatalf("unexpected cookie attributes: %+v", sessionCookie)
	}

	invalidReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	invalidReq.AddCookie(&http.Cookie{Name: "gossipz_session", Value: "bogus-token"})
	invalidRec := httptest.NewRecorder()
	h.ServeHTTP(invalidRec, invalidReq)
	if invalidRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized for invalid token, got %d", invalidRec.Code)
	}
	cleared := false
	for _, c := range invalidRec.Result().Cookies() {
		if c.Name == "gossipz_session" && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("expected invalid token response to clear session cookie")
	}

	authStore.lookupErr = errors.New("postgres connection refused")
	outageReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	outageReq.AddCookie(sessionCookie)
	outageRec := httptest.NewRecorder()
	h.ServeHTTP(outageRec, outageReq)
	if outageRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 Service Unavailable during auth DB outage, got %d", outageRec.Code)
	}
	for _, c := range outageRec.Result().Cookies() {
		if c.Name == "gossipz_session" && c.MaxAge < 0 {
			t.Fatalf("expected 503 outage not to clear valid user cookie")
		}
	}

	authStore.pingErr = errors.New("postgres down")
	healthReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	healthRec := httptest.NewRecorder()
	h.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 from /health when auth database ping fails, got %d: %s", healthRec.Code, healthRec.Body.String())
	}
	var report ingest_service.HealthReport
	if err := json.NewDecoder(healthRec.Body).Decode(&report); err != nil {
		t.Fatalf("decode HealthReport: %v", err)
	}
	if report.Status != "unhealthy" || report.Components["authDatabase"].Status != "unhealthy" {
		t.Fatalf("unexpected health report: %+v", report)
	}
}
