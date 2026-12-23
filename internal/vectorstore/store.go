package vectorstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"Gossipz.BZ/internal/redisutil"
)

type ChunkVector struct {
	DocumentUid    string
	FileName       string
	SectionHeading string
	Text           string
	Vector         []float32
	Index          int
}

type HIT struct {
	DocumentUid    string  `json:"documentUid"`
	FileName       string  `json:"fileName"`
	SectionHeading string  `json:"sectionHeading,omitempty"`
	Text           string  `json:"text"`
	Index          int     `json:"index"`
	Distance       float32 `json:"distance"`
}

type SearchFilter struct {
	DocumentUid     string   `json:"documentUid,omitempty"`
	FileName        string   `json:"fileName,omitempty"`
	FileNameTerms   []string `json:"fileNameTerms,omitempty"`
	SectionTerms    []string `json:"sectionTerms,omitempty"`
	SectionMatchAny bool     `json:"sectionMatchAny,omitempty"`
}

func (f SearchFilter) IsEmpty() bool {
	return strings.TrimSpace(f.DocumentUid) == "" &&
		strings.TrimSpace(f.FileName) == "" &&
		len(sanitizeTerms(f.FileNameTerms)) == 0 &&
		len(sanitizeTerms(f.SectionTerms)) == 0
}

func (f SearchFilter) CanonicalKey() string {
	if f.IsEmpty() {
		return "none"
	}
	var b strings.Builder
	b.WriteString("uid=")
	b.WriteString(strings.ToLower(strings.TrimSpace(f.DocumentUid)))
	b.WriteString("|file=")
	b.WriteString(strings.ToLower(strings.TrimSpace(f.FileName)))
	b.WriteString("|fterms=")
	fnTerms := sanitizeTerms(f.FileNameTerms)
	sort.Strings(fnTerms)
	b.WriteString(strings.Join(fnTerms, ","))
	b.WriteString("|sterms=")
	secTerms := sanitizeTerms(f.SectionTerms)
	sort.Strings(secTerms)
	b.WriteString(strings.Join(secTerms, ","))
	if f.SectionMatchAny {
		b.WriteString("|any=1")
	} else {
		b.WriteString("|any=0")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}

func sanitizeTerms(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		for _, tok := range redisutil.TokenizeTextTerms(item) {
			if _, ok := seen[tok]; ok {
				continue
			}
			seen[tok] = struct{}{}
			out = append(out, tok)
		}
	}
	return out
}

type VectorStore interface {
	EnsureIndex(ctx context.Context) error
	Upsert(ctx context.Context, chunks []ChunkVector) error
	Search(ctx context.Context, query []float32, k int, filter SearchFilter) ([]HIT, error)
	ListFileNames(ctx context.Context) ([]string, error)
	Ping(ctx context.Context) error
}
