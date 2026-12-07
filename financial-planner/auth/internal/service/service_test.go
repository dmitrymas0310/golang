package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"auth/internal/domain"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type memoryUsers struct {
	sync.Mutex
	users map[string]domain.User
}

func (m *memoryUsers) Create(ctx context.Context, u domain.User) error {
	m.Lock()
	defer m.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := m.users[u.Email]; ok {
		return domain.ErrExists
	}
	m.users[u.Email] = u
	return nil
}
func (m *memoryUsers) ByEmail(ctx context.Context, email string) (domain.User, error) {
	m.Lock()
	defer m.Unlock()
	u, ok := m.users[email]
	if !ok {
		return u, domain.ErrNotFound
	}
	return u, ctx.Err()
}
func TestRegisterAndLogin(t *testing.T) {
	users := &memoryUsers{users: map[string]domain.User{}}
	secret := "test-secret-at-least-thirty-two-bytes"
	s, err := New(users, secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	token, ttl, err := s.Register(t.Context(), " User@Example.com ", "password123")
	if err != nil || ttl != 3600 {
		t.Fatalf("register ttl=%d err=%v", ttl, err)
	}
	claims := new(jwt.RegisteredClaims)
	parsed, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return []byte(secret), nil }, jwt.WithAudience("financial-planner"), jwt.WithIssuer("financial-planner-auth"), jwt.WithExpirationRequired(), jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !parsed.Valid || len(claims.Subject) != 32 {
		t.Fatal(err)
	}
	user := users.users["user@example.com"]
	if user.PasswordHash == "password123" || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte("password123")) != nil {
		t.Fatal("password was not hashed")
	}
	if _, _, err = s.Register(t.Context(), "user@example.com", "password123"); !errors.Is(err, domain.ErrExists) {
		t.Fatal(err)
	}
	if _, _, err = s.Login(t.Context(), "USER@EXAMPLE.COM", "password123"); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"user@example.com", "missing@example.com"} {
		if _, _, err = s.Login(t.Context(), email, "wrongpass"); !errors.Is(err, domain.ErrCredentials) {
			t.Fatal(err)
		}
	}
	for _, email := range []string{"bad", "Name <user@example.com>"} {
		if _, _, err = s.Register(t.Context(), email, "password123"); !errors.Is(err, domain.ErrValidation) {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err = s.Register(ctx, "new@example.com", "password123"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestConfiguration(t *testing.T) {
	for _, secret := range []string{"", "short", "replace-this-with-a-long-random-secret"} {
		if _, err := New(nil, secret, time.Hour); err == nil {
			t.Fatal("accepted weak placeholder")
		}
	}
	if _, err := New(nil, "test-secret-at-least-thirty-two-bytes", 0); err == nil {
		t.Fatal("accepted invalid ttl")
	}
}
