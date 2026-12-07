package pg

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"ledger/internal/domain"
)

type TransactionRepository struct {
	db DBTX
}

var _ domain.TransactionRepository = (*TransactionRepository)(nil)

func NewTransactionRepository(db DBTX) *TransactionRepository {
	return &TransactionRepository{db: db}
}

func (r *TransactionRepository) Add(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	var date time.Time
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO expenses(amount, category, description, date, user_id) VALUES($1, $2, $3, $4, $5)
		RETURNING id, amount, date`,
		strconv.FormatFloat(transaction.Amount, 'f', -1, 64), transaction.Category, transaction.Description, transaction.Date, domain.UserID(ctx)).
		Scan(&transaction.ID, &transaction.Amount, &date)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("insert expense: %w", err)
	}
	transaction.Date = date.Format(time.DateOnly)
	return transaction, nil
}

func (r *TransactionRepository) List(ctx context.Context) ([]domain.Transaction, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, amount, category, description, date FROM expenses WHERE user_id = $1 ORDER BY date DESC, id DESC`, domain.UserID(ctx))
	if err != nil {
		return nil, fmt.Errorf("list expenses: %w", err)
	}
	defer rows.Close()
	result := make([]domain.Transaction, 0)
	for rows.Next() {
		var transaction domain.Transaction
		var description sql.NullString
		var date time.Time
		if err := rows.Scan(&transaction.ID, &transaction.Amount, &transaction.Category, &description, &date); err != nil {
			return nil, fmt.Errorf("read expense: %w", err)
		}
		transaction.Description = description.String
		transaction.Date = date.Format(time.DateOnly)
		result = append(result, transaction)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate expenses: %w", err)
	}
	return result, nil
}

func (r *TransactionRepository) SumByCategory(ctx context.Context, category string) (float64, error) {
	var total float64
	err := r.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE category = $1 AND user_id = $2`, category, domain.UserID(ctx)).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("sum expenses for category %q: %w", category, err)
	}
	return total, nil
}
