package vectorstore

import "testing"

func TestBuildSearchQuery(t *testing.T) {
	t.Run("unfiltered wildcard", func(t *testing.T) {
		got := BuildSearchQuery(5, SearchFilter{})
		want := "*=>[KNN 5 @embeddings $vec AS distance]"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("file name tag and section AND filter", func(t *testing.T) {
		got := BuildSearchQuery(5, SearchFilter{
			FileName:     "api-reference.md",
			SectionTerms: []string{"OAuth2", "Authentication"},
		})
		want := `(@file_name:{api\-reference\.md} @section_heading:(oauth2 authentication))=>[KNN 5 @embeddings $vec AS distance]`
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("memory section OR filter with document uid", func(t *testing.T) {
		got := BuildSearchQuery(3, SearchFilter{
			DocumentUid:     "doc-123",
			SectionTerms:    []string{"auth", "jwt"},
			SectionMatchAny: true,
		})
		want := `(@document_uid:{doc\-123} @section_heading:(auth | jwt))=>[KNN 3 @embeddings $vec AS distance]`
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("fuzzy file name terms", func(t *testing.T) {
		got := BuildSearchQuery(4, SearchFilter{
			FileNameTerms: []string{"API reference!"},
		})
		want := `(@file_name_text:(api reference))=>[KNN 4 @embeddings $vec AS distance]`
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestSearchFilterCanonicalKey(t *testing.T) {
	if got := (SearchFilter{}).CanonicalKey(); got != "none" {
		t.Fatalf("expected none for empty filter, got %q", got)
	}
	f1 := SearchFilter{FileName: "api-reference.md", SectionTerms: []string{"Auth", "Tokens"}}
	f2 := SearchFilter{FileName: "API-REFERENCE.MD", SectionTerms: []string{"tokens", "auth"}}
	if f1.CanonicalKey() != f2.CanonicalKey() {
		t.Fatalf("expected identical canonical keys for equivalent filters: %q vs %q", f1.CanonicalKey(), f2.CanonicalKey())
	}
	f3 := SearchFilter{FileName: "other.md"}
	if f1.CanonicalKey() == f3.CanonicalKey() {
		t.Fatalf("expected distinct canonical keys for different filters")
	}
}
