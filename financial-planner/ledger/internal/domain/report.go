package domain

import (
	"context"
	"errors"
)

var ErrInvalidReportRange = errors.New("invalid report date range")

type ReportSummary struct {
	Category string  `json:"category"`
	Total    float64 `json:"total"`
}

// ReportRepository предоставляет данные для расчёта отчёта за включённый интервал.
// Даты передаются в формате YYYY-MM-DD. Реализация должна поддерживать
// конкурентные вызовы и учитывать отмену переданного контекста.
type ReportRepository interface {
	// Categories возвращает уникальные категории расходов за период.
	Categories(ctx context.Context, from, to string) ([]string, error)
	// SumByCategory возвращает сумму расходов категории за период, без расходов — 0.
	SumByCategory(ctx context.Context, category, from, to string) (float64, error)
}
