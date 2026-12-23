package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"Gossipz.BZ/internal/llm"
)

var _ Extractor = (*LLMExtractor)(nil)

type LLMExtractor struct {
	generator llm.Generator
}

func NewLLMExtractor(generator llm.Generator) (*LLMExtractor, error) {
	if generator == nil {
		return nil, fmt.Errorf("llm generator is required for memory extraction")
	}
	return &LLMExtractor{generator: generator}, nil
}

type extractedFact struct {
	Text       string   `json:"text"`
	MemoryType string   `json:"memory_type"`
	Topics     []string `json:"topics"`
	Entities   []string `json:"entities"`
}

func (e *LLMExtractor) Extract(ctx context.Context, question, answer string) ([]Record, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, nil
	}

	prompt := llm.BuildMemoryExtractPrompt(question, answer)
	res, err := e.generator.Generate(ctx, llm.MemoryExtractSystemPrompt, prompt)
	if err != nil {
		return nil, fmt.Errorf("extract long-term memories: %w", err)
	}

	return ParseExtractedMemories(res.Answer)
}

func ParseExtractedMemories(raw string) ([]Record, error) {
	cleaned := stripJSONCodeFence(raw)
	if cleaned == "" || cleaned == "[]" {
		return nil, nil
	}

	var facts []extractedFact
	if err := json.Unmarshal([]byte(cleaned), &facts); err != nil {
		return nil, fmt.Errorf("parse extracted memories JSON: %w", err)
	}

	seen := make(map[string]struct{}, len(facts))
	records := make([]Record, 0, len(facts))
	for _, f := range facts {
		text := strings.TrimSpace(f.Text)
		if text == "" {
			continue
		}
		key := strings.ToLower(text)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		records = append(records, Record{
			Text:       text,
			MemoryType: NormalizeMemoryType(f.MemoryType),
			Topics:     SanitizeTags(f.Topics),
			Entities:   SanitizeTags(f.Entities),
		})
	}
	return records, nil
}

func stripJSONCodeFence(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	s = strings.TrimPrefix(s, "```")
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = s[idx+1:]
	}
	if idx := strings.LastIndex(s, "```"); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}
