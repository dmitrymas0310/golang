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

// ReportRepository возвращает суммы расходов по категориям за включённый интервал.
// Даты передаются в формате YYYY-MM-DD. Результат отсортирован по категории;
// при отсутствии расходов возвращается пустой срез.
type ReportRepository interface {
	Summary(ctx context.Context, from, to string) ([]ReportSummary, error)
}
