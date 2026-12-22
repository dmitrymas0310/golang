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
	CacheStats() service.CacheStats
}

type applicationService struct {
	service.Service
	service.ReportService
	uncached service.Service
	metrics  *service.CacheMetrics
}

func (s *applicationService) CacheStats() service.CacheStats {
	return s.metrics.Snapshot()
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

func (legacyReportCache) GetVersioned(ctx context.Context, key string) ([]byte, string, bool, error) {
	return cache.GetVersioned(ctx, key)
}

func (legacyReportCache) SetIfVersion(ctx context.Context, key string, value []byte, version string, ttl time.Duration) (bool, error) {
	return cache.SetIfVersion(ctx, key, value, version, ttl)
}

func (legacyReportCache) Invalidate(ctx context.Context, key string) error {
	return cache.Invalidate(ctx, key)
}

var ErrValidation = service.ErrValidation

// NewService собирает PostgreSQL-реализацию приложения с переданным подключением.
// Подключение должно быть инициализировано; его жизненным циклом управляет клиент.
func NewService(connection *sql.DB) Service {
	return newService(connection, legacyReportCache{})
}

type applicationCache interface {
	service.BudgetCache
	service.ReportCache
}

func newService(connection *sql.DB, cache applicationCache) Service {
	uncached := service.New(
		pg.NewBudgetRepository(connection),
		pg.NewTransactionRepository(connection),
		pg.NewUnitOfWork(connection),
	)
	metrics := new(service.CacheMetrics)
	return &applicationService{
		Service:       service.WithBudgetCache(uncached, cache, metrics),
		uncached:      uncached,
		metrics:       metrics,
		ReportService: service.NewReportService(pg.NewReportRepository(connection), cache),
	}
}
