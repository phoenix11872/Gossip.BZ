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
	"Gossipz.BZ/internal/memory"
	"Gossipz.BZ/internal/session"
	"Gossipz.BZ/internal/vectorstore"

	"github.com/google/uuid"
)

type AskResult struct {
	UserID            string            `json:"userId,omitempty"`
	SessionID         string            `json:"sessionId,omitempty"`
	Answer            string            `json:"answer"`
	RewrittenQuestion string            `json:"rewrittenQuestion,omitempty"`
	Sources           []vectorstore.HIT `json:"sources"`
	MemoriesUsed      []memory.Record   `json:"memoriesUsed,omitempty"`
	Cached            bool              `json:"cached"`
	CacheDistance     *float32          `json:"cacheDistance,omitempty"`
	MatchedQuestion   string            `json:"matchedQuestion,omitempty"`
	LatencyMs         float64           `json:"latencyMs"`
}

func (s *Service) Ask(ctx context.Context, userID, sessionID, question string, topK int) (AskResult, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return AskResult{}, fmt.Errorf("question is required")
	}

	userID = strings.TrimSpace(userID)
	if userID != "" {
		if err := memory.ValidateUserID(userID); err != nil {
			return AskResult{}, err
		}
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

	recalledMemories := s.recallMemories(ctx, userID, effectiveQuestion)

	queryVec, err := s.embedder.EmbedQuery(ctx, effectiveQuestion)
	if err != nil {
		return AskResult{}, fmt.Errorf("embed question: %w", err)
	}

	if s.cache != nil && len(recalledMemories) == 0 {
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
			s.scheduleMemoryExtraction(userID, sessionID, question, match.Answer)
			dist := match.Distance
			return AskResult{
				UserID:            userID,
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
		s.scheduleMemoryExtraction(userID, sessionID, question, "")
		return AskResult{
			UserID:            userID,
			SessionID:         sessionID,
			Answer:            "I couldn't find relevant information in the uploaded documents to answer your question.",
			RewrittenQuestion: rewrittenQuestion,
			Sources:           []vectorstore.HIT{},
			MemoriesUsed:      recalledMemories,
			Cached:            false,
			LatencyMs:         roundLatencyMs(time.Since(start)),
		}, nil
	}

	userPrompt := llm.BuildRAGUserPrompt(question, relevant, toPromptMemories(recalledMemories))
	gen, err := s.generator.GenerateWithHistory(ctx, llm.RAGSystemPrompt, chatHistory, userPrompt)
	if err != nil {
		return AskResult{}, fmt.Errorf("generate answer: %w", err)
	}

	llmCostMicros := s.costCalc.CalculateMicros(gen.PromptTokens, gen.CompletionTokens)

	if s.cache != nil && len(recalledMemories) == 0 {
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
	s.scheduleMemoryExtraction(userID, sessionID, question, gen.Answer)

	return AskResult{
		UserID:            userID,
		SessionID:         sessionID,
		Answer:            gen.Answer,
		RewrittenQuestion: rewrittenQuestion,
		Sources:           relevant,
		MemoriesUsed:      recalledMemories,
		Cached:            false,
		LatencyMs:         roundLatencyMs(elapsed),
	}, nil
}

func (s *Service) recallMemories(ctx context.Context, userID, query string) []memory.Record {
	if s.memories == nil || userID == "" {
		return nil
	}
	params := memory.SearchParams{
		Query:  query,
		UserID: userID,
		Limit:  s.memorySearchLimit,
	}
	if s.memoryDistanceThreshold > 0 {
		t := s.memoryDistanceThreshold
		params.DistanceThreshold = &t
	}
	recalled, err := s.memories.Search(ctx, params)
	if err != nil {
		log.Printf("search long-term memories failed for user %s (continuing without memories): %v", userID, err)
		return nil
	}
	return recalled
}

func (s *Service) scheduleMemoryExtraction(userID, sessionID, question, answer string) {
	if s.memories == nil || s.memoryExtractor == nil || userID == "" {
		return
	}

	s.bgMu.RLock()
	if s.closed {
		s.bgMu.RUnlock()
		return
	}
	select {
	case s.extractSem <- struct{}{}:
		s.extractWG.Add(1)
	default:
		s.bgMu.RUnlock()
		log.Printf("long-term memory extraction skipped for user %s: concurrency limit reached", userID)
		return
	}
	s.bgMu.RUnlock()

	go func() {
		defer func() {
			<-s.extractSem
			s.extractWG.Done()
		}()
		s.extractAndStoreMemories(userID, sessionID, question, answer)
	}()
}

func (s *Service) extractAndStoreMemories(userID, sessionID, question, answer string) {
	extractCtx, cancel := context.WithTimeout(s.bgCtx, s.memoryExtractTimeout)
	defer cancel()

	records, err := s.memoryExtractor.Extract(extractCtx, question, answer)
	if err != nil {
		log.Printf("extract long-term memories failed for user %s: %v", userID, err)
		return
	}
	if len(records) == 0 {
		return
	}

	for i := range records {
		records[i].UserID = userID
		records[i].SessionID = sessionID
	}

	if err := s.memories.Store(extractCtx, records); err != nil {
		log.Printf("store long-term memories failed for user %s: %v", userID, err)
	}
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

func toPromptMemories(records []memory.Record) []llm.MemoryContext {
	if len(records) == 0 {
		return nil
	}
	out := make([]llm.MemoryContext, 0, len(records))
	for _, r := range records {
		out = append(out, llm.MemoryContext{
			Text:       r.Text,
			MemoryType: r.MemoryType,
			Topics:     r.Topics,
		})
	}
	return out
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
