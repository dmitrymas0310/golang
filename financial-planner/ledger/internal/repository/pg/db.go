// Package pg реализует доменные репозитории на PostgreSQL.
package pg

import (
	"context"
	"database/sql"
)

// DBTX позволяет использовать репозиторий с пулом *sql.DB или внутри *sql.Tx.
// Создание подключения, управление транзакцией и её завершение — задача вызывающего кода.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}
