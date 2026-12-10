package ingest_service

import (
	"context"
	"fmt"
	"io"
	"log"

	docs "Gossipz.BZ/internal/Documents"
	"Gossipz.BZ/internal/vectorstore"
)

type IngestResult struct {
	DocumentUid string `json:"documentUid"`
	FileName    string `json:"fileName"`
	ChunkCount  int    `json:"chunkCount"`
	Chunker     string `json:"chunker"`
}

func (s *Service) IngestReader(ctx context.Context, r io.Reader, maxBytes int64, fileName string) (IngestResult, error) {
	doc, err := docs.FromReader(r, maxBytes, fileName)
	if err != nil {
		return IngestResult{}, fmt.Errorf("read document %q: %w", fileName, err)
	}
	return s.Ingest(ctx, doc)
}

func (s *Service) Ingest(ctx context.Context, doc docs.Document) (IngestResult, error) {
	chunks, err := s.chunker.Chunk(ctx, doc)
	if err != nil {
		return IngestResult{}, fmt.Errorf("chunk %q: %w", doc.FileName, err)
	}

	texts := make([]string, len(chunks))
	for i, chunk := range chunks {
		texts[i] = chunk.Text
	}

	vectors, err := s.embedder.EmbedDocuments(ctx, texts)
	if err != nil {
		return IngestResult{}, fmt.Errorf("embed %q: %w", doc.FileName, err)
	}

	if len(vectors) != len(chunks) {
		return IngestResult{}, fmt.Errorf("embed %q: got %d vectors for %d chunks", doc.FileName, len(vectors), len(chunks))
	}

	records := make([]vectorstore.ChunkVector, len(chunks))
	for i, chunk := range chunks {
		records[i] = vectorstore.ChunkVector{
			DocumentUid:    chunk.DocumentUid,
			FileName:       chunk.FileName,
			SectionHeading: chunk.SectionHeading,
			Text:           chunk.Text,
			Index:          chunk.Index,
			Vector:         vectors[i],
		}
	}

	if err := s.store.Upsert(ctx, records); err != nil {
		return IngestResult{}, fmt.Errorf("store %q: %w", doc.FileName, err)
	}

	if s.cache != nil && s.cacheBreaker.Allow() {
		invCtx, cancel := withSubTimeout(ctx, s.nonCriticalTimeout)
		err := s.cache.Invalidate(invCtx)
		cancel()
		if err != nil {
			s.cacheBreaker.RecordFailure(err)
			log.Printf("invalidate semantic cache after ingest of %q: %v", doc.FileName, err)
		} else {
			s.cacheBreaker.RecordSuccess()
		}
	}

	return IngestResult{
		DocumentUid: doc.DocumentUid,
		FileName:    doc.FileName,
		ChunkCount:  len(records),
		Chunker:     s.chunker.Name(),
	}, nil
}
