package ledger

import (
	"context"
	"database/sql"
	"time"

	"ledger/internal/cache"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
)

// Service публикует приложение Ledger для сборки gRPC-сервера и проверок готовности.
type Service interface {
	service.Service
	service.ReportService
	Check(context.Context) error
}

type applicationService struct {
	service.Service
	service.ReportService
	uncached service.Service
}

// Check bypasses caches so readiness continues to reflect PostgreSQL health.
func (s *applicationService) Check(ctx context.Context) error {
	_, err := s.uncached.ListBudgets(ctx)
	return err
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

func (legacyReportCache) Delete(ctx context.Context, key string) error {
	return cache.Delete(ctx, key)
}

var ErrValidation = service.ErrValidation

// NewService собирает PostgreSQL-реализацию приложения с переданным подключением.
// Подключение должно быть инициализировано; его жизненным циклом управляет клиент.
func NewService(connection *sql.DB) Service {
	return newService(connection, legacyReportCache{})
}

func newService(connection *sql.DB, cache service.BudgetCache) Service {
	uncached := service.New(
		pg.NewBudgetRepository(connection),
		pg.NewTransactionRepository(connection),
		pg.NewUnitOfWork(connection),
	)
	return &applicationService{
		Service:       service.WithBudgetCache(uncached, cache),
		uncached:      uncached,
		ReportService: service.NewReportService(pg.NewReportRepository(connection), cache),
	}
}
