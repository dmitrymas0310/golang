package ledger

import (
	"context"

	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
)

const ReportCacheTTL = service.ReportCacheTTL

var ErrInvalidReportRange = domain.ErrInvalidReportRange

type ReportSummary = domain.ReportSummary

// GetReportSummary сохранена для совместимости пакетного API.
func GetReportSummary(ctx context.Context, from, to string) ([]ReportSummary, error) {
	return service.NewReportService(legacyReportRepository{}, legacyReportCache{}).GetReportSummary(ctx, from, to)
}

// Разрешаем глобальное подключение только при фактическом чтении хранилища:
// валидация диапазона и попадание в кеш не требуют инициализированной БД.
type legacyReportRepository struct{}

func (legacyReportRepository) Summary(ctx context.Context, from, to string) ([]domain.ReportSummary, error) {
	connection, err := database()
	if err != nil {
		return nil, err
	}
	return pg.NewReportRepository(connection).Summary(ctx, from, to)
}
