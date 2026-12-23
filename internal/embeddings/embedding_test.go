package internalEmbeddings

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/genai"
)

type fakeModelsClient struct {
	fn func(ctx context.Context, model string, contents []*genai.Content, config *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error)
}

func (f *fakeModelsClient) EmbedContent(ctx context.Context, model string, contents []*genai.Content, config *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error) {
	return f.fn(ctx, model, contents, config)
}

func TestNewGeminiEmbedderValidation(t *testing.T) {
	if _, err := NewGeminiEmbedder(nil, "gemini-embedding-001", 10, nil, 2); err == nil {
		t.Fatalf("expected error for nil genai client")
	}
	if _, err := newGeminiEmbedderWithModels(&fakeModelsClient{}, "", 10, nil, 2); err == nil {
		t.Fatalf("expected error for empty model")
	}
	emb, err := newGeminiEmbedderWithModels(&fakeModelsClient{}, "gemini-embedding-001", 0, nil, 2)
	if err != nil {
		t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
	}
	if emb.batchSize != defaultBatchSize {
		t.Fatalf("batchSize = %d, want %d", emb.batchSize, defaultBatchSize)
	}
}

func TestGeminiEmbedder_EmbedQuery(t *testing.T) {
	dim := int32(3)

	t.Run("rejects whitespace query", func(t *testing.T) {
		emb, err := newGeminiEmbedderWithModels(&fakeModelsClient{}, "gemini-embedding-001", 10, &dim, 2)
		if err != nil {
			t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
		}
		if _, err := emb.EmbedQuery(context.Background(), "   \t\n "); err == nil {
			t.Fatalf("expected error for empty query")
		}
	})

	t.Run("sends RETRIEVAL_QUERY task type and returns single vector", func(t *testing.T) {
		var gotTask string
		var gotModel string
		var gotDim *int32
		client := &fakeModelsClient{
			fn: func(_ context.Context, model string, contents []*genai.Content, cfg *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error) {
				gotModel = model
				gotTask = cfg.TaskType
				gotDim = cfg.OutputDimensionality
				if len(contents) != 1 {
					t.Fatalf("expected 1 content item, got %d", len(contents))
				}
				return &genai.EmbedContentResponse{
					Embeddings: []*genai.ContentEmbedding{{Values: []float32{0.25, 0.5, 0.75}}},
				}, nil
			},
		}
		emb, err := newGeminiEmbedderWithModels(client, "gemini-embedding-001", 10, &dim, 2)
		if err != nil {
			t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
		}
		vec, err := emb.EmbedQuery(context.Background(), "how does caching work?")
		if err != nil {
			t.Fatalf("EmbedQuery() error = %v", err)
		}
		if gotModel != "gemini-embedding-001" || gotTask != "RETRIEVAL_QUERY" || gotDim == nil || *gotDim != 3 {
			t.Fatalf("unexpected embed config: model=%q task=%q dim=%v", gotModel, gotTask, gotDim)
		}
		if len(vec) != 3 || vec[0] != 0.25 || vec[2] != 0.75 {
			t.Fatalf("unexpected query vector: %v", vec)
		}
	})

	t.Run("returns error on embedding count mismatch", func(t *testing.T) {
		client := &fakeModelsClient{
			fn: func(_ context.Context, _ string, _ []*genai.Content, _ *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error) {
				return &genai.EmbedContentResponse{Embeddings: []*genai.ContentEmbedding{}}, nil
			},
		}
		emb, err := newGeminiEmbedderWithModels(client, "gemini-embedding-001", 10, &dim, 2)
		if err != nil {
			t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
		}
		if _, err := emb.EmbedQuery(context.Background(), "hello"); err == nil {
			t.Fatalf("expected error on count mismatch")
		}
	})
}

func TestGeminiEmbedder_EmbedDocuments(t *testing.T) {
	t.Run("empty input slice returns nil without calling client", func(t *testing.T) {
		called := false
		client := &fakeModelsClient{
			fn: func(_ context.Context, _ string, _ []*genai.Content, _ *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error) {
				called = true
				return nil, nil
			},
		}
		emb, err := newGeminiEmbedderWithModels(client, "gemini-embedding-001", 2, nil, 2)
		if err != nil {
			t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
		}
		vecs, err := emb.EmbedDocuments(context.Background(), nil)
		if err != nil || vecs != nil || called {
			t.Fatalf("expected nil, nil without client call; got vecs=%v err=%v called=%v", vecs, err, called)
		}
	})

	t.Run("rejects empty chunk with index before calling client", func(t *testing.T) {
		called := false
		client := &fakeModelsClient{
			fn: func(_ context.Context, _ string, _ []*genai.Content, _ *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error) {
				called = true
				return nil, nil
			},
		}
		emb, err := newGeminiEmbedderWithModels(client, "gemini-embedding-001", 2, nil, 2)
		if err != nil {
			t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
		}
		_, err = emb.EmbedDocuments(context.Background(), []string{"first", "   ", "third"})
		if err == nil || !strings.Contains(err.Error(), "index 1") || called {
			t.Fatalf("expected index 1 validation error without client call; err=%v called=%v", err, called)
		}
	})

	t.Run("batches concurrently and preserves chunk ordering", func(t *testing.T) {
		var mu sync.Mutex
		var batchSizes []int
		client := &fakeModelsClient{
			fn: func(_ context.Context, _ string, contents []*genai.Content, cfg *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error) {
				if cfg.TaskType != "RETRIEVAL_DOCUMENT" {
					t.Errorf("TaskType = %q, want RETRIEVAL_DOCUMENT", cfg.TaskType)
				}
				mu.Lock()
				batchSizes = append(batchSizes, len(contents))
				mu.Unlock()

				embs := make([]*genai.ContentEmbedding, len(contents))
				for i, c := range contents {
					text := c.Parts[0].Text
					embs[i] = &genai.ContentEmbedding{Values: []float32{float32(len(text))}}
				}
				return &genai.EmbedContentResponse{Embeddings: embs}, nil
			},
		}
		emb, err := newGeminiEmbedderWithModels(client, "gemini-embedding-001", 2, nil, 3)
		if err != nil {
			t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
		}
		inputs := []string{"a", "bb", "ccc", "dddd", "eeeee"}
		vecs, err := emb.EmbedDocuments(context.Background(), inputs)
		if err != nil {
			t.Fatalf("EmbedDocuments() error = %v", err)
		}
		if len(vecs) != len(inputs) {
			t.Fatalf("got %d vectors, want %d", len(vecs), len(inputs))
		}
		for i, wantLen := range []float32{1, 2, 3, 4, 5} {
			if len(vecs[i]) != 1 || vecs[i][0] != wantLen {
				t.Fatalf("vecs[%d] = %v, want [%v]", i, vecs[i], wantLen)
			}
		}
		if len(batchSizes) != 3 {
			t.Fatalf("expected 3 batches for 5 inputs with batchSize=2, got %d (%v)", len(batchSizes), batchSizes)
		}
	})

	t.Run("partial batch failure cancels sibling batch and propagates error", func(t *testing.T) {
		sentinel := errors.New("quota exceeded")
		var cancelled atomic.Bool
		started := make(chan struct{}, 2)
		client := &fakeModelsClient{
			fn: func(ctx context.Context, _ string, contents []*genai.Content, _ *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error) {
				started <- struct{}{}
				if contents[0].Parts[0].Text == "fail" {
					return nil, sentinel
				}
				select {
				case <-ctx.Done():
					cancelled.Store(true)
					return nil, ctx.Err()
				case <-time.After(2 * time.Second):
					return &genai.EmbedContentResponse{
						Embeddings: []*genai.ContentEmbedding{{Values: []float32{1}}},
					}, nil
				}
			},
		}
		emb, err := newGeminiEmbedderWithModels(client, "gemini-embedding-001", 1, nil, 2)
		if err != nil {
			t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
		}
		_, err = emb.EmbedDocuments(context.Background(), []string{"slow", "fail"})
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected wrapped sentinel error, got %v", err)
		}
		if !cancelled.Load() {
			t.Fatalf("expected sibling goroutine context to be cancelled on error")
		}
	})

	t.Run("nil or empty embedding value returns error", func(t *testing.T) {
		cases := []struct {
			name string
			resp *genai.EmbedContentResponse
		}{
			{
				name: "nil embedding entry",
				resp: &genai.EmbedContentResponse{Embeddings: []*genai.ContentEmbedding{nil}},
			},
			{
				name: "empty values slice",
				resp: &genai.EmbedContentResponse{Embeddings: []*genai.ContentEmbedding{{Values: []float32{}}}},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				client := &fakeModelsClient{
					fn: func(_ context.Context, _ string, _ []*genai.Content, _ *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error) {
						return tc.resp, nil
					},
				}
				emb, err := newGeminiEmbedderWithModels(client, "gemini-embedding-001", 2, nil, 2)
				if err != nil {
					t.Fatalf("newGeminiEmbedderWithModels() error = %v", err)
				}
				if _, err := emb.EmbedDocuments(context.Background(), []string{"chunk"}); err == nil {
					t.Fatalf("expected error for %s", tc.name)
				}
			})
		}
	})
}
