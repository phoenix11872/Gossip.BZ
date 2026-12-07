package llm

import (
	"strings"
	"testing"

	"Gossipz.BZ/internal/vectorstore"
)

func TestBuildRAGUserPrompt_WithAndWithoutMemories(t *testing.T) {
	hits := []vectorstore.HIT{
		{FileName: "auth.md", Text: "Use Bearer tokens on all endpoints."},
	}

	t.Run("without memories omits Long-Term User Memory section", func(t *testing.T) {
		prompt := BuildRAGUserPrompt("How do I authenticate?", hits, nil)
		if strings.Contains(prompt, "Long-Term User Memory:") {
			t.Fatalf("expected no Long-Term User Memory section when memories are empty, got:\n%s", prompt)
		}
		if !strings.Contains(prompt, "Source: auth.md") || !strings.Contains(prompt, "How do I authenticate?") {
			t.Fatalf("expected document context and question in prompt, got:\n%s", prompt)
		}
	})

	t.Run("with memories includes Long-Term User Memory before document chunks", func(t *testing.T) {
		memories := []MemoryContext{
			{
				Text:       "User is working on the payments microservice in Go",
				MemoryType: "semantic",
				Topics:     []string{"go", "payments"},
			},
			{
				Text: "User prefers concise code examples",
			},
		}
		prompt := BuildRAGUserPrompt("How do I authenticate?", hits, memories)
		memIdx := strings.Index(prompt, "Long-Term User Memory:")
		ctxIdx := strings.Index(prompt, "Context:")
		qIdx := strings.Index(prompt, "Question:")

		if memIdx < 0 || ctxIdx < 0 || qIdx < 0 {
			t.Fatalf("missing expected sections in prompt:\n%s", prompt)
		}
		if !(memIdx < ctxIdx && ctxIdx < qIdx) {
			t.Fatalf("expected ordering Long-Term User Memory < Context < Question, got indices %d, %d, %d", memIdx, ctxIdx, qIdx)
		}
		if !strings.Contains(prompt, "- User is working on the payments microservice in Go (topics: go, payments)") {
			t.Fatalf("expected formatted memory bullet with topics, got:\n%s", prompt)
		}
		if !strings.Contains(prompt, "- User prefers concise code examples\n") {
			t.Fatalf("expected formatted memory bullet without topics, got:\n%s", prompt)
		}
	})
}

func TestBuildMemoryExtractPrompt(t *testing.T) {
	prompt := BuildMemoryExtractPrompt("I use Python for ML pipelines.", "Great, here is the docs info.")
	if !strings.Contains(prompt, "I use Python for ML pipelines.") {
		t.Fatalf("expected user message in extract prompt, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Assistant Reply") {
		t.Fatalf("expected assistant reply section when non-empty, got:\n%s", prompt)
	}

	promptNoAns := BuildMemoryExtractPrompt("I work on payments in Go.", "")
	if strings.Contains(promptNoAns, "Assistant Reply") {
		t.Fatalf("expected assistant reply section omitted when empty, got:\n%s", promptNoAns)
	}
}
