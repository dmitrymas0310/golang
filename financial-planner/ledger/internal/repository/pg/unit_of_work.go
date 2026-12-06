package pg

import (
	"context"
	"database/sql"
	"fmt"

	"ledger/internal/domain"
)

type UnitOfWork struct {
	db *sql.DB
}

var _ domain.UnitOfWork = (*UnitOfWork)(nil)

func NewUnitOfWork(db *sql.DB) *UnitOfWork {
	return &UnitOfWork{db: db}
}

func (u *UnitOfWork) WithinTransaction(ctx context.Context, fn func(domain.BudgetRepository, domain.TransactionRepository) error) error {
	// После ожидания блокировки следующий запрос суммы должен видеть
	// изменения завершившейся транзакции: используем READ COMMITTED явно.
	tx, err := u.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin ledger transaction: %w", err)
	}
	defer tx.Rollback()
	budgets := &BudgetRepository{db: tx, lockForUpdate: true}
	if err := fn(budgets, NewTransactionRepository(tx)); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit ledger transaction: %w", err)
	}
	return nil
}
