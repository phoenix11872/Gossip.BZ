package ingest_service

import (
	"fmt"

	chunking "Gossipz.BZ/internal/Chunking"
	internalEmbeddings "Gossipz.BZ/internal/embeddings"
	"Gossipz.BZ/internal/vectorstore"
)

type Service struct {
	chunker  chunking.Chunker
	embedder internalEmbeddings.Embedder
	store    vectorstore.VectorStore
}

func New(
	chunker chunking.Chunker,
	embedder internalEmbeddings.Embedder,
	store vectorstore.VectorStore,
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
	return &Service{chunker: chunker, embedder: embedder, store: store}, nil
}