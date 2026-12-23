package redisutil

import (
	"context"
	"fmt"
	"strings"

	"github.com/redis/go-redis/v9"
)

type IndexFieldSpec struct {
	Name string
	Type string
}

func EnsureIndexFields(ctx context.Context, client *redis.Client, indexName string, fields []IndexFieldSpec) error {
	if client == nil || len(fields) == 0 {
		return nil
	}
	info, err := client.FTInfo(ctx, indexName).Result()
	if err != nil {
		return fmt.Errorf("inspect index %s: %w", indexName, err)
	}

	existing := make(map[string]struct{}, len(info.Attributes))
	for _, attr := range info.Attributes {
		if attr.Attribute != "" {
			existing[strings.ToLower(attr.Attribute)] = struct{}{}
		}
		if attr.Identifier != "" {
			existing[strings.ToLower(attr.Identifier)] = struct{}{}
		}
	}

	for _, f := range fields {
		if _, ok := existing[strings.ToLower(f.Name)]; ok {
			continue
		}
		if err := client.Do(ctx, "FT.ALTER", indexName, "SCHEMA", "ADD", f.Name, f.Type).Err(); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "duplicate field") {
				continue
			}
			return fmt.Errorf("alter index %s add field %s: %w", indexName, f.Name, err)
		}
	}
	return nil
}
