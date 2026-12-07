package pg

import (
	"context"
	"database/sql"
	"errors"

	"auth/internal/domain"

	"github.com/jackc/pgx/v5/pgconn"
)

type Users struct{ DB *sql.DB }

func (u Users) Create(ctx context.Context, user domain.User) error {
	_, err := u.DB.ExecContext(ctx, `INSERT INTO auth_users(id,email,password_hash) VALUES($1,$2,$3)`, user.ID, user.Email, user.PasswordHash)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return domain.ErrExists
	}
	return err
}
func (u Users) ByEmail(ctx context.Context, email string) (domain.User, error) {
	var user domain.User
	err := u.DB.QueryRowContext(ctx, `SELECT id,email,password_hash FROM auth_users WHERE email=$1`, email).Scan(&user.ID, &user.Email, &user.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return user, err
}
