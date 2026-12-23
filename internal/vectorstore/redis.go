package vectorstore

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"Gossipz.BZ/internal/redisutil"

	"github.com/redis/go-redis/v9"
)

var _ VectorStore = (*RedisStore)(nil)

type RedisStore struct {
	client    *redis.Client
	indexName string
	keyPrefix string
	dim       int
}

func NewRedisStore(client *redis.Client, dim int) (*RedisStore, error) {
	if client == nil {
		return nil, fmt.Errorf("client is nil")
	}
	if dim <= 0 {
		return nil, fmt.Errorf("dim is less than 0")
	}
	return &RedisStore{
		client:    client,
		indexName: "idx:chunks",
		keyPrefix: "chunk:",
		dim:       dim,
	}, nil
}

func (s *RedisStore) EnsureIndex(ctx context.Context) error {
	_, err := s.client.FTCreate(ctx, s.indexName,
		&redis.FTCreateOptions{
			OnHash: true,
			Prefix: []interface{}{s.keyPrefix},
		},
		&redis.FieldSchema{
			FieldName: "document_uid",
			FieldType: redis.SearchFieldTypeTag,
		},
		&redis.FieldSchema{
			FieldName: "text",
			FieldType: redis.SearchFieldTypeText,
		},
		&redis.FieldSchema{
			FieldName: "embeddings",
			FieldType: redis.SearchFieldTypeVector,
			VectorArgs: &redis.FTVectorArgs{
				HNSWOptions: &redis.FTHNSWOptions{
					Type:           "FLOAT32",
					Dim:            s.dim,
					DistanceMetric: "COSINE",
				},
			},
		},
		&redis.FieldSchema{FieldName: "file_name", FieldType: redis.SearchFieldTypeTag},
		&redis.FieldSchema{FieldName: "file_name_text", FieldType: redis.SearchFieldTypeText},
		&redis.FieldSchema{FieldName: "section_heading", FieldType: redis.SearchFieldTypeText},
		&redis.FieldSchema{FieldName: "chunk_index", FieldType: redis.SearchFieldTypeNumeric},
	).Result()
	if redisutil.IsIndexExistsErr(err) {
		return redisutil.EnsureIndexFields(ctx, s.client, s.indexName, []redisutil.IndexFieldSpec{
			{Name: "file_name_text", Type: "TEXT"},
			{Name: "section_heading", Type: "TEXT"},
		})
	}
	return err
}

func (s *RedisStore) Ping(ctx context.Context) error {
	if err := s.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis ping: %w", err)
	}
	if _, err := s.client.FTInfo(ctx, s.indexName).Result(); err != nil {
		return fmt.Errorf("vector index %s unavailable: %w", s.indexName, err)
	}
	return nil
}

func (s *RedisStore) ListFileNames(ctx context.Context) ([]string, error) {
	vals, err := s.client.FTTagVals(ctx, s.indexName, "file_name").Result()
	if err != nil {
		return nil, fmt.Errorf("list indexed file names: %w", err)
	}
	return vals, nil
}

func (s *RedisStore) validateChunk(chunk ChunkVector) error {
	if chunk.DocumentUid == "" {
		return fmt.Errorf("document uid is required")
	}
	if chunk.Text == "" {
		return fmt.Errorf("text is required")
	}
	if chunk.Index < 0 {
		return fmt.Errorf("index is less than 0")
	}
	if len(chunk.Vector) != s.dim {
		return fmt.Errorf("vector dimension mismatch")
	}
	return nil
}

func chunkKey(chunk ChunkVector) string {
	return fmt.Sprintf("%s:%d", chunk.DocumentUid, chunk.Index)
}

func (s *RedisStore) Upsert(ctx context.Context, chunks []ChunkVector) error {
	if len(chunks) == 0 {
		return nil
	}
	pipe := s.client.Pipeline()
	for i, chunk := range chunks {
		if err := s.validateChunk(chunk); err != nil {
			return fmt.Errorf("chunk %d: %w", i, err)
		}
		pipe.HSet(ctx, s.keyPrefix+chunkKey(chunk),
			"document_uid", chunk.DocumentUid,
			"file_name", chunk.FileName,
			"file_name_text", redisutil.NormalizeFileNameText(chunk.FileName),
			"section_heading", strings.TrimSpace(chunk.SectionHeading),
			"chunk_index", chunk.Index,
			"text", chunk.Text,
			"embeddings", redisutil.Float32ToBlob(chunk.Vector),
		)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}
	return nil
}

func BuildSearchQuery(k int, filter SearchFilter) string {
	preFilter := buildPreFilter(filter)
	return fmt.Sprintf("%s=>[KNN %d @embeddings $vec AS distance]", preFilter, k)
}

func buildPreFilter(filter SearchFilter) string {
	clauses := make([]string, 0, 4)

	if uid := redisutil.EscapeTagValue(filter.DocumentUid); uid != "" {
		clauses = append(clauses, fmt.Sprintf("@document_uid:{%s}", uid))
	}
	if fn := redisutil.EscapeTagValue(filter.FileName); fn != "" {
		clauses = append(clauses, fmt.Sprintf("@file_name:{%s}", fn))
	}
	if fnTerms := sanitizeTerms(filter.FileNameTerms); len(fnTerms) > 0 {
		clauses = append(clauses, fmt.Sprintf("@file_name_text:(%s)", strings.Join(fnTerms, " ")))
	}
	if secTerms := sanitizeTerms(filter.SectionTerms); len(secTerms) > 0 {
		sep := " "
		if filter.SectionMatchAny {
			sep = " | "
		}
		clauses = append(clauses, fmt.Sprintf("@section_heading:(%s)", strings.Join(secTerms, sep)))
	}

	if len(clauses) == 0 {
		return "*"
	}
	return "(" + strings.Join(clauses, " ") + ")"
}

func (s *RedisStore) Search(ctx context.Context, query []float32, k int, filter SearchFilter) ([]HIT, error) {
	if k <= 0 {
		return nil, fmt.Errorf("k must be greater than 0")
	}
	if len(query) != s.dim {
		return nil, fmt.Errorf("query dimension mismatch: got %d, want %d", len(query), s.dim)
	}

	res, err := s.client.FTSearchWithArgs(ctx, s.indexName,
		BuildSearchQuery(k, filter),
		&redis.FTSearchOptions{
			Return: []redis.FTSearchReturn{
				{FieldName: "document_uid"},
				{FieldName: "file_name"},
				{FieldName: "section_heading"},
				{FieldName: "chunk_index"},
				{FieldName: "text"},
				{FieldName: "distance"},
			},
			SortBy:         []redis.FTSearchSortBy{{FieldName: "distance", Asc: true}},
			Limit:          k,
			DialectVersion: 2,
			Params: map[string]interface{}{
				"vec": redisutil.Float32ToBlob(query),
			},
		},
	).Result()
	if err != nil {
		return nil, fmt.Errorf("vector search: %w", err)
	}

	hits := make([]HIT, 0, len(res.Docs))
	for _, doc := range res.Docs {
		distance, err := strconv.ParseFloat(doc.Fields["distance"], 32)
		if err != nil {
			return nil, fmt.Errorf("parse distance for %s: %w", doc.ID, err)
		}
		index, err := strconv.Atoi(doc.Fields["chunk_index"])
		if err != nil {
			return nil, fmt.Errorf("parse chunk_index for %s: %w", doc.ID, err)
		}
		hits = append(hits, HIT{
			DocumentUid:    doc.Fields["document_uid"],
			FileName:       doc.Fields["file_name"],
			SectionHeading: doc.Fields["section_heading"],
			Text:           doc.Fields["text"],
			Index:          index,
			Distance:       float32(distance),
		})
	}
	return hits, nil
}
