package pg_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"ledger"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"ledger/testutil"
)

func TestBudgetRepository(t *testing.T) {
	testutil.Database(t)
	ctx := context.Background()
	repository := pg.NewBudgetRepository(ledger.DB)
	if got, err := repository.List(ctx); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty budgets = %v, error = %v", got, err)
	}
	if _, err := repository.GetByCategory(ctx, "missing"); !errors.Is(err, domain.ErrBudgetNotFound) {
		t.Fatalf("missing budget error = %v, want ErrBudgetNotFound", err)
	}
	for _, budget := range []domain.Budget{
		{Category: "Transport", Limit: 500},
		{Category: "Food's budget", Limit: 100},
		{Category: "Food's budget", Limit: 250.25},
	} {
		if err := repository.Upsert(ctx, budget); err != nil {
			t.Fatal(err)
		}
	}
	want := domain.Budget{Category: "Food's budget", Limit: 250.25}
	if got, err := repository.GetByCategory(ctx, want.Category); err != nil || got != want {
		t.Fatalf("budget = %v, error = %v, want %v", got, err, want)
	}
	wantList := []domain.Budget{want, {Category: "Transport", Limit: 500}}
	if got, err := repository.List(ctx); err != nil || !reflect.DeepEqual(got, wantList) {
		t.Fatalf("budgets = %v, error = %v, want %v", got, err, wantList)
	}
}

func TestTransactionRepository(t *testing.T) {
	testutil.Database(t)
	ctx := context.Background()
	repository := pg.NewTransactionRepository(ledger.DB)
	if got, err := repository.List(ctx); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty expenses = %v, error = %v", got, err)
	}
	if got, err := repository.SumByCategory(ctx, "missing"); err != nil || got != 0 {
		t.Fatalf("empty category sum = %v, error = %v", got, err)
	}
	// Репозиторий только сохраняет данные; бюджет проверяет бизнес-логика.
	if err := pg.NewBudgetRepository(ledger.DB).Upsert(ctx, domain.Budget{Category: "Food", Limit: 0.01}); err != nil {
		t.Fatal(err)
	}
	var created []domain.Transaction
	for _, transaction := range []domain.Transaction{
		{ID: 999, Amount: 0.1, Category: "Food", Description: "breakfast", Date: "2026-10-01"},
		{Amount: 0.2, Category: "Food", Description: "lunch", Date: "2026-11-02"},
		{Amount: 5.005, Category: "Transport", Date: "2026-11-02"},
	} {
		got, err := repository.Add(ctx, transaction)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID <= 0 || got.ID == 999 || got.Category != transaction.Category || got.Description != transaction.Description || got.Date != transaction.Date {
			t.Fatalf("unexpected saved expense: %v", got)
		}
		created = append(created, got)
	}
	if created[0].Amount != 0.1 || created[1].Amount != 0.2 || created[2].Amount != 5.01 {
		t.Fatalf("unexpected stored NUMERIC amounts: %v", created)
	}
	if _, err := ledger.DB.ExecContext(ctx, `UPDATE expenses SET description = NULL WHERE id = $1`, created[1].ID); err != nil {
		t.Fatal(err)
	}
	created[1].Description = ""
	want := []domain.Transaction{created[2], created[1], created[0]}
	if got, err := repository.List(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("expenses = %v, error = %v, want %v", got, err, want)
	}
	for category, total := range map[string]float64{"Food": 0.3, "Transport": 5.01, "missing": 0} {
		if got, err := repository.SumByCategory(ctx, category); err != nil || got != total {
			t.Fatalf("sum for %q = %v, error = %v, want %v", category, got, err, total)
		}
	}
}

func TestRepositoriesShareTransaction(t *testing.T) {
	testutil.Database(t)
	ctx := context.Background()
	tx, err := ledger.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	budgets := pg.NewBudgetRepository(tx)
	expenses := pg.NewTransactionRepository(tx)
	budget := domain.Budget{Category: "Food", Limit: 100}
	if err := budgets.Upsert(ctx, budget); err != nil {
		t.Fatal(err)
	}
	if got, err := budgets.GetByCategory(ctx, budget.Category); err != nil || got != budget {
		t.Fatalf("budget inside transaction = %v, error = %v", got, err)
	}
	if _, err := expenses.Add(ctx, domain.Transaction{Amount: 10, Category: "Food", Date: "2026-11-02"}); err != nil {
		t.Fatal(err)
	}
	if got, err := expenses.SumByCategory(ctx, "Food"); err != nil || got != 10 {
		t.Fatalf("sum inside transaction = %v, error = %v", got, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.NewBudgetRepository(ledger.DB).GetByCategory(ctx, "Food"); !errors.Is(err, domain.ErrBudgetNotFound) {
		t.Fatalf("budget survived rollback: %v", err)
	}
	if got, err := pg.NewTransactionRepository(ledger.DB).List(ctx); err != nil || len(got) != 0 {
		t.Fatalf("expenses after rollback = %v, error = %v", got, err)
	}
}

func TestRepositoriesCanceledContext(t *testing.T) {
	// sql.Open не устанавливает соединение. Отменённый контекст должен быть
	// возвращён всеми методами без обращения к запущенной PostgreSQL.
	connection, err := sql.Open("pgx", "postgres://localhost/repository_test?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for name, operation := range repositoryOperations(connection) {
		t.Run(name, func(t *testing.T) {
			if err := operation(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
		})
	}
}

func TestRepositoriesQueryErrors(t *testing.T) {
	testutil.Database(t)
	if _, err := ledger.DB.ExecContext(t.Context(), `DROP TABLE expenses, budgets`); err != nil {
		t.Fatal(err)
	}
	for name, operation := range repositoryOperations(ledger.DB) {
		t.Run(name, func(t *testing.T) {
			err := operation(context.Background())
			if err == nil || errors.Is(err, domain.ErrBudgetNotFound) {
				t.Fatalf("error = %v, want database error", err)
			}
		})
	}
}

func repositoryOperations(connection *sql.DB) map[string]func(context.Context) error {
	budgets := pg.NewBudgetRepository(connection)
	expenses := pg.NewTransactionRepository(connection)
	reports := pg.NewReportRepository(connection)
	return map[string]func(context.Context) error{
		"budget upsert": func(ctx context.Context) error {
			return budgets.Upsert(ctx, domain.Budget{Category: "Food", Limit: 100})
		},
		"budget get": func(ctx context.Context) error {
			_, err := budgets.GetByCategory(ctx, "Food")
			return err
		},
		"budget list": func(ctx context.Context) error {
			_, err := budgets.List(ctx)
			return err
		},
		"expense add": func(ctx context.Context) error {
			_, err := expenses.Add(ctx, domain.Transaction{Amount: 10, Category: "Food", Date: "2026-11-02"})
			return err
		},
		"expense list": func(ctx context.Context) error {
			_, err := expenses.List(ctx)
			return err
		},
		"report categories": func(ctx context.Context) error {
			_, err := reports.Categories(ctx, "2026-11-01", "2026-11-30")
			return err
		},
		"report sum": func(ctx context.Context) error {
			_, err := reports.SumByCategory(ctx, "Food", "2026-11-01", "2026-11-30")
			return err
		},
		"expense sum": func(ctx context.Context) error {
			_, err := expenses.SumByCategory(ctx, "Food")
			return err
		},
	}
}
