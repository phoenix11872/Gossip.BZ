package ingest_service

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"Gossipz.BZ/internal/cache"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/vectorstore"
)

type AskResult struct {
	Answer          string            `json:"answer"`
	Sources         []vectorstore.HIT `json:"sources"`
	Cached          bool              `json:"cached"`
	CacheDistance   *float32          `json:"cacheDistance,omitempty"`
	MatchedQuestion string            `json:"matchedQuestion,omitempty"`
	LatencyMs       float64           `json:"latencyMs"`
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

	start := time.Now()

	queryVec, err := s.embedder.EmbedQuery(ctx, question)
	if err != nil {
		return AskResult{}, fmt.Errorf("embed question: %w", err)
	}

	if s.cache != nil {
		match, err := s.cache.Lookup(ctx, queryVec, s.cacheThreshold)
		if err != nil {
			log.Printf("semantic cache lookup failed (falling back to RAG): %v", err)
		} else if match != nil {
			elapsed := time.Since(start)
			savedCostMicros := match.LLMCostMicros
			if savedCostMicros <= 0 {
				savedCostMicros = s.costCalc.FallbackMicros()
			}
			if s.metrics != nil {
				if err := s.metrics.RecordHit(ctx, elapsed, savedCostMicros, match.PromptTokens, match.CompletionTokens); err != nil {
					log.Printf("record cache hit metrics failed: %v", err)
				}
			}
			dist := match.Distance
			return AskResult{
				Answer:          match.Answer,
				Sources:         match.Sources,
				Cached:          true,
				CacheDistance:   &dist,
				MatchedQuestion: match.Question,
				LatencyMs:       roundLatencyMs(elapsed),
			}, nil
		}
	}

	hits, err := s.store.Search(ctx, queryVec, k)
	if err != nil {
		return AskResult{}, fmt.Errorf("search vector store: %w", err)
	}

	relevant := filterHits(hits, s.maxDistance)
	if len(relevant) == 0 {
		return AskResult{
			Answer:    "I couldn't find relevant information in the uploaded documents to answer your question.",
			Sources:   []vectorstore.HIT{},
			Cached:    false,
			LatencyMs: roundLatencyMs(time.Since(start)),
		}, nil
	}

	userPrompt := llm.BuildRAGUserPrompt(question, relevant)
	gen, err := s.generator.Generate(ctx, llm.RAGSystemPrompt, userPrompt)
	if err != nil {
		return AskResult{}, fmt.Errorf("generate answer: %w", err)
	}

	llmCostMicros := s.costCalc.CalculateMicros(gen.PromptTokens, gen.CompletionTokens)

	if s.cache != nil {
		if err := s.cache.Put(ctx, cache.Entry{
			Question:         question,
			Answer:           gen.Answer,
			Sources:          relevant,
			Vector:           queryVec,
			PromptTokens:     gen.PromptTokens,
			CompletionTokens: gen.CompletionTokens,
			LLMCostMicros:    llmCostMicros,
		}); err != nil {
			log.Printf("semantic cache put failed: %v", err)
		}
	}

	elapsed := time.Since(start)
	if s.metrics != nil {
		if err := s.metrics.RecordMiss(ctx, elapsed, llmCostMicros); err != nil {
			log.Printf("record cache miss metrics failed: %v", err)
		}
	}

	return AskResult{
		Answer:    gen.Answer,
		Sources:   relevant,
		Cached:    false,
		LatencyMs: roundLatencyMs(elapsed),
	}, nil
}

func roundLatencyMs(d time.Duration) float64 {
	return math.Round(float64(d.Microseconds())/10.0) / 100.0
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