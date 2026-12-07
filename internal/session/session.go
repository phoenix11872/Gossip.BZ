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

type Store interface {
	GetHistory(ctx context.Context, sessionID string, limit int) ([]Message, error)
	Append(ctx context.Context, sessionID string, msgs ...Message) error
	Delete(ctx context.Context, sessionID string) error
}

func ValidateSessionID(id string) error {
	return redisutil.ValidateIdentifier(id, maxSessionIDLen, ErrInvalidSessionID)
}
