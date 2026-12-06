package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"ledger"
	"ledger/testutil"
)

// ACCESS EXCLUSIVE блокирует и чтение, и запись. Запрос должен завершиться
// по контексту, пока блокировка ещё удерживается другой SQL-транзакцией.
func TestRepositoriesCancelBlockedQueries(t *testing.T) {
	testutil.Database(t)
	for name, operation := range repositoryOperations(ledger.DB) {
		t.Run(name, func(t *testing.T) {
			for _, deadline := range []bool{false, true} {
				mode := "cancel"
				if deadline {
					mode = "deadline"
				}
				t.Run(mode, func(t *testing.T) {
					lock, err := ledger.DB.BeginTx(t.Context(), nil)
					if err != nil {
						t.Fatal(err)
					}
					defer lock.Rollback()
					if _, err := lock.ExecContext(t.Context(), `LOCK TABLE budgets, expenses IN ACCESS EXCLUSIVE MODE`); err != nil {
						t.Fatal(err)
					}

					ctx, cancel := context.WithCancel(t.Context())
					wantErr := context.Canceled
					if deadline {
						cancel()
						ctx, cancel = context.WithTimeout(t.Context(), 100*time.Millisecond)
						wantErr = context.DeadlineExceeded
					} else {
						timer := time.AfterFunc(100*time.Millisecond, cancel)
						defer timer.Stop()
					}
					defer cancel()
					result := make(chan error, 1)
					go func() { result <- operation(ctx) }()
					select {
					case err := <-result:
						if !errors.Is(err, wantErr) {
							t.Fatalf("error = %v, want %v", err, wantErr)
						}
					case <-time.After(2 * time.Second):
						// Освобождаем запрос перед выходом, даже если он потерял ctx.
						_ = lock.Rollback()
						<-result
						t.Fatal("SQL query ignored context cancellation while waiting for a lock")
					}
				})
			}
		})
	}
}
