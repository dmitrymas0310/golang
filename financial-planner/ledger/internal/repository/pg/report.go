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

func (r *ReportRepository) Categories(ctx context.Context, from, to string) ([]string, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := r.db.QueryContext(queryCtx, `
		SELECT DISTINCT category FROM expenses
		WHERE date >= $1 AND date <= $2 AND user_id = $3
		ORDER BY category`, from, to, domain.UserID(ctx))
	if err != nil {
		return nil, fmt.Errorf("query report categories: %w", err)
	}
	defer rows.Close()
	categories := make([]string, 0)
	for rows.Next() {
		var category string
		if err := rows.Scan(&category); err != nil {
			return nil, fmt.Errorf("read report category: %w", err)
		}
		categories = append(categories, category)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate report categories: %w", err)
	}
	return categories, nil
}

func (r *ReportRepository) SumByCategory(ctx context.Context, category, from, to string) (float64, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var total float64
	err := r.db.QueryRowContext(queryCtx, `
		SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE category = $1 AND date >= $2 AND date <= $3 AND user_id = $4`, category, from, to, domain.UserID(ctx)).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("sum report for category %q: %w", category, err)
	}
	return total, nil
}
