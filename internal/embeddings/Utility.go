package internalEmbeddings

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/sync/errgroup"
	"google.golang.org/genai"
)

func (e *GeminiEmbedder)EmbedDocuments(
ctx context.Context,
chunks []string)([][]float32, error){
	return e.embedBatch(ctx, "RETRIEVAL_DOCUMENT", chunks)
}

func (e *GeminiEmbedder)EmbedQuery(ctx context.Context, query string)([]float32, error){
	if strings.TrimSpace(query) == ""{
		return nil, fmt.Errorf("query is empty")
	}
	vecs, err:= e.embedBatch(ctx, "RETRIEVAL_QUERY",[]string{query})
	if err!=nil{
		return nil, err
	}
	if len(vecs)!=1{
		return nil, fmt.Errorf("Expecpected 1 embeddings")
	}
	return vecs[0], nil
}


func (e *GeminiEmbedder) embedBatch(ctx context.Context, taskType string, inputs []string) ([][]float32, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	for i, text := range inputs {
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("chunk at index %d is empty", i)
		}
	}


	results := make([][]float32, len(inputs))
	cfg := &genai.EmbedContentConfig{
		TaskType:             taskType,
		OutputDimensionality: e.outputDim,
	}

	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(e.concurrency) 

	for start := 0; start < len(inputs); start += e.batchSize {
		end := min(start+e.batchSize, len(inputs))

		g.Go(func() error {
			contents := make([]*genai.Content, 0, end-start)
			for _, text := range inputs[start:end] {
				contents = append(contents, genai.NewContentFromText(text, genai.RoleUser))
			}

			resp, err := e.client.Models.EmbedContent(ctx, e.model, contents, cfg)
			if err != nil {
				return fmt.Errorf("embed batch [%d:%d]: %w", start, end, err)
			}
			if len(resp.Embeddings) != len(contents) {
				return fmt.Errorf("embed batch [%d:%d]: got %d embeddings for %d inputs",
					start, end, len(resp.Embeddings), len(contents))
			}
			for i, emb := range resp.Embeddings {
				if emb == nil || len(emb.Values) == 0 {
					return fmt.Errorf("empty embedding returned at index %d", start+i)
				}
				results[start+i] = emb.Values
			}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return results, nil
}