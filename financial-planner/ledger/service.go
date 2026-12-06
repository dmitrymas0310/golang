package ledger

import (
	"context"
	"database/sql"
	"time"

	"ledger/internal/cache"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
)

// Service публикует интерфейс приложения для другого Go-модуля — Gateway.
type Service interface {
	service.Service
	service.ReportService
}

type reportCache = service.ReportCache

type applicationService struct {
	service.Service
	service.ReportService
}

// legacyReportCache связывает старые вызовы с пакетным кешем; фабрика Open
// использует отдельный экземпляр, принадлежащий только созданному приложению.
type legacyReportCache struct{}

func (legacyReportCache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	return cache.Get(ctx, key)
}

func (legacyReportCache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return cache.Set(ctx, key, value, ttl)
}

var ErrValidation = service.ErrValidation

// NewService собирает PostgreSQL-реализацию приложения с переданным подключением.
// Подключение должно быть инициализировано; его жизненным циклом управляет клиент.
func NewService(connection *sql.DB) Service {
	return newService(connection, legacyReportCache{})
}

func newService(connection *sql.DB, cache reportCache) Service {
	return &applicationService{
		Service: service.New(
			pg.NewBudgetRepository(connection),
			pg.NewTransactionRepository(connection),
			pg.NewUnitOfWork(connection),
		),
		ReportService: service.NewReportService(pg.NewReportRepository(connection), cache),
	}
}
