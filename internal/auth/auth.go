package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"Gossipz.BZ/internal/redisutil"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const (
	DefaultSessionTTL = 24 * time.Hour
	minUsernameLen    = 3
	maxUsernameLen    = 64
	minPasswordLen    = 8
	maxPasswordBytes  = 72
	sessionTokenBytes = 32
)

var (
	ErrInvalidUsername    = errors.New("invalid username")
	ErrInvalidPassword    = errors.New("invalid password")
	ErrUsernameTaken      = errors.New("username already exists")
	ErrUserNotFound       = errors.New("user not found")
	ErrSessionNotFound    = errors.New("session not found")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrUnauthorized       = errors.New("unauthorized")
)

type User struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"createdAt"`
}

type UserRecord struct {
	User
	PasswordHash string
}

type Session struct {
	Token     string    `json:"-"`
	User      User      `json:"user"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type Store interface {
	EnsureSchema(ctx context.Context) error
	CreateUser(ctx context.Context, user UserRecord) (User, error)
	GetUserByUsername(ctx context.Context, username string) (UserRecord, error)
	CreateSession(ctx context.Context, tokenHash, userID string, expiresAt time.Time) error
	GetUserBySessionHash(ctx context.Context, tokenHash string, now time.Time) (User, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error
	Ping(ctx context.Context) error
	Close() error
}

type Service struct {
	store      Store
	sessionTTL time.Duration
	now        func() time.Time
}

func NewService(store Store, sessionTTL time.Duration) (*Service, error) {
	if store == nil {
		return nil, fmt.Errorf("auth store is required")
	}
	if sessionTTL <= 0 {
		sessionTTL = DefaultSessionTTL
	}
	return &Service{
		store:      store,
		sessionTTL: sessionTTL,
		now:        func() time.Time { return time.Now().UTC() },
	}, nil
}

func (s *Service) SessionTTL() time.Duration {
	return s.sessionTTL
}

func (s *Service) Ping(ctx context.Context) error {
	return s.store.Ping(ctx)
}

func NormalizeAndValidateUsername(raw string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if len(normalized) < minUsernameLen {
		return "", fmt.Errorf("%w: must be at least %d characters", ErrInvalidUsername, minUsernameLen)
	}
	if err := redisutil.ValidateIdentifier(normalized, maxUsernameLen, ErrInvalidUsername); err != nil {
		return "", err
	}
	return normalized, nil
}

func ValidatePassword(password string) error {
	if len(password) < minPasswordLen {
		return fmt.Errorf("%w: must be at least %d characters", ErrInvalidPassword, minPasswordLen)
	}
	if len(password) > maxPasswordBytes {
		return fmt.Errorf("%w: must not exceed %d bytes", ErrInvalidPassword, maxPasswordBytes)
	}
	return nil
}

func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func generateSessionToken() (string, error) {
	buf := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func (s *Service) Register(ctx context.Context, username, password string) (Session, error) {
	normalized, err := NormalizeAndValidateUsername(username)
	if err != nil {
		return Session{}, err
	}
	if err := ValidatePassword(password); err != nil {
		return Session{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return Session{}, fmt.Errorf("hash password: %w", err)
	}

	now := s.now()
	created, err := s.store.CreateUser(ctx, UserRecord{
		User: User{
			ID:        uuid.NewString(),
			Username:  normalized,
			CreatedAt: now,
		},
		PasswordHash: string(hash),
	})
	if err != nil {
		return Session{}, err
	}

	return s.issueSession(ctx, created, now)
}

func (s *Service) Login(ctx context.Context, username, password string) (Session, error) {
	normalized, err := NormalizeAndValidateUsername(username)
	if err != nil || password == "" || len(password) > maxPasswordBytes {
		return Session{}, ErrInvalidCredentials
	}

	rec, err := s.store.GetUserByUsername(ctx, normalized)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return Session{}, ErrInvalidCredentials
		}
		return Session{}, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(rec.PasswordHash), []byte(password)); err != nil {
		return Session{}, ErrInvalidCredentials
	}

	return s.issueSession(ctx, rec.User, s.now())
}

func (s *Service) Authenticate(ctx context.Context, rawToken string) (User, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return User{}, ErrUnauthorized
	}

	user, err := s.store.GetUserBySessionHash(ctx, HashToken(rawToken), s.now())
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return User{}, ErrUnauthorized
		}
		return User{}, err
	}
	return user, nil
}

func (s *Service) Logout(ctx context.Context, rawToken string) error {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil
	}
	return s.store.DeleteSession(ctx, HashToken(rawToken))
}

func (s *Service) issueSession(ctx context.Context, user User, now time.Time) (Session, error) {
	token, err := generateSessionToken()
	if err != nil {
		return Session{}, err
	}
	expiresAt := now.Add(s.sessionTTL)
	if err := s.store.CreateSession(ctx, HashToken(token), user.ID, expiresAt); err != nil {
		return Session{}, fmt.Errorf("create session: %w", err)
	}
	return Session{
		Token:     token,
		User:      user,
		ExpiresAt: expiresAt,
	}, nil
}

type userContextKey struct{}

func WithUser(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, userContextKey{}, user)
}

func UserFromContext(ctx context.Context) (User, bool) {
	if ctx == nil {
		return User{}, false
	}
	user, ok := ctx.Value(userContextKey{}).(User)
	return user, ok
}
