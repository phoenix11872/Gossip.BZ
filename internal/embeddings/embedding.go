package internalEmbeddings

import (
	"context"
	"fmt"

	"google.golang.org/genai"
)

const defaultBatchSize = 100

type Embedder interface {
	EmbedDocuments(ctx context.Context, chunks []string) ([][]float32, error)
	EmbedQuery(ctx context.Context, query string) ([]float32, error)
}

type embedContentClient interface {
	EmbedContent(ctx context.Context, model string, contents []*genai.Content, config *genai.EmbedContentConfig) (*genai.EmbedContentResponse, error)
}

type GeminiEmbedder struct {
	models      embedContentClient
	model       string
	batchSize   int
	outputDim   *int32
	concurrency int
}

func NewGeminiEmbedder(client *genai.Client, model string, batchSize int, outputDim *int32, concurrency int) (*GeminiEmbedder, error) {
	if client == nil {
		return nil, fmt.Errorf("genai client is required")
	}
	return newGeminiEmbedderWithModels(client.Models, model, batchSize, outputDim, concurrency)
}

func newGeminiEmbedderWithModels(models embedContentClient, model string, batchSize int, outputDim *int32, concurrency int) (*GeminiEmbedder, error) {
	if models == nil {
		return nil, fmt.Errorf("genai client is required")
	}
	if model == "" {
		return nil, fmt.Errorf("embediing model is required")
	}
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}

	return &GeminiEmbedder{
		models:      models,
		model:       model,
		batchSize:   batchSize,
		outputDim:   outputDim,
		concurrency: concurrency,
	}, nil
}