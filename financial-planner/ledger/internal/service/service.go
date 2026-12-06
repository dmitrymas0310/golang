// Package service реализует сценарии приложения через доменные контракты.
package service

import (
	"context"
	"errors"
	"fmt"

	"ledger/internal/domain"
)

// Service — интерфейс приложения для Gateway и других клиентов.
type Service interface {
	SetBudget(ctx context.Context, budget domain.Budget) error
	ListBudgets(ctx context.Context) ([]domain.Budget, error)
	AddTransaction(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error)
	ImportTransactions(ctx context.Context, transactions []domain.Transaction, workers int) (domain.BulkImportResult, error)
	ListTransactions(ctx context.Context) ([]domain.Transaction, error)
}

type ledgerService struct {
	budgets      domain.BudgetRepository
	transactions domain.TransactionRepository
	unitOfWork   domain.UnitOfWork
}

// New принимает репозитории и механизм атомарного выполнения операций.
// Все зависимости обязательны; сервис не открывает БД и не содержит SQL.
func New(budgets domain.BudgetRepository, transactions domain.TransactionRepository, unitOfWork domain.UnitOfWork) Service {
	return &ledgerService{budgets: budgets, transactions: transactions, unitOfWork: unitOfWork}
}

func (s *ledgerService) SetBudget(ctx context.Context, budget domain.Budget) error {
	if err := budget.Validate(); err != nil {
		return &ValidationError{Cause: err}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.budgets.Upsert(ctx, budget)
}

func (s *ledgerService) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.budgets.List(ctx)
}

func (s *ledgerService) AddTransaction(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	if err := transaction.Validate(); err != nil {
		return domain.Transaction{}, &ValidationError{Cause: err}
	}
	if err := ctx.Err(); err != nil {
		return domain.Transaction{}, err
	}

	var created domain.Transaction
	err := s.unitOfWork.WithinTransaction(ctx, func(budgets domain.BudgetRepository, transactions domain.TransactionRepository) error {
		budget, err := budgets.GetByCategory(ctx, transaction.Category)
		if err != nil && !errors.Is(err, domain.ErrBudgetNotFound) {
			return fmt.Errorf("get transaction budget: %w", err)
		}
		// Отсутствие бюджета означает отсутствие лимита для категории.
		if err == nil {
			total, err := transactions.SumByCategory(ctx, transaction.Category)
			if err != nil {
				return fmt.Errorf("calculate category spending: %w", err)
			}
			exceeded, err := exceedsBudget(total, transaction.Amount, budget.Limit)
			if err != nil {
				return err
			}
			if exceeded {
				return domain.ErrBudgetExceeded
			}
		}
		created, err = transactions.Add(ctx, transaction)
		return err
	})
	if err != nil {
		return domain.Transaction{}, err
	}
	return created, nil
}

func (s *ledgerService) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.transactions.List(ctx)
}
