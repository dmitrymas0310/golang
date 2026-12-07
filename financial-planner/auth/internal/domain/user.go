package domain

import (
	"context"
	"errors"
)

var (
	ErrValidation  = errors.New("email must be valid and password must contain 8–72 bytes")
	ErrExists      = errors.New("email already registered")
	ErrCredentials = errors.New("invalid email or password")
	ErrNotFound    = errors.New("user not found")
)

type User struct{ ID, Email, PasswordHash string }
type Users interface {
	Create(context.Context, User) error
	ByEmail(context.Context, string) (User, error)
}
