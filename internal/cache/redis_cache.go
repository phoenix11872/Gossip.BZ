package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Gossipz.BZ/internal/redisutil"
	"Gossipz.BZ/internal/vectorstore"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	defaultCacheIndexName = "idx:semantic_cache"
	defaultCacheKeyPrefix = "cache:"
	defaultVersionKey     = "cache_meta:corpus_version"
	defaultFilterKey      = "none"
	defaultCacheTTL       = 24 * time.Hour
)

var _ SemanticCache = (*RedisSemanticCache)(nil)

type RedisSemanticCache struct {
	client     *redis.Client
	indexName  string
	keyPrefix  string
	versionKey string
	dim        int
	ttl        time.Duration
}

func NewRedisSemanticCache(client *redis.Client, dim int, ttl time.Duration) (*RedisSemanticCache, error) {
	if client == nil {
		return nil, fmt.Errorf("redis client is required")
	}
	if dim <= 0 {
		return nil, fmt.Errorf("embedding dim must be greater than 0")
	}
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}
	return &RedisSemanticCache{
		client:     client,
		indexName:  defaultCacheIndexName,
		keyPrefix:  defaultCacheKeyPrefix,
		versionKey: defaultVersionKey,
		dim:        dim,
		ttl:        ttl,
	}, nil
}

func (c *RedisSemanticCache) EnsureIndex(ctx context.Context) error {
	_, err := c.client.FTCreate(ctx, c.indexName,
		&redis.FTCreateOptions{
			OnHash: true,
			Prefix: []interface{}{c.keyPrefix},
		},
		&redis.FieldSchema{
			FieldName: "question",
			FieldType: redis.SearchFieldTypeText,
		},
		&redis.FieldSchema{
			FieldName: "answer",
			FieldType: redis.SearchFieldTypeText,
		},
		&redis.FieldSchema{
			FieldName: "sources",
			FieldType: redis.SearchFieldTypeText,
			NoIndex:   true,
		},
		&redis.FieldSchema{
			FieldName: "corpus_version",
			FieldType: redis.SearchFieldTypeTag,
		},
		&redis.FieldSchema{
			FieldName: "filter_key",
			FieldType: redis.SearchFieldTypeTag,
		},
		&redis.FieldSchema{
			FieldName: "embedding",
			FieldType: redis.SearchFieldTypeVector,
			VectorArgs: &redis.FTVectorArgs{
				HNSWOptions: &redis.FTHNSWOptions{
					Type:           "FLOAT32",
					Dim:            c.dim,
					DistanceMetric: "COSINE",
				},
			},
		},
		&redis.FieldSchema{
			FieldName: "prompt_tokens",
			FieldType: redis.SearchFieldTypeNumeric,
		},
		&redis.FieldSchema{
			FieldName: "completion_tokens",
			FieldType: redis.SearchFieldTypeNumeric,
		},
		&redis.FieldSchema{
			FieldName: "llm_cost_micros",
			FieldType: redis.SearchFieldTypeNumeric,
		},
		&redis.FieldSchema{
			FieldName: "created_at",
			FieldType: redis.SearchFieldTypeNumeric,
		},
	).Result()
	if redisutil.IsIndexExistsErr(err) {
		return redisutil.EnsureIndexFields(ctx, c.client, c.indexName, []redisutil.IndexFieldSpec{
			{Name: "filter_key", Type: "TAG"},
		})
	}
	return err
}

func (c *RedisSemanticCache) Ping(ctx context.Context) error {
	if _, err := c.client.FTInfo(ctx, c.indexName).Result(); err != nil {
		return fmt.Errorf("semantic cache index %s unavailable: %w", c.indexName, err)
	}
	return nil
}

func normalizeFilterKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return defaultFilterKey
	}
	return key
}

func (c *RedisSemanticCache) currentVersion(ctx context.Context) (string, error) {
	v, err := c.client.Get(ctx, c.versionKey).Result()
	if errors.Is(err, redis.Nil) {
		return "0", nil
	}
	if err != nil {
		return "", fmt.Errorf("read corpus version: %w", err)
	}
	return v, nil
}

func (c *RedisSemanticCache) Lookup(ctx context.Context, queryVec []float32, maxDistance float32, filterKey string) (*Match, error) {
	if len(queryVec) != c.dim {
		return nil, fmt.Errorf("query vector dimension mismatch: got %d, want %d", len(queryVec), c.dim)
	}

	version, err := c.currentVersion(ctx)
	if err != nil {
		return nil, err
	}

	fk := redisutil.EscapeTagValue(normalizeFilterKey(filterKey))
	query := fmt.Sprintf("(@corpus_version:{%s} @filter_key:{%s})=>[KNN 1 @embedding $vec AS distance]", version, fk)
	res, err := c.client.FTSearchWithArgs(ctx, c.indexName, query,
		&redis.FTSearchOptions{
			Return: []redis.FTSearchReturn{
				{FieldName: "question"},
				{FieldName: "answer"},
				{FieldName: "sources"},
				{FieldName: "filter_key"},
				{FieldName: "prompt_tokens"},
				{FieldName: "completion_tokens"},
				{FieldName: "llm_cost_micros"},
				{FieldName: "distance"},
			},
			SortBy:         []redis.FTSearchSortBy{{FieldName: "distance", Asc: true}},
			Limit:          1,
			DialectVersion: 2,
			Params: map[string]interface{}{
				"vec": redisutil.Float32ToBlob(queryVec),
			},
		},
	).Result()
	if err != nil {
		return nil, fmt.Errorf("semantic cache search: %w", err)
	}
	if len(res.Docs) == 0 {
		return nil, nil
	}

	doc := res.Docs[0]
	dist64, err := strconv.ParseFloat(doc.Fields["distance"], 32)
	if err != nil {
		return nil, fmt.Errorf("parse cache distance for %s: %w", doc.ID, err)
	}
	distance := float32(dist64)
	if distance > maxDistance {
		return nil, nil
	}

	var sources []vectorstore.HIT
	if rawSources := doc.Fields["sources"]; rawSources != "" {
		if err := json.Unmarshal([]byte(rawSources), &sources); err != nil {
			return nil, fmt.Errorf("unmarshal cached sources for %s: %w", doc.ID, err)
		}
	}
	if sources == nil {
		sources = []vectorstore.HIT{}
	}

	promptTokens, _ := strconv.ParseInt(doc.Fields["prompt_tokens"], 10, 64)
	completionTokens, _ := strconv.ParseInt(doc.Fields["completion_tokens"], 10, 64)
	llmCostMicros, _ := strconv.ParseInt(doc.Fields["llm_cost_micros"], 10, 64)

	return &Match{
		Entry: Entry{
			Question:         doc.Fields["question"],
			Answer:           doc.Fields["answer"],
			Sources:          sources,
			FilterKey:        doc.Fields["filter_key"],
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
			LLMCostMicros:    llmCostMicros,
		},
		Distance: distance,
	}, nil
}

func (c *RedisSemanticCache) Put(ctx context.Context, entry Entry) error {
	if strings.TrimSpace(entry.Question) == "" {
		return fmt.Errorf("cache entry question is required")
	}
	if strings.TrimSpace(entry.Answer) == "" {
		return fmt.Errorf("cache entry answer is required")
	}
	if len(entry.Vector) != c.dim {
		return fmt.Errorf("cache entry vector dimension mismatch: got %d, want %d", len(entry.Vector), c.dim)
	}

	version, err := c.currentVersion(ctx)
	if err != nil {
		return err
	}

	sources := entry.Sources
	if sources == nil {
		sources = []vectorstore.HIT{}
	}
	sourcesJSON, err := json.Marshal(sources)
	if err != nil {
		return fmt.Errorf("marshal cache sources: %w", err)
	}

	key := c.keyPrefix + uuid.NewString()
	pipe := c.client.Pipeline()
	pipe.HSet(ctx, key,
		"question", entry.Question,
		"answer", entry.Answer,
		"sources", string(sourcesJSON),
		"corpus_version", version,
		"filter_key", normalizeFilterKey(entry.FilterKey),
		"embedding", redisutil.Float32ToBlob(entry.Vector),
		"prompt_tokens", entry.PromptTokens,
		"completion_tokens", entry.CompletionTokens,
		"llm_cost_micros", entry.LLMCostMicros,
		"created_at", time.Now().Unix(),
	)
	pipe.Expire(ctx, key, c.ttl)

	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("store cache entry: %w", err)
	}
	return nil
}

func (c *RedisSemanticCache) Invalidate(ctx context.Context) error {
	if err := c.client.Incr(ctx, c.versionKey).Err(); err != nil {
		return fmt.Errorf("invalidate semantic cache: %w", err)
	}
	return nil
}
