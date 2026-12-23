package ingest_service

import (
	"reflect"
	"testing"

	"Gossipz.BZ/internal/memory"
	"Gossipz.BZ/internal/vectorstore"
)

func TestMergeAndPrioritizeHits(t *testing.T) {
	t.Run("deduplicates hits clamps effective distance at zero and applies topK", func(t *testing.T) {
		boosted := []vectorstore.HIT{
			{DocumentUid: "d1", FileName: "a.md", Index: 0, Distance: 0.05},
			{DocumentUid: "d2", FileName: "b.md", Index: 1, Distance: 0.25},
			{DocumentUid: "d1", FileName: "a.md", Index: 0, Distance: 0.12},
		}
		base := []vectorstore.HIT{
			{DocumentUid: "d2", FileName: "b.md", Index: 1, Distance: 0.25},
			{DocumentUid: "d3", FileName: "c.md", Index: 0, Distance: 0.18},
			{DocumentUid: "d4", FileName: "d.md", Index: 0, Distance: 0.40},
		}

		got := mergeAndPrioritizeHits(boosted, base, 0.08, 3)
		if len(got) != 3 {
			t.Fatalf("got %d hits, want 3", len(got))
		}
		if got[0].DocumentUid != "d1" || got[0].Distance != 0.05 {
			t.Fatalf("expected d1 (distance 0.05) first, got %+v", got[0])
		}
		if got[1].DocumentUid != "d2" {
			t.Fatalf("expected boosted d2 (effective 0.17) second, got %+v", got[1])
		}
		if got[2].DocumentUid != "d3" {
			t.Fatalf("expected base d3 (distance 0.18) third, got %+v", got[2])
		}
	})

	t.Run("zero topK returns all deduplicated hits", func(t *testing.T) {
		boosted := []vectorstore.HIT{{DocumentUid: "d1", FileName: "a.md", Index: 0, Distance: 0.2}}
		base := []vectorstore.HIT{{DocumentUid: "d2", FileName: "b.md", Index: 0, Distance: 0.3}}
		got := mergeAndPrioritizeHits(boosted, base, 0.05, 0)
		if len(got) != 2 {
			t.Fatalf("got %d hits, want 2", len(got))
		}
	})
}

func TestMatchFileNameInQuestion(t *testing.T) {
	files := []string{"api.md", "api-reference.md", "go.md", "incident-runbook.md", "   "}

	cases := []struct {
		name     string
		question string
		want     string
	}{
		{
			name:     "prefers longest exact filename match",
			question: "Check api-reference.md for auth headers",
			want:     "api-reference.md",
		},
		{
			name:     "matches normalized stem without extension",
			question: "What is the escalation policy in the incident runbook?",
			want:     "incident-runbook.md",
		},
		{
			name:     "ignores short stem under three characters",
			question: "How do I write go code?",
			want:     "",
		},
		{
			name:     "returns empty when nothing matches",
			question: "What are the office hours?",
			want:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchFileNameInQuestion(tc.question, files); got != tc.want {
				t.Fatalf("matchFileNameInQuestion(%q) = %q, want %q", tc.question, got, tc.want)
			}
		})
	}

	if got := matchFileNameInQuestion("anything", nil); got != "" {
		t.Fatalf("expected empty string for nil files, got %q", got)
	}
}

func TestMatchExactOrNormalizedFile(t *testing.T) {
	files := []string{"company-handbook.md", "API-Reference.md"}

	cases := []struct {
		candidate string
		want      string
	}{
		{candidate: "api-reference.md", want: "API-Reference.md"},
		{candidate: "company handbook", want: "company-handbook.md"},
		{candidate: "unknown-doc.md", want: ""},
		{candidate: "   ", want: ""},
	}

	for _, tc := range cases {
		if got := matchExactOrNormalizedFile(tc.candidate, files); got != tc.want {
			t.Fatalf("matchExactOrNormalizedFile(%q) = %q, want %q", tc.candidate, got, tc.want)
		}
	}
}

func TestParseExtractedFilter(t *testing.T) {
	t.Run("parses plain json and trims whitespace", func(t *testing.T) {
		got, err := parseExtractedFilter(`{"fileName": " runbook.md ", "section": " On-Call "}`)
		if err != nil {
			t.Fatalf("parseExtractedFilter() error = %v", err)
		}
		if got.FileName != "runbook.md" || got.Section != "On-Call" {
			t.Fatalf("unexpected filter: %+v", got)
		}
	})

	t.Run("strips fenced json block", func(t *testing.T) {
		raw := "```json\n{\"fileName\":\"api.md\",\"section\":\"Auth\"}\n```"
		got, err := parseExtractedFilter(raw)
		if err != nil {
			t.Fatalf("parseExtractedFilter() error = %v", err)
		}
		if got.FileName != "api.md" || got.Section != "Auth" {
			t.Fatalf("unexpected filter: %+v", got)
		}
	})

	t.Run("rejects malformed json", func(t *testing.T) {
		if _, err := parseExtractedFilter("{bad json"); err == nil {
			t.Fatalf("expected error for malformed JSON")
		}
	})
}

func TestExtractMemoryTopics(t *testing.T) {
	records := []memory.Record{
		{
			Topics:   []string{"Redis Cache", "cache eviction", "rate-limiting"},
			Entities: []string{"Redis", "Postgres", "HNSW"},
		},
		{
			Topics:   []string{"auth", "sessions", "metrics", "overflow1", "overflow2"},
			Entities: []string{"extra"},
		},
	}

	got := extractMemoryTopics(records)
	want := []string{"redis", "cache", "eviction", "rate", "limiting", "postgres", "hnsw", "auth"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("extractMemoryTopics() = %v, want %v", got, want)
	}
}

func TestHasNLScopeIndicator(t *testing.T) {
	if !hasNLScopeIndicator("Look in the runbook section for alerts") {
		t.Fatalf("expected scope indicator match")
	}
	if !hasNLScopeIndicator("Check sample.md for details") {
		t.Fatalf("expected .md scope indicator match")
	}
	if hasNLScopeIndicator("What is the PTO policy?") {
		t.Fatalf("expected no scope indicator match")
	}
}
