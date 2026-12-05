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
	"Gossipz.BZ/internal/session"
	"Gossipz.BZ/internal/vectorstore"

	"github.com/google/uuid"
)

type AskResult struct {
	SessionID         string            `json:"sessionId,omitempty"`
	Answer            string            `json:"answer"`
	RewrittenQuestion string            `json:"rewrittenQuestion,omitempty"`
	Sources           []vectorstore.HIT `json:"sources"`
	Cached            bool              `json:"cached"`
	CacheDistance     *float32          `json:"cacheDistance,omitempty"`
	MatchedQuestion   string            `json:"matchedQuestion,omitempty"`
	LatencyMs         float64           `json:"latencyMs"`
}

func (s *Service) Ask(ctx context.Context, sessionID, question string, topK int) (AskResult, error) {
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

	sessionID = strings.TrimSpace(sessionID)
	var history []session.Message
	if s.sessions != nil {
		if sessionID == "" {
			sessionID = uuid.NewString()
		} else if err := session.ValidateSessionID(sessionID); err != nil {
			return AskResult{}, err
		}

		var err error
		history, err = s.sessions.GetHistory(ctx, sessionID, s.sessionHistoryLimit)
		if err != nil {
			log.Printf("load session history failed (continuing statelessly): %v", err)
			history = nil
		}
	}

	chatHistory := toChatMessages(history)
	effectiveQuestion := question
	rewrittenQuestion := ""
	if len(chatHistory) > 0 {
		if rewritten := s.rewriteQuestion(ctx, question, chatHistory); rewritten != "" {
			effectiveQuestion = rewritten
			if rewritten != question {
				rewrittenQuestion = rewritten
			}
		}
	}

	queryVec, err := s.embedder.EmbedQuery(ctx, effectiveQuestion)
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
			s.appendSessionTurn(ctx, sessionID, question, match.Answer)
			dist := match.Distance
			return AskResult{
				SessionID:         sessionID,
				Answer:            match.Answer,
				RewrittenQuestion: rewrittenQuestion,
				Sources:           match.Sources,
				Cached:            true,
				CacheDistance:     &dist,
				MatchedQuestion:   match.Question,
				LatencyMs:         roundLatencyMs(elapsed),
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
			SessionID:         sessionID,
			Answer:            "I couldn't find relevant information in the uploaded documents to answer your question.",
			RewrittenQuestion: rewrittenQuestion,
			Sources:           []vectorstore.HIT{},
			Cached:            false,
			LatencyMs:         roundLatencyMs(time.Since(start)),
		}, nil
	}

	userPrompt := llm.BuildRAGUserPrompt(question, relevant)
	gen, err := s.generator.GenerateWithHistory(ctx, llm.RAGSystemPrompt, chatHistory, userPrompt)
	if err != nil {
		return AskResult{}, fmt.Errorf("generate answer: %w", err)
	}

	llmCostMicros := s.costCalc.CalculateMicros(gen.PromptTokens, gen.CompletionTokens)

	if s.cache != nil {
		if err := s.cache.Put(ctx, cache.Entry{
			Question:         effectiveQuestion,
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

	s.appendSessionTurn(ctx, sessionID, question, gen.Answer)

	return AskResult{
		SessionID:         sessionID,
		Answer:            gen.Answer,
		RewrittenQuestion: rewrittenQuestion,
		Sources:           relevant,
		Cached:            false,
		LatencyMs:         roundLatencyMs(elapsed),
	}, nil
}

func (s *Service) rewriteQuestion(ctx context.Context, question string, history []llm.ChatMessage) string {
	prompt := llm.BuildRewriteUserPrompt(question, history)
	res, err := s.generator.Generate(ctx, llm.RewriteSystemPrompt, prompt)
	if err != nil {
		log.Printf("query rewrite failed (falling back to original question): %v", err)
		return ""
	}
	return strings.TrimSpace(res.Answer)
}

func (s *Service) appendSessionTurn(ctx context.Context, sessionID, question, answer string) {
	if s.sessions == nil || sessionID == "" {
		return
	}
	now := time.Now().UTC()
	if err := s.sessions.Append(ctx, sessionID,
		session.Message{Role: session.RoleUser, Content: question, Timestamp: now},
		session.Message{Role: session.RoleAssistant, Content: answer, Timestamp: now},
	); err != nil {
		log.Printf("append session history failed for %s: %v", sessionID, err)
	}
}

func toChatMessages(history []session.Message) []llm.ChatMessage {
	if len(history) == 0 {
		return nil
	}
	msgs := make([]llm.ChatMessage, 0, len(history))
	for _, m := range history {
		msgs = append(msgs, llm.ChatMessage{
			Role:    m.Role,
			Content: m.Content,
		})
	}
	return msgs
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