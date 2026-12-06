package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"ledger"
	"ledger/testutil"
)

func TestImportTransactionsCancellationPostgreSQL(t *testing.T) {
	testutil.Database(t)
	application := ledger.NewService(ledger.DB)
	if err := application.SetBudget(t.Context(), ledger.Budget{Category: "Blocked", Limit: 100}); err != nil {
		t.Fatal(err)
	}
	lock, err := ledger.DB.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	var category string
	if err := lock.QueryRowContext(t.Context(), `SELECT category FROM budgets WHERE category = $1 FOR UPDATE`, "Blocked").Scan(&category); err != nil {
		t.Fatal(err)
	}
	var blockerPID int
	if err := lock.QueryRowContext(t.Context(), `SELECT pg_backend_pid()`).Scan(&blockerPID); err != nil {
		t.Fatal(err)
	}

	input := []ledger.Transaction{
		{Amount: 10, Category: "Free", Date: "2026-11-02"},
		{Amount: 0, Category: "Free", Date: "2026-11-02"},
		{Amount: 10, Category: "Blocked", Date: "2026-11-02"},
		{Amount: 10, Category: "Free", Date: "2026-11-02"},
		{Amount: 10, Category: "Free", Date: "2026-11-02"},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type outcome struct {
		summary ledger.BulkImportResult
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		summary, err := application.ImportTransactions(ctx, input, 1)
		done <- outcome{summary: summary, err: err}
	}()

	// Отменяем только после того, как PostgreSQL действительно ждёт нашу
	// блокировку: первый элемент уже закоммичен, второй отклонён валидацией.
	monitorCtx, stopMonitor := context.WithTimeout(t.Context(), 5*time.Second)
	defer stopMonitor()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		if err := ledger.DB.QueryRowContext(monitorCtx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_stat_activity
				WHERE $1::integer = ANY(pg_blocking_pids(pid))
			)`, blockerPID).Scan(&blocked); err != nil {
			t.Fatalf("wait for blocked import SQL: %v", err)
		}
		if blocked {
			break
		}
		select {
		case <-ticker.C:
		case <-monitorCtx.Done():
			t.Fatal("import did not reach blocked SQL")
		}
	}
	cancel()
	select {
	case got := <-done:
		if !errors.Is(got.err, context.Canceled) || got.summary.Accepted != 1 || got.summary.Rejected != 2 || len(got.summary.Errors) != 2 {
			t.Fatalf("partial summary = %+v, error = %v", got.summary, got.err)
		}
		for index, cause := range []error{ledger.ErrValidation, context.Canceled} {
			failure := got.summary.Errors[index]
			if failure.Index != index+1 || !errors.Is(failure.Err, cause) {
				t.Fatalf("failure = %+v, want index %d and %v", failure, index+1, cause)
			}
		}
	case <-time.After(2 * time.Second):
		// Освобождаем SQL-запрос перед выходом даже при потере контекста.
		_ = lock.Rollback()
		<-done
		t.Fatal("blocked import did not stop after cancellation")
	}
	stored, err := application.ListTransactions(t.Context())
	if err != nil || len(stored) != 1 || stored[0].Amount != 10 || stored[0].Category != "Free" {
		t.Fatalf("stored transactions = %v, error = %v", stored, err)
	}
}
