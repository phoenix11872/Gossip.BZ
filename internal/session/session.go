package session

import (
	"context"
	"errors"
	"time"

	"Gossipz.BZ/internal/redisutil"
)

const (
	RoleUser      = "user"
	RoleAssistant = "assistant"

	maxSessionIDLen = redisutil.DefaultMaxIdentifierLen
)

var ErrInvalidSessionID = errors.New("invalid session ID")

type Message struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	Timestamp time.Time `json:"timestamp"`
}

type SessionState struct {
	Summary             string     `json:"summary,omitempty"`
	Messages            []Message  `json:"messages"`
	TTLSeconds          int64      `json:"ttlSeconds"`
	RemainingTTLSeconds int64      `json:"remainingTtlSeconds"`
	ExpiresAt           *time.Time `json:"expiresAt,omitempty"`
}

type Store interface {
	GetHistory(ctx context.Context, sessionID string, limit int) ([]Message, error)
	GetState(ctx context.Context, sessionID string, limit int) (SessionState, error)
	Append(ctx context.Context, sessionID string, msgs ...Message) error
	Compact(ctx context.Context, sessionID string, summary string, keepRecent int) error
	Delete(ctx context.Context, sessionID string) error
}

func ValidateSessionID(id string) error {
	return redisutil.ValidateIdentifier(id, maxSessionIDLen, ErrInvalidSessionID)
}
