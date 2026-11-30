package vectorstore

import "context"

type ChunkVector struct {
	DocumentUid string
	FileName    string
	Text        string
	Vector      []float32
	Index       int
}

type HIT struct {
	DocumentUid string  `json:"documentUid"`
	FileName    string  `json:"fileName"`
	Text        string  `json:"text"`
	Index       int     `json:"index"`
	Distance    float32 `json:"distance"`

}

type VectorStore interface {
	EnsureIndex(ctx context.Context) error
	Upsert(ctx context.Context, chunks []ChunkVector) error
	Search(ctx context.Context, query []float32, k int) ([]HIT, error)
}
