package ledger

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"

	"ledger/internal/db"
)

// DB оставлен для совместимости пакетных функций и старых тестов.
// Deprecated: новые клиенты используют Open и возвращённый интерфейс Service.
var DB *sql.DB

var ErrDatabaseNotInitialized = errors.New("ledger database is not initialized")

const databaseTimeout = 5 * time.Second

// InitDB инициализирует глобальные ресурсы старого API.
// Deprecated: используйте Open, возвращающий сервис и функцию закрытия ресурсов.
func InitDB(ctx context.Context) error {
	connection, err := db.Open(ctx)
	if err != nil {
		return err
	}
	DB = connection
	// Кеш пакетного API не используется экземплярами, созданными Open.
	if err := InitCache(ctx); err != nil {
		log.Printf("Redis cache unavailable; reports will use PostgreSQL: %v", err)
	}
	return nil
}

func database() (*sql.DB, error) {
	if DB == nil {
		return nil, ErrDatabaseNotInitialized
	}
	return DB, nil
}
