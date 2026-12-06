package pg

import (
	"context"
	"fmt"
	"time"

	"ledger/internal/domain"
)

type ReportRepository struct {
	db DBTX
}

var _ domain.ReportRepository = (*ReportRepository)(nil)

func NewReportRepository(db DBTX) *ReportRepository {
	return &ReportRepository{db: db}
}

func (r *ReportRepository) Summary(ctx context.Context, from, to string) ([]domain.ReportSummary, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := r.db.QueryContext(queryCtx, `
		SELECT category, SUM(amount) FROM expenses
		WHERE date >= $1 AND date <= $2
		GROUP BY category ORDER BY category`, from, to)
	if err != nil {
		return nil, fmt.Errorf("query report summary: %w", err)
	}
	defer rows.Close()
	summary := make([]domain.ReportSummary, 0)
	for rows.Next() {
		var row domain.ReportSummary
		if err := rows.Scan(&row.Category, &row.Total); err != nil {
			return nil, fmt.Errorf("read report summary: %w", err)
		}
		summary = append(summary, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate report summary: %w", err)
	}
	return summary, nil
}
