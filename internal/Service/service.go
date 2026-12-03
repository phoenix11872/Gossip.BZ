package ingest_service

import (
	"fmt"

	chunking "Gossipz.BZ/internal/Chunking"
	internalEmbeddings "Gossipz.BZ/internal/embeddings"
	"Gossipz.BZ/internal/llm"
	"Gossipz.BZ/internal/vectorstore"
)

type Service struct {
	chunker     chunking.Chunker
	embedder    internalEmbeddings.Embedder
	store       vectorstore.VectorStore
	generator   llm.Generator
	defaultTopK int
	maxTopK     int
	maxDistance float32
}

func New(
	chunker chunking.Chunker,
	embedder internalEmbeddings.Embedder,
	store vectorstore.VectorStore,
	generator llm.Generator,
	defaultTopK int,
	maxTopK int,
	maxDistance float32,
) (*Service, error) {
	if chunker == nil {
		return nil, fmt.Errorf("chunker is required")
	}
	if embedder == nil {
		return nil, fmt.Errorf("embedder is required")
	}
	if store == nil {
		return nil, fmt.Errorf("store is required")
	}
	if generator == nil {
		return nil, fmt.Errorf("llm generator is required")
	}
	if defaultTopK <= 0 {
		defaultTopK = 5
	}
	if maxTopK < defaultTopK {
		maxTopK = defaultTopK
	}
	return &Service{
		chunker:     chunker,
		embedder:    embedder,
		store:       store,
		generator:   generator,
		defaultTopK: defaultTopK,
		maxTopK:     maxTopK,
		maxDistance: maxDistance,
	}, nil
}