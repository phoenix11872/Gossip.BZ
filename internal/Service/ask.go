package ingest_service

import (
	"context"
	"fmt"
	"strings"

	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/vectorstore"
)

type AskResult struct {
	Answer  string            `json:"answer"`
	Sources []vectorstore.HIT `json:"sources"`
}

func (s *Service) Ask(ctx context.Context, question string, topK int) (AskResult, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return AskResult{}, fmt.Errorf("question is required")
	}

	k := topK
	if k <= 0 {
		k = s.defaultTopK
	}
	if k > s.maxTopK {
		k = s.maxTopK
	}

	queryVec, err := s.embedder.EmbedQuery(ctx, question)
	if err != nil {
		return AskResult{}, fmt.Errorf("embed question: %w", err)
	}

	hits, err := s.store.Search(ctx, queryVec, k)
	if err != nil {
		return AskResult{}, fmt.Errorf("search vector store: %w", err)
	}

	relevant := filterHits(hits, s.maxDistance)
	if len(relevant) == 0 {
		return AskResult{
			Answer:  "I couldn't find relevant information in the uploaded documents to answer your question.",
			Sources: []vectorstore.HIT{},
		}, nil
	}

	userPrompt := llm.BuildRAGUserPrompt(question, relevant)
	answer, err := s.generator.Generate(ctx, llm.RAGSystemPrompt, userPrompt)
	if err != nil {
		return AskResult{}, fmt.Errorf("generate answer: %w", err)
	}

	return AskResult{
		Answer:  answer,
		Sources: relevant,
	}, nil
}

func filterHits(hits []vectorstore.HIT, maxDistance float32) []vectorstore.HIT {
	if maxDistance <= 0 {
		return hits
	}
	filtered := make([]vectorstore.HIT, 0, len(hits))
	for _, h := range hits {
		if h.Distance <= maxDistance {
			filtered = append(filtered, h)
		}
	}
	return filtered
}