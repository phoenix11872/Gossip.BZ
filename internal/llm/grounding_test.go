package llm

import (
	"testing"

	"Gossipz.BZ/internal/vectorstore"
)

func TestResolveGroundedResponse(t *testing.T) {
	hits := []vectorstore.HIT{
		{DocumentUid: "d1", FileName: "company-handbook.md", SectionHeading: "Sick Leave", Text: "10 paid sick days.", Index: 0, Distance: 0.21},
		{DocumentUid: "d1", FileName: "company-handbook.md", SectionHeading: "Remote Policy", Text: "Hybrid-first.", Index: 1, Distance: 0.34},
		{DocumentUid: "d2", FileName: "api-reference.md", SectionHeading: "Auth", Text: "Use Bearer tokens.", Index: 0, Distance: 0.40},
	}

	t.Run("explicit SOURCES_USED NONE strips metadata line and clears sources", func(t *testing.T) {
		raw := "The provided document context does not contain information about the current weather in Paris.\nSOURCES_USED: NONE"
		ans, sources := ResolveGroundedResponse(raw, hits)

		wantAns := "The provided document context does not contain information about the current weather in Paris."
		if ans != wantAns {
			t.Fatalf("answer = %q, want %q", ans, wantAns)
		}
		if len(sources) != 0 {
			t.Fatalf("expected 0 sources, got %d: %+v", len(sources), sources)
		}
		if sources == nil {
			t.Fatalf("expected non-nil empty slice so JSON marshals as []")
		}
	})

	t.Run("explicit SOURCES_USED with markdown styling and NONE", func(t *testing.T) {
		raw := "I could not find that in the documents.\n\n**SOURCES_USED:** none."
		ans, sources := ResolveGroundedResponse(raw, hits)
		if ans != "I could not find that in the documents." {
			t.Fatalf("unexpected answer: %q", ans)
		}
		if len(sources) != 0 {
			t.Fatalf("expected 0 sources, got %d", len(sources))
		}
	})

	t.Run("explicit SOURCES_USED selects only referenced snippets in relevance order", func(t *testing.T) {
		raw := "Use Bearer tokens [api-reference.md] and review sick days [company-handbook.md].\nSOURCES_USED: 3, 1, 1"
		ans, sources := ResolveGroundedResponse(raw, hits)

		wantAns := "Use Bearer tokens [api-reference.md] and review sick days [company-handbook.md]."
		if ans != wantAns {
			t.Fatalf("answer = %q, want %q", ans, wantAns)
		}
		if len(sources) != 2 {
			t.Fatalf("expected 2 sources, got %d: %+v", len(sources), sources)
		}
		if sources[0].FileName != "company-handbook.md" || sources[0].Index != 0 {
			t.Fatalf("expected hit #1 first, got %+v", sources[0])
		}
		if sources[1].FileName != "api-reference.md" || sources[1].Index != 0 {
			t.Fatalf("expected hit #3 second, got %+v", sources[1])
		}
	})

	t.Run("fallback clears sources on insufficient-context refusal without metadata line", func(t *testing.T) {
		raw := "The provided document context does not contain information about the current weather in Paris."
		ans, sources := ResolveGroundedResponse(raw, hits)

		if ans != raw {
			t.Fatalf("answer = %q, want %q", ans, raw)
		}
		if len(sources) != 0 {
			t.Fatalf("expected 0 sources on refusal fallback, got %d: %+v", len(sources), sources)
		}
	})

	t.Run("fallback keeps cited file hits when metadata line is absent", func(t *testing.T) {
		raw := "Use Bearer tokens for authentication [api-reference.md]."
		ans, sources := ResolveGroundedResponse(raw, hits)

		if ans != raw {
			t.Fatalf("answer = %q, want %q", ans, raw)
		}
		if len(sources) != 1 || sources[0].FileName != "api-reference.md" {
			t.Fatalf("expected only api-reference.md source, got %+v", sources)
		}
	})

	t.Run("fallback keeps partial answer citations even when second part is missing", func(t *testing.T) {
		raw := "Employees receive 10 paid sick days [company-handbook.md]. The provided document context does not contain information about Paris weather."
		_, sources := ResolveGroundedResponse(raw, hits)
		if len(sources) != 2 || sources[0].FileName != "company-handbook.md" {
			t.Fatalf("expected company-handbook.md sources preserved for partial answer, got %+v", sources)
		}
	})

	t.Run("fallback preserves all hits when valid answer has no inline brackets", func(t *testing.T) {
		raw := "Employees receive 10 paid sick days per year."
		_, sources := ResolveGroundedResponse(raw, hits)
		if len(sources) != len(hits) {
			t.Fatalf("expected all %d hits preserved, got %d", len(hits), len(sources))
		}
	})

	t.Run("only SOURCES_USED NONE falls back to default message", func(t *testing.T) {
		ans, sources := ResolveGroundedResponse("SOURCES_USED: NONE", hits)
		if ans != DefaultNoInfoAnswer {
			t.Fatalf("answer = %q, want %q", ans, DefaultNoInfoAnswer)
		}
		if len(sources) != 0 {
			t.Fatalf("expected 0 sources, got %d", len(sources))
		}
	})

	t.Run("SOURCES_USED empty brackets and zero clear sources", func(t *testing.T) {
		for _, suffix := range []string{"SOURCES_USED: []", "SOURCES_USED: 0"} {
			ans, sources := ResolveGroundedResponse("No relevant policy found.\n"+suffix, hits)
			if ans != "No relevant policy found." {
				t.Fatalf("for %q: answer = %q", suffix, ans)
			}
			if len(sources) != 0 {
				t.Fatalf("for %q: expected 0 sources, got %d", suffix, len(sources))
			}
		}
	})

	t.Run("markdown formatted SOURCES_USED selects referenced hits", func(t *testing.T) {
		raw := "Review sick leave and remote policy.\n**SOURCES_USED**: [1, 2]"
		ans, sources := ResolveGroundedResponse(raw, hits)
		if ans != "Review sick leave and remote policy." {
			t.Fatalf("unexpected answer: %q", ans)
		}
		if len(sources) != 2 || sources[0].Index != 0 || sources[1].Index != 1 {
			t.Fatalf("expected hits 1 and 2, got %+v", sources)
		}
	})

	t.Run("out of range SOURCES_USED indices fall back to inline citations", func(t *testing.T) {
		raw := "Use Bearer tokens [api-reference.md].\nSOURCES_USED: 99"
		ans, sources := ResolveGroundedResponse(raw, hits)
		if ans != "Use Bearer tokens [api-reference.md]." {
			t.Fatalf("unexpected answer: %q", ans)
		}
		if len(sources) != 1 || sources[0].FileName != "api-reference.md" {
			t.Fatalf("expected inline citation fallback to api-reference.md, got %+v", sources)
		}
	})

	t.Run("empty hits with explicit none returns default no info answer", func(t *testing.T) {
		ans, sources := ResolveGroundedResponse("SOURCES_USED: NONE", nil)
		if ans != DefaultNoInfoAnswer {
			t.Fatalf("answer = %q, want %q", ans, DefaultNoInfoAnswer)
		}
		if len(sources) != 0 {
			t.Fatalf("expected 0 sources, got %d", len(sources))
		}
	})
}
