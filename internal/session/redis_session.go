package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultSessionKeyPrefix = "session:"
	defaultSessionKeySuffix = ":messages"
	defaultSummaryKeySuffix = ":summary"
	defaultSessionTTL       = 24 * time.Hour
	defaultMaxMessages      = 20
)

var _ Store = (*RedisSessionStore)(nil)

type RedisSessionStore struct {
	client      *redis.Client
	keyPrefix   string
	ttl         time.Duration
	maxMessages int
}

func NewRedisSessionStore(client *redis.Client, ttl time.Duration, maxMessages int) (*RedisSessionStore, error) {
	if client == nil {
		return nil, fmt.Errorf("redis client is required")
	}
	if ttl <= 0 {
		ttl = defaultSessionTTL
	}
	if maxMessages <= 0 {
		maxMessages = defaultMaxMessages
	}
	return &RedisSessionStore{
		client:      client,
		keyPrefix:   defaultSessionKeyPrefix,
		ttl:         ttl,
		maxMessages: maxMessages,
	}, nil
}

func (s *RedisSessionStore) sessionKey(sessionID string) string {
	return s.keyPrefix + sessionID + defaultSessionKeySuffix
}

func (s *RedisSessionStore) summaryKey(sessionID string) string {
	return s.keyPrefix + sessionID + defaultSummaryKeySuffix
}

func (s *RedisSessionStore) historyRangeStart(limit int) int64 {
	if limit <= 0 || limit > s.maxMessages {
		limit = s.maxMessages
	}
	return -int64(limit)
}

func (s *RedisSessionStore) GetHistory(ctx context.Context, sessionID string, limit int) ([]Message, error) {
	state, err := s.GetState(ctx, sessionID, limit)
	if err != nil {
		return nil, err
	}
	return state.Messages, nil
}

func (s *RedisSessionStore) GetState(ctx context.Context, sessionID string, limit int) (SessionState, error) {
	sessionID = strings.TrimSpace(sessionID)
	if err := ValidateSessionID(sessionID); err != nil {
		return SessionState{}, err
	}

	pipe := s.client.Pipeline()
	summaryCmd := pipe.Get(ctx, s.summaryKey(sessionID))
	msgsCmd := pipe.LRange(ctx, s.sessionKey(sessionID), s.historyRangeStart(limit), -1)
	msgTTLCmd := pipe.TTL(ctx, s.sessionKey(sessionID))
	summaryTTLCmd := pipe.TTL(ctx, s.summaryKey(sessionID))
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return SessionState{}, fmt.Errorf("read session state: %w", err)
	}

	summary, err := summaryCmd.Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return SessionState{}, fmt.Errorf("read session summary: %w", err)
	}

	raw, err := msgsCmd.Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return SessionState{}, fmt.Errorf("read session history: %w", err)
	}

	msgTTL, err := msgTTLCmd.Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return SessionState{}, fmt.Errorf("read session message ttl: %w", err)
	}

	summaryTTL, err := summaryTTLCmd.Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return SessionState{}, fmt.Errorf("read session summary ttl: %w", err)
	}

	msgs := make([]Message, 0, len(raw))
	for _, item := range raw {
		var msg Message
		if err := json.Unmarshal([]byte(item), &msg); err != nil {
			log.Printf("skipping malformed session message for %s: %v", sessionID, err)
			continue
		}
		msgs = append(msgs, msg)
	}

	state := SessionState{
		Summary:    strings.TrimSpace(summary),
		Messages:   msgs,
		TTLSeconds: int64(s.ttl.Seconds()),
	}
	if remaining := resolveRemainingTTL(msgTTL, summaryTTL); remaining > 0 {
		remSecs := int64(remaining.Seconds())
		if remSecs == 0 {
			remSecs = 1
		}
		expiresAt := time.Now().UTC().Add(remaining)
		state.RemainingTTLSeconds = remSecs
		state.ExpiresAt = &expiresAt
	}
	return state, nil
}

func resolveRemainingTTL(ttls ...time.Duration) time.Duration {
	var maxTTL time.Duration
	for _, d := range ttls {
		if d > maxTTL {
			maxTTL = d
		}
	}
	return maxTTL
}

func (s *RedisSessionStore) Append(ctx context.Context, sessionID string, msgs ...Message) error {
	sessionID = strings.TrimSpace(sessionID)
	if err := ValidateSessionID(sessionID); err != nil {
		return err
	}
	if len(msgs) == 0 {
		return nil
	}

	serialized := make([]interface{}, 0, len(msgs))
	now := time.Now().UTC()
	for _, msg := range msgs {
		msg.Role = strings.TrimSpace(msg.Role)
		msg.Content = strings.TrimSpace(msg.Content)
		if msg.Role == "" || msg.Content == "" {
			continue
		}
		if msg.Timestamp.IsZero() {
			msg.Timestamp = now
		}
		data, err := json.Marshal(msg)
		if err != nil {
			return fmt.Errorf("marshal session message: %w", err)
		}
		serialized = append(serialized, string(data))
	}
	if len(serialized) == 0 {
		return nil
	}

	key := s.sessionKey(sessionID)
	pipe := s.client.TxPipeline()
	pipe.RPush(ctx, key, serialized...)
	pipe.LTrim(ctx, key, -int64(s.maxMessages), -1)
	pipe.Expire(ctx, key, s.ttl)
	pipe.Expire(ctx, s.summaryKey(sessionID), s.ttl)

	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("append session messages: %w", err)
	}
	return nil
}

func (s *RedisSessionStore) Compact(ctx context.Context, sessionID string, summary string, keepRecent int) error {
	sessionID = strings.TrimSpace(sessionID)
	if err := ValidateSessionID(sessionID); err != nil {
		return err
	}
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return fmt.Errorf("summary is required for compaction")
	}

	msgKey := s.sessionKey(sessionID)
	sumKey := s.summaryKey(sessionID)

	pipe := s.client.TxPipeline()
	pipe.Set(ctx, sumKey, summary, s.ttl)
	if keepRecent > 0 {
		pipe.LTrim(ctx, msgKey, -int64(keepRecent), -1)
		pipe.Expire(ctx, msgKey, s.ttl)
	} else {
		pipe.Del(ctx, msgKey)
	}

	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("compact session %s: %w", sessionID, err)
	}
	return nil
}

func (s *RedisSessionStore) Delete(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if err := ValidateSessionID(sessionID); err != nil {
		return err
	}
	if err := s.client.Del(ctx, s.sessionKey(sessionID), s.summaryKey(sessionID)).Err(); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}
