package memory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewAgentMemoryClient_Validation(t *testing.T) {
	if _, err := NewAgentMemoryClient("", "ns", time.Second); err == nil {
		t.Fatalf("expected error for empty base URL")
	}
	if _, err := NewAgentMemoryClient("ftp://localhost:8000", "ns", time.Second); err == nil {
		t.Fatalf("expected error for unsupported scheme")
	}
	if _, err := NewAgentMemoryClient("not-a-url", "ns", time.Second); err == nil {
		t.Fatalf("expected error for malformed URL")
	}

	client, err := NewAgentMemoryClient("http://localhost:8000/", "", 0)
	if err != nil {
		t.Fatalf("NewAgentMemoryClient() error = %v", err)
	}
	defer client.Close()

	if client.baseURL != "http://localhost:8000" {
		t.Fatalf("expected trailing slash trimmed, got %q", client.baseURL)
	}
	if client.namespace != defaultNamespace {
		t.Fatalf("expected default namespace %q, got %q", defaultNamespace, client.namespace)
	}
	if client.httpClient.Timeout != defaultHTTPTimeout {
		t.Fatalf("expected default timeout %v, got %v", defaultHTTPTimeout, client.httpClient.Timeout)
	}
}

func TestAgentMemoryClient_Health(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/health" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"now": 1733550000}`))
	}))
	defer srv.Close()

	client, err := NewAgentMemoryClient(srv.URL, "gossipz", 2*time.Second)
	if err != nil {
		t.Fatalf("NewAgentMemoryClient() error = %v", err)
	}
	defer client.Close()

	if err := client.Health(context.Background()); err != nil {
		t.Fatalf("Health() error = %v", err)
	}
}

func TestAgentMemoryClient_StoreAndPayloadShape(t *testing.T) {
	var captured createMemoryRequestPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/long-term-memory/" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Errorf("decode body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	client, err := NewAgentMemoryClient(srv.URL, "gossipz", 2*time.Second)
	if err != nil {
		t.Fatalf("NewAgentMemoryClient() error = %v", err)
	}
	defer client.Close()

	err = client.Store(context.Background(), []Record{
		{
			Text:       "User is working on the payments microservice in Go",
			UserID:     "alice",
			SessionID:  "sess-1",
			MemoryType: "semantic",
			Topics:     []string{"payments, go", "payments go", "  microservices "},
			Entities:   []string{"Go", "payments"},
		},
		{
			Text: "   ",
		},
	})
	if err != nil {
		t.Fatalf("Store() error = %v", err)
	}

	if !captured.Deduplicate {
		t.Fatalf("expected deduplicate=true")
	}
	if len(captured.Memories) != 1 {
		t.Fatalf("expected 1 stored memory, got %d", len(captured.Memories))
	}
	m := captured.Memories[0]
	if m.ID == "" {
		t.Fatalf("expected auto-generated UUID id")
	}
	if m.UserID != "alice" || m.SessionID != "sess-1" || m.Namespace != "gossipz" {
		t.Fatalf("unexpected identity fields: %+v", m)
	}
	if m.DiscreteMemoryExtracted != "t" {
		t.Fatalf("expected discrete_memory_extracted='t', got %q", m.DiscreteMemoryExtracted)
	}
	for _, topic := range m.Topics {
		if strings.Contains(topic, ",") {
			t.Fatalf("expected commas stripped from topic tag, got %q", topic)
		}
	}
}

func TestAgentMemoryClient_Search(t *testing.T) {
	var captured searchRequestPayload
	created := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	dist := float32(0.19)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/long-term-memory/search" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Errorf("decode body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(searchResponsePayload{
			Total: 1,
			Memories: []apiMemoryRecord{
				{
					ID:         "mem-1",
					Text:       "User is working on the payments microservice in Go",
					UserID:     "alice",
					SessionID:  "sess-1",
					Namespace:  "gossipz",
					MemoryType: "semantic",
					Topics:     []string{"go", "payments"},
					Entities:   []string{"Go"},
					Dist:       &dist,
					CreatedAt:  &created,
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewAgentMemoryClient(srv.URL, "gossipz", 2*time.Second)
	if err != nil {
		t.Fatalf("NewAgentMemoryClient() error = %v", err)
	}
	defer client.Close()

	threshold := float32(0.45)
	records, err := client.Search(context.Background(), SearchParams{
		Query:             "How do I verify auth tokens?",
		UserID:            "alice",
		Limit:             4,
		DistanceThreshold: &threshold,
	})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}

	if captured.Text == nil || *captured.Text != "How do I verify auth tokens?" {
		t.Fatalf("unexpected search text: %v", captured.Text)
	}
	if captured.UserID == nil || captured.UserID.Eq != "alice" {
		t.Fatalf("expected user_id eq filter 'alice', got %+v", captured.UserID)
	}
	if captured.Namespace == nil || captured.Namespace.Eq != "gossipz" {
		t.Fatalf("expected namespace eq filter 'gossipz', got %+v", captured.Namespace)
	}
	if captured.Limit != 4 || captured.DistanceThreshold == nil || *captured.DistanceThreshold != 0.45 {
		t.Fatalf("unexpected limit/threshold: %+v", captured)
	}

	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if records[0].ID != "mem-1" || records[0].Distance == nil || *records[0].Distance != dist {
		t.Fatalf("unexpected record: %+v", records[0])
	}
}

func TestAgentMemoryClient_Delete(t *testing.T) {
	var gotIDs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/v1/long-term-memory" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotIDs = r.URL.Query()["memory_ids"]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	client, err := NewAgentMemoryClient(srv.URL, "gossipz", 2*time.Second)
	if err != nil {
		t.Fatalf("NewAgentMemoryClient() error = %v", err)
	}
	defer client.Close()

	if err := client.Delete(context.Background(), []string{"mem-1", "mem-2"}); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if len(gotIDs) != 2 || gotIDs[0] != "mem-1" || gotIDs[1] != "mem-2" {
		t.Fatalf("unexpected deleted memory_ids: %v", gotIDs)
	}

	if err := client.Delete(context.Background(), []string{"bad:id"}); !errors.Is(err, ErrInvalidMemoryID) {
		t.Fatalf("expected ErrInvalidMemoryID, got %v", err)
	}
}

func TestAgentMemoryClient_ErrorHandlingAndTimeout(t *testing.T) {
	t.Run("non-2xx status", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"detail":"redis unavailable"}`))
		}))
		defer srv.Close()

		client, _ := NewAgentMemoryClient(srv.URL, "gossipz", 2*time.Second)
		defer client.Close()

		_, err := client.Search(context.Background(), SearchParams{UserID: "alice", Query: "test"})
		if err == nil || !strings.Contains(err.Error(), "status 500") {
			t.Fatalf("expected 500 error, got %v", err)
		}
	})

	t.Run("malformed json", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{not-json`))
		}))
		defer srv.Close()

		client, _ := NewAgentMemoryClient(srv.URL, "gossipz", 2*time.Second)
		defer client.Close()

		_, err := client.Search(context.Background(), SearchParams{UserID: "alice", Query: "test"})
		if err == nil || !strings.Contains(err.Error(), "decode response") {
			t.Fatalf("expected decode error, got %v", err)
		}
	})

	t.Run("context timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(500 * time.Millisecond):
				w.WriteHeader(http.StatusOK)
			case <-r.Context().Done():
			}
		}))
		defer srv.Close()

		client, _ := NewAgentMemoryClient(srv.URL, "gossipz", 2*time.Second)
		defer client.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()

		if err := client.Health(ctx); err == nil {
			t.Fatalf("expected timeout error, got nil")
		}
	})

	t.Run("invalid user id rejected before network call", func(t *testing.T) {
		client, _ := NewAgentMemoryClient("http://127.0.0.1:1", "gossipz", time.Second)
		defer client.Close()

		if _, err := client.Search(context.Background(), SearchParams{UserID: "bad:user"}); !errors.Is(err, ErrInvalidUserID) {
			t.Fatalf("expected ErrInvalidUserID, got %v", err)
		}
	})
}
