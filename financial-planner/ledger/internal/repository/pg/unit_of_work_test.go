package pg_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"ledger"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"ledger/testutil"
)

func TestUnitOfWork(t *testing.T) {
	wantErr := errors.New("reject operation")
	for _, callbackErr := range []error{nil, wantErr} {
		name := "commit"
		if callbackErr != nil {
			name = "rollback"
		}
		t.Run(name, func(t *testing.T) {
			testutil.Database(t)
			ctx := context.Background()
			err := pg.NewUnitOfWork(ledger.DB).WithinTransaction(ctx, func(budgets domain.BudgetRepository, transactions domain.TransactionRepository) error {
				if err := budgets.Upsert(ctx, domain.Budget{Category: "Food", Limit: 100}); err != nil {
					return err
				}
				if _, err := budgets.GetByCategory(ctx, "Food"); err != nil {
					return err
				}
				if _, err := transactions.Add(ctx, domain.Transaction{Amount: 10, Category: "Food", Date: "2026-11-02"}); err != nil {
					return err
				}
				return callbackErr
			})
			if !errors.Is(err, callbackErr) {
				t.Fatalf("unit of work error = %v, want %v", err, callbackErr)
			}
			budgets, err := pg.NewBudgetRepository(ledger.DB).List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			transactions, err := pg.NewTransactionRepository(ledger.DB).List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			wantCount := 1
			if callbackErr != nil {
				wantCount = 0
			}
			if len(budgets) != wantCount || len(transactions) != wantCount {
				t.Fatalf("after %s: budgets = %v, transactions = %v", name, budgets, transactions)
			}
		})
	}
}

func TestUnitOfWorkCanceledContext(t *testing.T) {
	connection, err := sql.Open("pgx", "postgres://localhost/repository_test?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = pg.NewUnitOfWork(connection).WithinTransaction(ctx, func(domain.BudgetRepository, domain.TransactionRepository) error {
		t.Fatal("callback called with canceled context")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestUnitOfWorkCanceledBeforeCommit(t *testing.T) {
	testutil.Database(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := pg.NewUnitOfWork(ledger.DB).WithinTransaction(ctx, func(budgets domain.BudgetRepository, transactions domain.TransactionRepository) error {
		if err := budgets.Upsert(ctx, domain.Budget{Category: "Food", Limit: 100}); err != nil {
			return err
		}
		if _, err := transactions.Add(ctx, domain.Transaction{Amount: 10, Category: "Food", Date: "2026-11-02"}); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	budgets, err := pg.NewBudgetRepository(ledger.DB).List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	transactions, err := pg.NewTransactionRepository(ledger.DB).List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(budgets) != 0 || len(transactions) != 0 {
		t.Fatalf("canceled operation persisted changes: budgets = %v, transactions = %v", budgets, transactions)
	}
}
