package ledger

import (
	"context"
	"database/sql"
	"log"
	"sync"

	"ledger/internal/cache"
	"ledger/internal/db"
)

// Open читает настройки окружения, проверяет подключение к PostgreSQL с ctx
// и собирает приложение. Миграции выполняются отдельно, до запуска.
// Возвращённая closeFn освобождает только ресурсы этого экземпляра.
// При ошибке сервис и closeFn равны nil, открытые ресурсы уже закрыты.
func Open(ctx context.Context) (Service, func(), error) {
	return openWithDatabase(ctx, db.Open)
}

func openWithDatabase(ctx context.Context, connect func(context.Context) (*sql.DB, error)) (Service, func(), error) {
	connection, err := connect(ctx)
	if err != nil {
		return nil, nil, err
	}
	redisCache, err := cache.New(ctx)
	if err != nil {
		log.Printf("Redis cache unavailable; reports will use PostgreSQL: %v", err)
	}
	// Отмена запуска фатальна, даже если она произошла во время необязательного Redis PING.
	if err := ctx.Err(); err != nil {
		redisCache.Close()
		connection.Close()
		return nil, nil, err
	}
	application := newService(connection, redisCache)
	var once sync.Once
	closeFn := func() {
		once.Do(func() {
			if err := redisCache.Close(); err != nil {
				log.Printf("close Ledger Redis: %v", err)
			}
			if err := connection.Close(); err != nil {
				log.Printf("close Ledger PostgreSQL: %v", err)
			}
		})
	}
	return application, closeFn, nil
}
