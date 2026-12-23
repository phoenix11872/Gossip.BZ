package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryStore struct {
	mu       sync.Mutex
	users    map[string]UserRecord
	usersID  map[string]UserRecord
	sessions map[string]struct {
		userID    string
		expiresAt time.Time
	}
	pingErr error
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		users:   make(map[string]UserRecord),
		usersID: make(map[string]UserRecord),
		sessions: make(map[string]struct {
			userID    string
			expiresAt time.Time
		}),
	}
}

func (m *memoryStore) EnsureSchema(_ context.Context) error { return nil }

func (m *memoryStore) CreateUser(_ context.Context, rec UserRecord) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.users[rec.Username]; exists {
		return User{}, ErrUsernameTaken
	}
	m.users[rec.Username] = rec
	m.usersID[rec.ID] = rec
	return rec.User, nil
}

func (m *memoryStore) GetUserByUsername(_ context.Context, username string) (UserRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.users[username]
	if !ok {
		return UserRecord{}, ErrUserNotFound
	}
	return rec, nil
}

func (m *memoryStore) CreateSession(_ context.Context, tokenHash, userID string, expiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[tokenHash] = struct {
		userID    string
		expiresAt time.Time
	}{userID: userID, expiresAt: expiresAt}
	return nil
}

func (m *memoryStore) GetUserBySessionHash(_ context.Context, tokenHash string, now time.Time) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sess, ok := m.sessions[tokenHash]
	if !ok || !sess.expiresAt.After(now) {
		return User{}, ErrSessionNotFound
	}
	rec, ok := m.usersID[sess.userID]
	if !ok {
		return User{}, ErrSessionNotFound
	}
	return rec.User, nil
}

func (m *memoryStore) DeleteSession(_ context.Context, tokenHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, tokenHash)
	return nil
}

func (m *memoryStore) DeleteExpiredSessions(_ context.Context, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for hash, sess := range m.sessions {
		if !sess.expiresAt.After(now) {
			delete(m.sessions, hash)
		}
	}
	return nil
}

func (m *memoryStore) Ping(_ context.Context) error { return m.pingErr }
func (m *memoryStore) Close() error                 { return nil }

func TestNormalizeAndValidateUsername(t *testing.T) {
	got, err := NormalizeAndValidateUsername("  Alice_01-dev  ")
	if err != nil {
		t.Fatalf("expected valid username, got error: %v", err)
	}
	if got != "alice_01-dev" {
		t.Fatalf("expected normalized lowercase username, got %q", got)
	}

	for _, bad := range []string{"", "ab", "alice:bad", "alice space", strings.Repeat("a", 65)} {
		if _, err := NormalizeAndValidateUsername(bad); !errors.Is(err, ErrInvalidUsername) {
			t.Fatalf("expected ErrInvalidUsername for %q, got %v", bad, err)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("supersecret"); err != nil {
		t.Fatalf("expected valid password, got %v", err)
	}
	if err := ValidatePassword("short"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("expected ErrInvalidPassword for short password, got %v", err)
	}
	if err := ValidatePassword(strings.Repeat("x", 73)); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("expected ErrInvalidPassword for >72-byte password, got %v", err)
	}
}

func TestServiceRegisterLoginAuthenticateLogout(t *testing.T) {
	store := newMemoryStore()
	svc, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	ctx := context.Background()

	// Register
	sess, err := svc.Register(ctx, "Alice", "strongpass123")
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if sess.Token == "" || sess.User.Username != "alice" || sess.User.ID == "" {
		t.Fatalf("unexpected session from Register: %+v", sess)
	}

	// Duplicate username (case-insensitive)
	if _, err := svc.Register(ctx, "ALICE", "anotherpass123"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}

	// Authenticate active token
	user, err := svc.Authenticate(ctx, sess.Token)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if user.Username != "alice" {
		t.Fatalf("expected user alice, got %+v", user)
	}

	// Wrong password fails
	if _, err := svc.Login(ctx, "alice", "wrongpass123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}

	// Unknown user fails
	if _, err := svc.Login(ctx, "bob", "strongpass123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for unknown user, got %v", err)
	}

	// Login succeeds with valid credentials
	loginSess, err := svc.Login(ctx, "ALICE", "strongpass123")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if loginSess.Token == "" || loginSess.Token == sess.Token {
		t.Fatalf("expected fresh session token on login")
	}

	// Logout invalidates only the logged-out token
	if err := svc.Logout(ctx, sess.Token); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if _, err := svc.Authenticate(ctx, sess.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized after logout, got %v", err)
	}
	if _, err := svc.Authenticate(ctx, loginSess.Token); err != nil {
		t.Fatalf("expected second session to remain valid, got %v", err)
	}

	// Expiration invalidates session
	now = now.Add(2 * time.Hour)
	if _, err := svc.Authenticate(ctx, loginSess.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for expired session, got %v", err)
	}
}
