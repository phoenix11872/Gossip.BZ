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
	UserID                 string            `json:"userId,omitempty"`
	SessionID              string            `json:"sessionId,omitempty"`
	Answer                 string            `json:"answer"`
	RewrittenQuestion      string            `json:"rewrittenQuestion,omitempty"`
	Sources                []vectorstore.HIT `json:"sources"`
	AppliedFilters         *AppliedFilters   `json:"appliedFilters,omitempty"`
	MemoriesUsed           []memory.Record   `json:"memoriesUsed,omitempty"`
	ConversationSummarized bool              `json:"conversationSummarized,omitempty"`
	Cached                 bool              `json:"cached"`
	CacheDistance          *float32          `json:"cacheDistance,omitempty"`
	MatchedQuestion        string            `json:"matchedQuestion,omitempty"`
	Degraded               []string          `json:"degraded,omitempty"`
	LatencyMs              float64           `json:"latencyMs"`
}

func (s *Service) Ask(ctx context.Context, userID, sessionID, question string, topK int, filters *AskFilter) (AskResult, error) {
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
	degraded := newDegradedTracker()

	sessionID = strings.TrimSpace(sessionID)
	var sessionState session.SessionState
	if s.sessions != nil {
		if sessionID == "" {
			sessionID = uuid.NewString()
		} else if err := session.ValidateSessionID(sessionID); err != nil {
			return AskResult{}, err
		}
		sessionState = s.loadSessionState(ctx, sessionID, degraded)
	}

	conversationSummary := sessionState.Summary
	chatHistory := toChatMessages(sessionState.Messages)
	summarized := false

	if len(chatHistory) > s.sessionRecentMessages && llm.EstimateHistoryTokens("", chatHistory) > s.sessionSummaryTokenThreshold {
		conversationSummary, chatHistory, summarized = s.compactSessionHistory(ctx, sessionID, conversationSummary, chatHistory, degraded)
	} else if len(chatHistory) > s.sessionHistoryLimit {
		chatHistory = chatHistory[len(chatHistory)-s.sessionHistoryLimit:]
	}

	effectiveQuestion := question
	rewrittenQuestion := ""
	if len(chatHistory) > 0 || conversationSummary != "" {
		if rewritten := s.rewriteQuestion(ctx, question, conversationSummary, chatHistory, degraded); rewritten != "" {
			effectiveQuestion = rewritten
			if rewritten != question {
				rewrittenQuestion = rewritten
			}
		}
	}

	recalledMemories := s.recallMemories(ctx, userID, effectiveQuestion, degraded)

	plan := s.resolveHybridPlan(ctx, effectiveQuestion, filters, recalledMemories, degraded)

	queryVec, err := s.embedder.EmbedQuery(ctx, effectiveQuestion)
	if err != nil {
		return AskResult{}, fmt.Errorf("embed question: %w", err)
	}

	filterKey := plan.hardFilter.CanonicalKey()
	if s.cache != nil && len(recalledMemories) == 0 {
		match := s.lookupSemanticCache(ctx, queryVec, filterKey, degraded)
		if match != nil {
			cachedAnswer, cachedSources := llm.ResolveGroundedResponse(match.Answer, match.Sources)
			elapsed := time.Since(start)
			savedCostMicros := match.LLMCostMicros
			if savedCostMicros <= 0 {
				savedCostMicros = s.costCalc.FallbackMicros()
			}
			s.recordCacheHit(ctx, elapsed, savedCostMicros, match.PromptTokens, match.CompletionTokens, degraded)
			s.appendSessionTurn(ctx, sessionID, question, cachedAnswer, degraded)
			s.scheduleMemoryExtraction(userID, sessionID, question, cachedAnswer)
			dist := match.Distance

			var applied *AppliedFilters
			if !plan.hardFilter.IsEmpty() {
				applied = &AppliedFilters{
					DocumentUid:   plan.hardFilter.DocumentUid,
					FileName:      plan.hardFilter.FileName,
					FileNameTerms: plan.hardFilter.FileNameTerms,
					SectionTerms:  plan.hardFilter.SectionTerms,
					Source:        plan.source,
				}
			}
			return AskResult{
				UserID:                 userID,
				SessionID:              sessionID,
				Answer:                 cachedAnswer,
				RewrittenQuestion:      rewrittenQuestion,
				Sources:                cachedSources,
				AppliedFilters:         applied,
				ConversationSummarized: summarized,
				Cached:                 true,
				CacheDistance:          &dist,
				MatchedQuestion:        match.Question,
				Degraded:               degraded.list(),
				LatencyMs:              roundLatencyMs(elapsed),
			}, nil
		}
	}

	relevant, appliedFilters, err := s.executeHybridSearch(ctx, queryVec, k, plan)
	if err != nil {
		return AskResult{}, err
	}

	if len(relevant) == 0 {
		s.scheduleMemoryExtraction(userID, sessionID, question, "")
		return AskResult{
			UserID:                 userID,
			SessionID:              sessionID,
			Answer:                 llm.DefaultNoInfoAnswer,
			RewrittenQuestion:      rewrittenQuestion,
			Sources:                []vectorstore.HIT{},
			AppliedFilters:         appliedFilters,
			MemoriesUsed:           recalledMemories,
			ConversationSummarized: summarized,
			Cached:                 false,
			Degraded:               degraded.list(),
			LatencyMs:              roundLatencyMs(time.Since(start)),
		}, nil
	}

	userPrompt := llm.BuildRAGUserPrompt(question, relevant, toPromptMemories(recalledMemories), conversationSummary)
	gen, err := s.generator.GenerateWithHistory(ctx, llm.RAGSystemPrompt, chatHistory, userPrompt)
	if err != nil {
		return AskResult{}, fmt.Errorf("generate answer: %w", err)
	}

	answer, usedSources := llm.ResolveGroundedResponse(gen.Answer, relevant)

	llmCostMicros := s.costCalc.CalculateMicros(gen.PromptTokens, gen.CompletionTokens)

	fallbackUsed := appliedFilters != nil && appliedFilters.FallbackUnfiltered
	if s.cache != nil && len(recalledMemories) == 0 && !fallbackUsed {
		s.putSemanticCache(ctx, cache.Entry{
			Question:         effectiveQuestion,
			Answer:           answer,
			Sources:          usedSources,
			Vector:           queryVec,
			FilterKey:        filterKey,
			PromptTokens:     gen.PromptTokens,
			CompletionTokens: gen.CompletionTokens,
			LLMCostMicros:    llmCostMicros,
		}, degraded)
	}

	elapsed := time.Since(start)
	s.recordCacheMiss(ctx, elapsed, llmCostMicros, degraded)
	s.appendSessionTurn(ctx, sessionID, question, answer, degraded)
	s.scheduleMemoryExtraction(userID, sessionID, question, answer)

	return AskResult{
		UserID:                 userID,
		SessionID:              sessionID,
		Answer:                 answer,
		RewrittenQuestion:      rewrittenQuestion,
		Sources:                usedSources,
		AppliedFilters:         appliedFilters,
		MemoriesUsed:           recalledMemories,
		ConversationSummarized: summarized,
		Cached:                 false,
		Degraded:               degraded.list(),
		LatencyMs:              roundLatencyMs(elapsed),
	}, nil
}

func (s *Service) loadSessionState(ctx context.Context, sessionID string, degraded *degradedTracker) session.SessionState {
	if !s.sessionBreaker.Allow() {
		log.Printf("session store circuit breaker open (continuing statelessly for %s)", sessionID)
		degraded.add("session_store")
		return session.SessionState{}
	}
	loadCtx, cancel := withSubTimeout(ctx, s.nonCriticalTimeout)
	defer cancel()

	state, err := s.sessions.GetState(loadCtx, sessionID, 0)
	if err != nil {
		s.sessionBreaker.RecordFailure(err)
		log.Printf("load session state failed (continuing statelessly): %v", err)
		degraded.add("session_store")
		return session.SessionState{}
	}
	s.sessionBreaker.RecordSuccess()
	return state
}

func (s *Service) compactSessionHistory(
	ctx context.Context,
	sessionID string,
	existingSummary string,
	history []llm.ChatMessage,
	degraded *degradedTracker,
) (string, []llm.ChatMessage, bool) {
	splitIdx := len(history) - s.sessionRecentMessages
	older := history[:splitIdx]
	recent := history[splitIdx:]

	sumCtx, cancel := withSubTimeout(ctx, s.sessionSummaryTimeout)
	prompt := llm.BuildSummarizePrompt(existingSummary, older)
	res, err := s.generator.Generate(sumCtx, llm.SummarizeSystemPrompt, prompt)
	cancel()
	if err != nil {
		log.Printf("conversation summarization failed for %s (trimming to recent window): %v", sessionID, err)
		degraded.add("session_summarizer")
		return existingSummary, recent, false
	}

	newSummary := strings.TrimSpace(res.Answer)
	if newSummary == "" {
		return existingSummary, recent, false
	}

	if s.sessions != nil && sessionID != "" && s.sessionBreaker.Allow() {
		compactCtx, cancelCompact := withSubTimeout(ctx, s.nonCriticalTimeout)
		cErr := s.sessions.Compact(compactCtx, sessionID, newSummary, s.sessionRecentMessages)
		cancelCompact()
		if cErr != nil {
			s.sessionBreaker.RecordFailure(cErr)
			log.Printf("persist compacted session summary failed for %s: %v", sessionID, cErr)
			degraded.add("session_store")
		} else {
			s.sessionBreaker.RecordSuccess()
		}
	}

	return newSummary, recent, true
}

func (s *Service) lookupSemanticCache(ctx context.Context, queryVec []float32, filterKey string, degraded *degradedTracker) *cache.Match {
	if !s.cacheBreaker.Allow() {
		log.Printf("semantic cache circuit breaker open (skipping lookup)")
		degraded.add("semantic_cache")
		return nil
	}
	cacheCtx, cancel := withSubTimeout(ctx, s.nonCriticalTimeout)
	defer cancel()

	match, err := s.cache.Lookup(cacheCtx, queryVec, s.cacheThreshold, filterKey)
	if err != nil {
		s.cacheBreaker.RecordFailure(err)
		log.Printf("semantic cache lookup failed (falling back to RAG): %v", err)
		degraded.add("semantic_cache")
		return nil
	}
	s.cacheBreaker.RecordSuccess()
	return match
}

func (s *Service) putSemanticCache(ctx context.Context, entry cache.Entry, degraded *degradedTracker) {
	if !s.cacheBreaker.Allow() {
		degraded.add("semantic_cache")
		return
	}
	cacheCtx, cancel := withSubTimeout(ctx, s.nonCriticalTimeout)
	defer cancel()

	if err := s.cache.Put(cacheCtx, entry); err != nil {
		s.cacheBreaker.RecordFailure(err)
		log.Printf("semantic cache put failed: %v", err)
		degraded.add("semantic_cache")
		return
	}
	s.cacheBreaker.RecordSuccess()
}

func (s *Service) recordCacheHit(ctx context.Context, elapsed time.Duration, savedCostMicros, savedPromptTokens, savedCompletionTokens int64, degraded *degradedTracker) {
	if s.metrics == nil {
		return
	}
	if !s.metricsBreaker.Allow() {
		degraded.add("metrics_store")
		return
	}
	mCtx, cancel := withSubTimeout(ctx, s.nonCriticalTimeout)
	defer cancel()

	if err := s.metrics.RecordHit(mCtx, elapsed, savedCostMicros, savedPromptTokens, savedCompletionTokens); err != nil {
		s.metricsBreaker.RecordFailure(err)
		log.Printf("record cache hit metrics failed: %v", err)
		degraded.add("metrics_store")
		return
	}
	s.metricsBreaker.RecordSuccess()
}

func (s *Service) recordCacheMiss(ctx context.Context, elapsed time.Duration, llmCostMicros int64, degraded *degradedTracker) {
	if s.metrics == nil {
		return
	}
	if !s.metricsBreaker.Allow() {
		degraded.add("metrics_store")
		return
	}
	mCtx, cancel := withSubTimeout(ctx, s.nonCriticalTimeout)
	defer cancel()

	if err := s.metrics.RecordMiss(mCtx, elapsed, llmCostMicros); err != nil {
		s.metricsBreaker.RecordFailure(err)
		log.Printf("record cache miss metrics failed: %v", err)
		degraded.add("metrics_store")
		return
	}
	s.metricsBreaker.RecordSuccess()
}

func (s *Service) recallMemories(ctx context.Context, userID, query string, degraded *degradedTracker) []memory.Record {
	if s.memories == nil || userID == "" {
		return nil
	}
	if !s.memoryBreaker.Allow() {
		log.Printf("long-term memory circuit breaker open for user %s (continuing without memories)", userID)
		degraded.add("long_term_memory")
		return nil
	}

	memCtx, cancel := withSubTimeout(ctx, s.memoryRecallTimeout)
	defer cancel()

	params := memory.SearchParams{
		Query:  query,
		UserID: userID,
		Limit:  s.memorySearchLimit,
	}
	if s.memoryDistanceThreshold > 0 {
		t := s.memoryDistanceThreshold
		params.DistanceThreshold = &t
	}
	recalled, err := s.memories.Search(memCtx, params)
	if err != nil {
		s.memoryBreaker.RecordFailure(err)
		log.Printf("search long-term memories failed for user %s (continuing without memories): %v", userID, err)
		degraded.add("long_term_memory")
		return nil
	}
	s.memoryBreaker.RecordSuccess()
	return recalled
}

func (s *Service) scheduleMemoryExtraction(userID, sessionID, question, answer string) {
	if s.memories == nil || s.memoryExtractor == nil || userID == "" {
		return
	}
	if !s.memoryBreaker.Allow() {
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
		s.memoryBreaker.RecordFailure(err)
		log.Printf("store long-term memories failed for user %s: %v", userID, err)
		return
	}
	s.memoryBreaker.RecordSuccess()
}

func (s *Service) rewriteQuestion(ctx context.Context, question, summary string, history []llm.ChatMessage, degraded *degradedTracker) string {
	rewriteCtx, cancel := withSubTimeout(ctx, s.rewriteTimeout)
	defer cancel()

	prompt := llm.BuildRewriteUserPrompt(question, summary, history)
	res, err := s.generator.Generate(rewriteCtx, llm.RewriteSystemPrompt, prompt)
	if err != nil {
		log.Printf("query rewrite failed (falling back to original question): %v", err)
		degraded.add("query_rewriter")
		return ""
	}
	return strings.TrimSpace(res.Answer)
}

func (s *Service) appendSessionTurn(ctx context.Context, sessionID, question, answer string, degraded *degradedTracker) {
	if s.sessions == nil || sessionID == "" {
		return
	}
	if !s.sessionBreaker.Allow() {
		degraded.add("session_store")
		return
	}
	appendCtx, cancel := withSubTimeout(ctx, s.nonCriticalTimeout)
	defer cancel()

	now := time.Now().UTC()
	if err := s.sessions.Append(appendCtx, sessionID,
		session.Message{Role: session.RoleUser, Content: question, Timestamp: now},
		session.Message{Role: session.RoleAssistant, Content: answer, Timestamp: now},
	); err != nil {
		s.sessionBreaker.RecordFailure(err)
		log.Printf("append session history failed for %s: %v", sessionID, err)
		degraded.add("session_store")
		return
	}
	s.sessionBreaker.RecordSuccess()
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
