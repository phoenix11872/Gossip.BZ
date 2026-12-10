package ingest_service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"

	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/memory"
	"Gossipz.BZ/internal/redisutil"
	"Gossipz.BZ/internal/vectorstore"
)

type AskFilter struct {
	DocumentUid string `json:"documentUid,omitempty"`
	FileName    string `json:"fileName,omitempty"`
	Section     string `json:"section,omitempty"`
}

type AppliedFilters struct {
	DocumentUid        string   `json:"documentUid,omitempty"`
	FileName           string   `json:"fileName,omitempty"`
	FileNameTerms      []string `json:"fileNameTerms,omitempty"`
	SectionTerms       []string `json:"sectionTerms,omitempty"`
	Source             string   `json:"source,omitempty"`
	MemoryBoostTopics  []string `json:"memoryBoostTopics,omitempty"`
	FallbackUnfiltered bool     `json:"fallbackUnfiltered,omitempty"`
}

func (a *AppliedFilters) isActive() bool {
	if a == nil {
		return false
	}
	return a.DocumentUid != "" ||
		a.FileName != "" ||
		len(a.FileNameTerms) > 0 ||
		len(a.SectionTerms) > 0 ||
		len(a.MemoryBoostTopics) > 0
}

type resolvedHybridPlan struct {
	hardFilter        vectorstore.SearchFilter
	autoDetected      bool
	memoryBoostTopics []string
	source            string
}

type extractedNLFilter struct {
	FileName string `json:"fileName"`
	Section  string `json:"section"`
}

var nlScopeIndicators = []string{
	" in the ",
	" from the ",
	" section",
	" chapter",
	" guide",
	" reference",
	" document",
	" docs",
	" file",
	".md",
	".txt",
}

func (s *Service) resolveHybridPlan(
	ctx context.Context,
	question string,
	explicit *AskFilter,
	recalledMemories []memory.Record,
	degraded *degradedTracker,
) resolvedHybridPlan {
	plan := resolvedHybridPlan{}

	if explicit != nil {
		plan.hardFilter.DocumentUid = strings.TrimSpace(explicit.DocumentUid)
		plan.hardFilter.FileName = strings.TrimSpace(explicit.FileName)
		if sec := strings.TrimSpace(explicit.Section); sec != "" {
			plan.hardFilter.SectionTerms = redisutil.TokenizeTextTerms(sec)
		}
		if !plan.hardFilter.IsEmpty() {
			plan.source = "explicit"
		}
	}

	if plan.hardFilter.DocumentUid == "" && plan.hardFilter.FileName == "" {
		autoFilter := s.detectNLFilter(ctx, question, len(plan.hardFilter.SectionTerms) == 0, degraded)
		if !autoFilter.IsEmpty() {
			if autoFilter.FileName != "" {
				plan.hardFilter.FileName = autoFilter.FileName
			} else if len(autoFilter.FileNameTerms) > 0 {
				plan.hardFilter.FileNameTerms = autoFilter.FileNameTerms
			}
			if len(plan.hardFilter.SectionTerms) == 0 && len(autoFilter.SectionTerms) > 0 {
				plan.hardFilter.SectionTerms = autoFilter.SectionTerms
			}
			plan.autoDetected = true
			if plan.source == "" {
				plan.source = "auto_query"
			} else {
				plan.source = "explicit+auto_query"
			}
		}
	}

	if len(plan.hardFilter.SectionTerms) == 0 && len(recalledMemories) > 0 {
		topics := extractMemoryTopics(recalledMemories)
		if len(topics) > 0 {
			plan.memoryBoostTopics = topics
			if plan.source == "" {
				plan.source = "memory_boost"
			} else {
				plan.source += "+memory_boost"
			}
		}
	}

	return plan
}

func (s *Service) detectNLFilter(ctx context.Context, question string, allowSection bool, degraded *degradedTracker) vectorstore.SearchFilter {
	var filter vectorstore.SearchFilter

	listCtx, cancelList := withSubTimeout(ctx, s.nonCriticalTimeout)
	files, err := s.store.ListFileNames(listCtx)
	cancelList()
	if err != nil {
		log.Printf("list indexed file names failed (skipping deterministic filename match): %v", err)
		files = nil
	}

	if matchedFile := matchFileNameInQuestion(question, files); matchedFile != "" {
		filter.FileName = matchedFile
		return filter
	}

	if !hasNLScopeIndicator(question) {
		return filter
	}

	extractCtx, cancelExtract := withSubTimeout(ctx, s.filterExtractTimeout)
	prompt := llm.BuildFilterExtractPrompt(question, files)
	res, err := s.generator.Generate(extractCtx, llm.FilterExtractSystemPrompt, prompt)
	cancelExtract()
	if err != nil {
		log.Printf("natural-language filter extraction failed (continuing unfiltered): %v", err)
		degraded.add("nl_filter_extractor")
		return filter
	}

	parsed, err := parseExtractedFilter(res.Answer)
	if err != nil {
		log.Printf("parse natural-language filter failed (continuing unfiltered): %v", err)
		return filter
	}

	if parsed.FileName != "" {
		if exact := matchExactOrNormalizedFile(parsed.FileName, files); exact != "" {
			filter.FileName = exact
		} else {
			filter.FileNameTerms = redisutil.TokenizeTextTerms(parsed.FileName)
		}
	}
	if allowSection && parsed.Section != "" {
		filter.SectionTerms = redisutil.TokenizeTextTerms(parsed.Section)
	}
	return filter
}

func (s *Service) executeHybridSearch(
	ctx context.Context,
	queryVec []float32,
	k int,
	plan resolvedHybridPlan,
) ([]vectorstore.HIT, *AppliedFilters, error) {
	applied := &AppliedFilters{
		DocumentUid:       plan.hardFilter.DocumentUid,
		FileName:          plan.hardFilter.FileName,
		FileNameTerms:     plan.hardFilter.FileNameTerms,
		SectionTerms:      plan.hardFilter.SectionTerms,
		Source:            plan.source,
		MemoryBoostTopics: plan.memoryBoostTopics,
	}

	baseHits, err := s.store.Search(ctx, queryVec, k, plan.hardFilter)
	if err != nil {
		return nil, applied, fmt.Errorf("search vector store: %w", err)
	}
	relevant := filterHits(baseHits, s.maxDistance)

	if len(relevant) == 0 && plan.autoDetected && !plan.hardFilter.IsEmpty() {
		fallbackHits, fbErr := s.store.Search(ctx, queryVec, k, vectorstore.SearchFilter{})
		if fbErr != nil {
			return nil, applied, fmt.Errorf("fallback vector search: %w", fbErr)
		}
		relevant = filterHits(fallbackHits, s.maxDistance)
		applied.FallbackUnfiltered = true
	}

	if len(plan.memoryBoostTopics) > 0 && !applied.FallbackUnfiltered {
		boostFilter := plan.hardFilter
		boostFilter.SectionTerms = plan.memoryBoostTopics
		boostFilter.SectionMatchAny = true

		boostCtx, cancelBoost := withSubTimeout(ctx, s.nonCriticalTimeout)
		boostHits, boostErr := s.store.Search(boostCtx, queryVec, k, boostFilter)
		cancelBoost()
		if boostErr != nil {
			log.Printf("memory-prioritized hybrid search failed (using base results): %v", boostErr)
		} else {
			relevantBoost := filterHits(boostHits, s.maxDistance)
			if len(relevantBoost) > 0 {
				relevant = mergeAndPrioritizeHits(relevantBoost, relevant, s.memorySectionBoost, k)
			}
		}
	}

	if !applied.isActive() && !applied.FallbackUnfiltered {
		return relevant, nil, nil
	}
	return relevant, applied, nil
}

func mergeAndPrioritizeHits(boosted, base []vectorstore.HIT, boostDelta float32, k int) []vectorstore.HIT {
	type scoredHit struct {
		hit           vectorstore.HIT
		effectiveDist float32
	}

	byKey := make(map[string]scoredHit, len(boosted)+len(base))
	hitKey := func(h vectorstore.HIT) string {
		return fmt.Sprintf("%s#%s#%d", h.DocumentUid, h.FileName, h.Index)
	}

	for _, h := range boosted {
		eff := h.Distance - boostDelta
		if eff < 0 {
			eff = 0
		}
		key := hitKey(h)
		if existing, ok := byKey[key]; !ok || eff < existing.effectiveDist {
			byKey[key] = scoredHit{hit: h, effectiveDist: eff}
		}
	}

	for _, h := range base {
		key := hitKey(h)
		if _, ok := byKey[key]; ok {
			continue
		}
		byKey[key] = scoredHit{hit: h, effectiveDist: h.Distance}
	}

	ranked := make([]scoredHit, 0, len(byKey))
	for _, item := range byKey {
		ranked = append(ranked, item)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].effectiveDist < ranked[j].effectiveDist
	})

	if k > 0 && len(ranked) > k {
		ranked = ranked[:k]
	}
	out := make([]vectorstore.HIT, len(ranked))
	for i, item := range ranked {
		out[i] = item.hit
	}
	return out
}

func extractMemoryTopics(records []memory.Record) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, 8)
	addRaw := func(values []string) {
		for _, v := range values {
			for _, tok := range redisutil.TokenizeTextTerms(v) {
				if _, ok := seen[tok]; ok {
					continue
				}
				seen[tok] = struct{}{}
				out = append(out, tok)
				if len(out) >= 8 {
					return
				}
			}
		}
	}
	for _, r := range records {
		addRaw(r.Topics)
		if len(out) >= 8 {
			break
		}
		addRaw(r.Entities)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func matchFileNameInQuestion(question string, files []string) string {
	if len(files) == 0 {
		return ""
	}
	qLower := strings.ToLower(question)
	qNorm := " " + strings.Join(redisutil.TokenizeTextTerms(question), " ") + " "

	bestFile := ""
	bestScore := 0

	for _, f := range files {
		trimmed := strings.TrimSpace(f)
		if trimmed == "" {
			continue
		}
		if strings.Contains(qLower, strings.ToLower(trimmed)) {
			if len(trimmed) > bestScore {
				bestFile = trimmed
				bestScore = len(trimmed)
			}
			continue
		}

		baseNoExt := strings.TrimSuffix(trimmed, filepath.Ext(trimmed))
		phrase := strings.Join(redisutil.TokenizeTextTerms(baseNoExt), " ")
		if len(phrase) < 3 {
			continue
		}
		if strings.Contains(qNorm, " "+phrase+" ") && len(phrase) > bestScore {
			bestFile = trimmed
			bestScore = len(phrase)
		}
	}
	return bestFile
}

func matchExactOrNormalizedFile(candidate string, files []string) string {
	candLower := strings.ToLower(strings.TrimSpace(candidate))
	if candLower == "" {
		return ""
	}
	candNorm := strings.Join(redisutil.TokenizeTextTerms(strings.TrimSuffix(candLower, filepath.Ext(candLower))), " ")
	for _, f := range files {
		if strings.EqualFold(f, candLower) {
			return f
		}
		fNorm := strings.Join(redisutil.TokenizeTextTerms(strings.TrimSuffix(strings.ToLower(f), filepath.Ext(f))), " ")
		if candNorm != "" && fNorm == candNorm {
			return f
		}
	}
	return ""
}

func hasNLScopeIndicator(question string) bool {
	lower := " " + strings.ToLower(strings.TrimSpace(question)) + " "
	for _, indicator := range nlScopeIndicators {
		if strings.Contains(lower, indicator) {
			return true
		}
	}
	return false
}

func parseExtractedFilter(raw string) (extractedNLFilter, error) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```")
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		}
		if idx := strings.LastIndex(s, "```"); idx >= 0 {
			s = s[:idx]
		}
		s = strings.TrimSpace(s)
	}
	var f extractedNLFilter
	if err := json.Unmarshal([]byte(s), &f); err != nil {
		return extractedNLFilter{}, err
	}
	f.FileName = strings.TrimSpace(f.FileName)
	f.Section = strings.TrimSpace(f.Section)
	return f, nil
}
