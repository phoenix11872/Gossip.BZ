package llm

import (
	"strings"
	"testing"

	"Gossipz.BZ/internal/vectorstore"
)

func TestBuildRAGUserPrompt_WithMemoriesSummaryAndSection(t *testing.T) {
	hits := []vectorstore.HIT{
		{FileName: "auth.md", SectionHeading: "API Reference > Authentication", Text: "Use Bearer tokens on all endpoints."},
	}

	t.Run("without memories or summary omits optional sections", func(t *testing.T) {
		prompt := BuildRAGUserPrompt("How do I authenticate?", hits, nil, "")
		if strings.Contains(prompt, "Long-Term User Memory:") || strings.Contains(prompt, "Conversation Summary") {
			t.Fatalf("expected optional sections omitted, got:\n%s", prompt)
		}
		if !strings.Contains(prompt, "[1] Source: auth.md | Section: API Reference > Authentication") {
			t.Fatalf("expected numbered section heading in context, got:\n%s", prompt)
		}
	})

	t.Run("with summary and memories preserves ordering", func(t *testing.T) {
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
		prompt := BuildRAGUserPrompt("How do I authenticate?", hits, memories, "Discussed OAuth2 setup.")
		sumIdx := strings.Index(prompt, "Conversation Summary")
		memIdx := strings.Index(prompt, "Long-Term User Memory:")
		ctxIdx := strings.Index(prompt, "Context:")
		qIdx := strings.Index(prompt, "Question:")

		if sumIdx < 0 || memIdx < 0 || ctxIdx < 0 || qIdx < 0 {
			t.Fatalf("missing expected sections in prompt:\n%s", prompt)
		}
		if !(sumIdx < memIdx && memIdx < ctxIdx && ctxIdx < qIdx) {
			t.Fatalf("unexpected ordering: sum=%d mem=%d ctx=%d q=%d", sumIdx, memIdx, ctxIdx, qIdx)
		}
		if !strings.Contains(prompt, "- User is working on the payments microservice in Go (topics: go, payments)") {
			t.Fatalf("expected formatted memory bullet with topics, got:\n%s", prompt)
		}
	})
}

func TestBuildSummarizeAndFilterPrompts(t *testing.T) {
	sumPrompt := BuildSummarizePrompt("Earlier: covered JWT.", []ChatMessage{
		{Role: "user", Content: "How do I rotate keys?"},
		{Role: "assistant", Content: "Fetch JWKS."},
	})
	if !strings.Contains(sumPrompt, "Existing Summary:") || !strings.Contains(sumPrompt, "Fetch JWKS.") {
		t.Fatalf("unexpected summarize prompt:\n%s", sumPrompt)
	}

	filterPrompt := BuildFilterExtractPrompt("How does auth work in the API reference?", []string{"api-reference.md", "guide.md"})
	if !strings.Contains(filterPrompt, "api-reference.md") || !strings.Contains(filterPrompt, "API reference") {
		t.Fatalf("unexpected filter prompt:\n%s", filterPrompt)
	}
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
