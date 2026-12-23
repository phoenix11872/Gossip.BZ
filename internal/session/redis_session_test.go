package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestValidateSessionID(t *testing.T) {
	tests := []struct {
		name    string
		id      string
		wantErr bool
	}{
		{name: "valid uuid", id: "550e8400-e29b-41d4-a716-446655440000", wantErr: false},
		{name: "valid alphanumeric underscore", id: "user_session_42", wantErr: false},
		{name: "empty", id: "", wantErr: true},
		{name: "whitespace only", id: "   ", wantErr: true},
		{name: "redis key separator colon", id: "abc:def", wantErr: true},
		{name: "spaces inside", id: "abc def", wantErr: true},
		{name: "wildcard star", id: "sess-*", wantErr: true},
		{name: "too long", id: strings.Repeat("a", maxSessionIDLen+1), wantErr: true},
		{name: "exact max length", id: strings.Repeat("a", maxSessionIDLen), wantErr: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateSessionID(tc.id)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.id)
				}
				if !errors.Is(err, ErrInvalidSessionID) {
					t.Fatalf("expected ErrInvalidSessionID, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.id, err)
			}
		})
	}
}

func TestNewRedisSessionStore_DefaultsAndValidation(t *testing.T) {
	if _, err := NewRedisSessionStore(nil, time.Hour, 10); err == nil {
		t.Fatalf("expected error when redis client is nil")
	}

	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer client.Close()

	store, err := NewRedisSessionStore(client, 0, 0)
	if err != nil {
		t.Fatalf("NewRedisSessionStore() error = %v", err)
	}
	if store.ttl != defaultSessionTTL {
		t.Fatalf("expected default ttl %v, got %v", defaultSessionTTL, store.ttl)
	}
	if store.maxMessages != defaultMaxMessages {
		t.Fatalf("expected default maxMessages %d, got %d", defaultMaxMessages, store.maxMessages)
	}
	if got := store.sessionKey("abc-123"); got != "session:abc-123:messages" {
		t.Fatalf("unexpected session key: %q", got)
	}
	if got := store.summaryKey("abc-123"); got != "session:abc-123:summary" {
		t.Fatalf("unexpected summary key: %q", got)
	}
}

func TestHistoryRangeStart(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer client.Close()

	store, err := NewRedisSessionStore(client, time.Hour, 20)
	if err != nil {
		t.Fatalf("NewRedisSessionStore() error = %v", err)
	}

	if got := store.historyRangeStart(6); got != -6 {
		t.Fatalf("expected -6, got %d", got)
	}
	if got := store.historyRangeStart(0); got != -20 {
		t.Fatalf("expected -20 when limit <= 0, got %d", got)
	}
	if got := store.historyRangeStart(50); got != -20 {
		t.Fatalf("expected clamped -20 when limit > maxMessages, got %d", got)
	}
}

func TestMessageJSONRoundTrip(t *testing.T) {
	ts := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	orig := Message{
		Role:      RoleUser,
		Content:   "How do I refresh the token?",
		Timestamp: ts,
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	var decoded Message
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if decoded.Role != orig.Role || decoded.Content != orig.Content || !decoded.Timestamp.Equal(orig.Timestamp) {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", decoded, orig)
	}
}

func TestResolveRemainingTTL(t *testing.T) {
	tests := []struct {
		name string
		ttls []time.Duration
		want time.Duration
	}{
		{name: "missing keys", ttls: []time.Duration{-2 * time.Nanosecond, -2 * time.Nanosecond}, want: 0},
		{name: "no expiry keys", ttls: []time.Duration{-1 * time.Nanosecond, -2 * time.Nanosecond}, want: 0},
		{name: "single active key", ttls: []time.Duration{45 * time.Minute, -2 * time.Nanosecond}, want: 45 * time.Minute},
		{name: "picks longest remaining ttl", ttls: []time.Duration{10 * time.Minute, 2 * time.Hour}, want: 2 * time.Hour},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveRemainingTTL(tc.ttls...); got != tc.want {
				t.Fatalf("resolveRemainingTTL(%v) = %v, want %v", tc.ttls, got, tc.want)
			}
		})
	}
}
