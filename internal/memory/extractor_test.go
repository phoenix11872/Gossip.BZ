package memory

import (
	"context"
	"errors"
	"testing"

	"Gossipz.BZ/internal/llm"
)

type stubGenerator struct {
	answer           string
	err              error
	calls            int
	lastSystemPrompt string
	lastUserPrompt   string
}

func (s *stubGenerator) Generate(_ context.Context, systemPrompt, userPrompt string) (llm.GenerateResult, error) {
	s.calls++
	s.lastSystemPrompt = systemPrompt
	s.lastUserPrompt = userPrompt
	if s.err != nil {
		return llm.GenerateResult{}, s.err
	}
	return llm.GenerateResult{Answer: s.answer}, nil
}

func (s *stubGenerator) GenerateWithHistory(ctx context.Context, systemPrompt string, _ []llm.ChatMessage, userPrompt string) (llm.GenerateResult, error) {
	return s.Generate(ctx, systemPrompt, userPrompt)
}

func TestLLMExtractor_Extract(t *testing.T) {
	t.Run("nil generator rejected", func(t *testing.T) {
		if _, err := NewLLMExtractor(nil); err == nil {
			t.Fatalf("expected error for nil generator")
		}
	})

	t.Run("extracts structured JSON facts", func(t *testing.T) {
		gen := &stubGenerator{
			answer: `[{"text":"User is working on the payments microservice in Go","memory_type":"semantic","topics":["go","payments"],"entities":["Go","payments microservice"]},{"text":"User decided to use OAuth2 refresh tokens","memory_type":"episodic","topics":["auth, security"],"entities":["OAuth2"]}]`,
		}
		ext, err := NewLLMExtractor(gen)
		if err != nil {
			t.Fatalf("NewLLMExtractor() error = %v", err)
		}

		records, err := ext.Extract(context.Background(), "I'm working on the payments microservice in Go. How does OAuth2 work?", "OAuth2 uses refresh tokens.")
		if err != nil {
			t.Fatalf("Extract() error = %v", err)
		}
		if gen.calls != 1 || gen.lastSystemPrompt != llm.MemoryExtractSystemPrompt {
			t.Fatalf("expected 1 extraction LLM call with MemoryExtractSystemPrompt")
		}
		if len(records) != 2 {
			t.Fatalf("expected 2 extracted memories, got %d", len(records))
		}
		if records[0].MemoryType != MemoryTypeSemantic || records[1].MemoryType != MemoryTypeEpisodic {
			t.Fatalf("unexpected memory types: %+v", records)
		}
		if len(records[1].Topics) != 1 || records[1].Topics[0] != "auth  security" {
			t.Fatalf("expected sanitized topic tag without commas, got %v", records[1].Topics)
		}
	})

	t.Run("handles markdown code-fenced JSON and deduplicates", func(t *testing.T) {
		gen := &stubGenerator{
			answer: "```json\n[{\"text\":\"User prefers Python\",\"memory_type\":\"UNKNOWN\",\"topics\":[\"Python\",\"python\"]},{\"text\":\"user prefers python\",\"memory_type\":\"semantic\"},{\"text\":\"   \"}]\n```",
		}
		ext, _ := NewLLMExtractor(gen)

		records, err := ext.Extract(context.Background(), "Please show Python examples", "Sure")
		if err != nil {
			t.Fatalf("Extract() error = %v", err)
		}
		if len(records) != 1 {
			t.Fatalf("expected 1 deduplicated record, got %d", len(records))
		}
		if records[0].MemoryType != MemoryTypeSemantic {
			t.Fatalf("expected unknown type normalized to semantic, got %q", records[0].MemoryType)
		}
		if len(records[0].Topics) != 1 {
			t.Fatalf("expected case-insensitive deduplicated topics, got %v", records[0].Topics)
		}
	})

	t.Run("empty array yields nil slice without error", func(t *testing.T) {
		gen := &stubGenerator{answer: "[]"}
		ext, _ := NewLLMExtractor(gen)

		records, err := ext.Extract(context.Background(), "What is the API rate limit?", "100 req/min")
		if err != nil {
			t.Fatalf("Extract() error = %v", err)
		}
		if len(records) != 0 {
			t.Fatalf("expected 0 memories, got %d", len(records))
		}
	})

	t.Run("blank question skips LLM call", func(t *testing.T) {
		gen := &stubGenerator{answer: "[]"}
		ext, _ := NewLLMExtractor(gen)

		records, err := ext.Extract(context.Background(), "   ", "answer")
		if err != nil {
			t.Fatalf("Extract() error = %v", err)
		}
		if len(records) != 0 || gen.calls != 0 {
			t.Fatalf("expected 0 calls and 0 records for blank question")
		}
	})

	t.Run("malformed JSON returns error", func(t *testing.T) {
		gen := &stubGenerator{answer: "not valid json"}
		ext, _ := NewLLMExtractor(gen)

		if _, err := ext.Extract(context.Background(), "I use Rust", "Nice"); err == nil {
			t.Fatalf("expected parse error for malformed JSON")
		}
	})

	t.Run("LLM error propagated", func(t *testing.T) {
		gen := &stubGenerator{err: errors.New("quota exceeded")}
		ext, _ := NewLLMExtractor(gen)

		if _, err := ext.Extract(context.Background(), "I use Go", "Nice"); err == nil {
			t.Fatalf("expected LLM error to propagate")
		}
	})
}
