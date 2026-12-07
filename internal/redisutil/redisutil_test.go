package redisutil

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateIdentifier(t *testing.T) {
	sentinel := errors.New("invalid id")

	tests := []struct {
		name    string
		id      string
		maxLen  int
		wantErr bool
	}{
		{name: "valid uuid", id: "550e8400-e29b-41d4-a716-446655440000", maxLen: 128, wantErr: false},
		{name: "valid alphanumeric underscore hyphen", id: "user_42-dev", maxLen: 128, wantErr: false},
		{name: "trims surrounding whitespace", id: "  alice_1  ", maxLen: 128, wantErr: false},
		{name: "empty", id: "", maxLen: 128, wantErr: true},
		{name: "whitespace only", id: "   ", maxLen: 128, wantErr: true},
		{name: "colon rejected", id: "user:123", maxLen: 128, wantErr: true},
		{name: "wildcard rejected", id: "user*", maxLen: 128, wantErr: true},
		{name: "space inside rejected", id: "user 123", maxLen: 128, wantErr: true},
		{name: "exceeds max length", id: strings.Repeat("x", 11), maxLen: 10, wantErr: true},
		{name: "exact max length", id: strings.Repeat("x", 10), maxLen: 10, wantErr: false},
		{name: "default max length applied when <= 0", id: strings.Repeat("a", DefaultMaxIdentifierLen), maxLen: 0, wantErr: false},
		{name: "exceeds default max length", id: strings.Repeat("a", DefaultMaxIdentifierLen+1), maxLen: 0, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateIdentifier(tc.id, tc.maxLen, sentinel)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.id)
				}
				if !errors.Is(err, sentinel) {
					t.Fatalf("expected wrapped sentinel error, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.id, err)
			}
		})
	}
}
