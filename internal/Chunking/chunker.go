package chunking

import (
	"context"

	docs "Gossipz.BZ/internal/Documents"
)
type Metadata struct {
	DocumentUid    string
	FileName       string
	Index          int
	Start, End     int
	SectionHeading string
}

type Chunk struct {
	Text        string
	Metadata
}

type Chunker interface {
	Chunk(ctx context.Context, doc docs.Document) ([]Chunk, error)
	Name() string
}
