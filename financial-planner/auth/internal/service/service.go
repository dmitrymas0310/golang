package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"time"

	"auth/internal/domain"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type Service struct {
	users  domain.Users
	secret []byte
	ttl    time.Duration
	dummy  []byte
}

func New(users domain.Users, secret string, ttl time.Duration) (*Service, error) {
	if len(secret) < 32 || strings.HasPrefix(secret, "replace-") {
		return nil, errors.New("JWT_SECRET must be a random secret of at least 32 bytes")
	}
	if ttl < time.Second || ttl > 24*time.Hour {
		return nil, errors.New("JWT_TTL must be between 1s and 24h")
	}
	dummy, err := bcrypt.GenerateFromPassword([]byte("not-a-real-user-password"), bcrypt.DefaultCost)
	return &Service{users: users, secret: []byte(secret), ttl: ttl, dummy: dummy}, err
}
func normalize(email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 || len(password) < 8 || len(password) > 72 {
		return "", domain.ErrValidation
	}
	return email, nil
}
func (s *Service) Register(ctx context.Context, email, password string) (string, int64, error) {
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	email, err := normalize(email, password)
	if err != nil {
		return "", 0, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", 0, err
	}
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return "", 0, err
	}
	user := domain.User{ID: hex.EncodeToString(id), Email: email, PasswordHash: string(hash)}
	if err = s.users.Create(ctx, user); err != nil {
		return "", 0, err
	}
	return s.token(user.ID)
}
func (s *Service) Login(ctx context.Context, email, password string) (string, int64, error) {
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	email, err := normalize(email, password)
	if err != nil {
		return "", 0, domain.ErrCredentials
	}
	user, err := s.users.ByEmail(ctx, email)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", 0, err
	}
	hash := []byte(user.PasswordHash)
	if errors.Is(err, domain.ErrNotFound) {
		hash = s.dummy
	}
	passwordErr := bcrypt.CompareHashAndPassword(hash, []byte(password))
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	if err != nil || passwordErr != nil {
		return "", 0, domain.ErrCredentials
	}
	return s.token(user.ID)
}
func (s *Service) token(id string) (string, int64, error) {
	now := time.Now()
	claims := jwt.RegisteredClaims{Subject: id, Issuer: "financial-planner-auth", Audience: jwt.ClaimStrings{"financial-planner"}, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl))}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	return token, int64(s.ttl / time.Second), err
}
