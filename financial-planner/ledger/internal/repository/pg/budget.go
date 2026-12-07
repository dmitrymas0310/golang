package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"ledger/internal/domain"
)

type BudgetRepository struct {
	db            DBTX
	lockForUpdate bool
}

var _ domain.BudgetRepository = (*BudgetRepository)(nil)

func NewBudgetRepository(db DBTX) *BudgetRepository {
	return &BudgetRepository{db: db}
}

func (r *BudgetRepository) Upsert(ctx context.Context, budget domain.Budget) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO budgets(category, limit_amount, user_id) VALUES($1, $2, $3)
		ON CONFLICT(user_id, category) DO UPDATE SET limit_amount = EXCLUDED.limit_amount`,
		budget.Category, strconv.FormatFloat(budget.Limit, 'f', -1, 64), domain.UserID(ctx))
	if err != nil {
		return fmt.Errorf("set budget for category %q: %w", budget.Category, err)
	}
	return nil
}

func (r *BudgetRepository) GetByCategory(ctx context.Context, category string) (domain.Budget, error) {
	var budget domain.Budget
	query := `SELECT category, limit_amount FROM budgets WHERE category = $1 AND user_id = $2`
	if r.lockForUpdate {
		query += ` FOR UPDATE`
	}
	err := r.db.QueryRowContext(ctx, query, category, domain.UserID(ctx)).
		Scan(&budget.Category, &budget.Limit)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Budget{}, fmt.Errorf("get budget for category %q: %w", category, domain.ErrBudgetNotFound)
	}
	if err != nil {
		return domain.Budget{}, fmt.Errorf("get budget for category %q: %w", category, err)
	}
	return budget, nil
}

func (r *BudgetRepository) List(ctx context.Context) ([]domain.Budget, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT category, limit_amount FROM budgets WHERE user_id = $1 ORDER BY category`, domain.UserID(ctx))
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}
	defer rows.Close()

	result := make([]domain.Budget, 0)
	for rows.Next() {
		var budget domain.Budget
		if err := rows.Scan(&budget.Category, &budget.Limit); err != nil {
			return nil, fmt.Errorf("read budget: %w", err)
		}
		result = append(result, budget)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate budgets: %w", err)
	}
	return result, nil
}
