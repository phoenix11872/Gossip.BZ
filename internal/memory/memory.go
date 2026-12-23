package memory

import (
	"context"
	"errors"
	"strings"
	"time"

	"Gossipz.BZ/internal/redisutil"
)

const (
	MemoryTypeSemantic = "semantic"
	MemoryTypeEpisodic = "episodic"

	maxIdentifierLen = redisutil.DefaultMaxIdentifierLen
)

var (
	ErrInvalidUserID   = errors.New("invalid user ID")
	ErrInvalidMemoryID = errors.New("invalid memory ID")
)

type Record struct {
	ID         string     `json:"id"`
	Text       string     `json:"text"`
	UserID     string     `json:"userId,omitempty"`
	SessionID  string     `json:"sessionId,omitempty"`
	Namespace  string     `json:"namespace,omitempty"`
	MemoryType string     `json:"memoryType,omitempty"`
	Topics     []string   `json:"topics,omitempty"`
	Entities   []string   `json:"entities,omitempty"`
	Distance   *float32   `json:"distance,omitempty"`
	CreatedAt  *time.Time `json:"createdAt,omitempty"`
}

type SearchParams struct {
	Query             string
	UserID            string
	SessionID         string
	Namespace         string
	Limit             int
	DistanceThreshold *float32
}

type Store interface {
	Search(ctx context.Context, params SearchParams) ([]Record, error)
	Store(ctx context.Context, records []Record) error
	Delete(ctx context.Context, memoryIDs []string) error
	Health(ctx context.Context) error
	Close() error
}

type Extractor interface {
	Extract(ctx context.Context, question, answer string) ([]Record, error)
}

func ValidateUserID(id string) error {
	return redisutil.ValidateIdentifier(id, maxIdentifierLen, ErrInvalidUserID)
}

func ValidateMemoryID(id string) error {
	return redisutil.ValidateIdentifier(id, maxIdentifierLen, ErrInvalidMemoryID)
}

func NormalizeMemoryType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case MemoryTypeEpisodic:
		return MemoryTypeEpisodic
	default:
		return MemoryTypeSemantic
	}
}

func SanitizeTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		cleaned := strings.TrimSpace(strings.ReplaceAll(raw, ",", " "))
		if cleaned == "" {
			continue
		}
		key := strings.ToLower(cleaned)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, cleaned)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
