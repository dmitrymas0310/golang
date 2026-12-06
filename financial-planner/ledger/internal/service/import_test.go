package service_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"ledger/internal/domain"
	"ledger/internal/service"
)

func importService(budgets domain.BudgetRepository, transactions domain.TransactionRepository) service.Service {
	return service.New(budgetStub{}, transactionStub{}, unitOfWorkStub(func(_ context.Context, fn func(domain.BudgetRepository, domain.TransactionRepository) error) error {
		return fn(budgets, transactions)
	}))
}

func noImportBudget() budgetStub {
	return budgetStub{get: func(context.Context, string) (domain.Budget, error) {
		return domain.Budget{}, domain.ErrBudgetNotFound
	}}
}

func importTransactions(count int) []domain.Transaction {
	transactions := make([]domain.Transaction, count)
	for i := range transactions {
		transactions[i] = domain.Transaction{Amount: 10, Category: "Food", Date: "2026-11-02"}
	}
	return transactions
}

func TestImportTransactionsMixedResults(t *testing.T) {
	t.Parallel()
	storageErr := errors.New("storage failed")
	budgets := budgetStub{get: func(_ context.Context, category string) (domain.Budget, error) {
		if category == "Limited" {
			return domain.Budget{Category: category, Limit: 10}, nil
		}
		return domain.Budget{}, domain.ErrBudgetNotFound
	}}
	expenses := transactionStub{
		sum: func(context.Context, string) (float64, error) { return 10, nil },
		add: func(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
			if transaction.Category == "Broken" {
				return domain.Transaction{}, storageErr
			}
			return transaction, nil
		},
	}
	input := importTransactions(5)
	input[1].Amount = 0
	input[2].Category = "Limited"
	input[3].Category = "Broken"
	result, err := importService(budgets, expenses).ImportTransactions(t.Context(), input, 3)
	if err != nil || result.Accepted != 2 || result.Rejected != 3 || len(result.Errors) != 3 {
		t.Fatalf("result = %+v, error = %v", result, err)
	}
	for i, wantErr := range []error{service.ErrValidation, domain.ErrBudgetExceeded, storageErr} {
		if result.Errors[i].Index != i+1 || !errors.Is(result.Errors[i].Err, wantErr) {
			t.Fatalf("failure %d = %+v, want index %d and %v", i, result.Errors[i], i+1, wantErr)
		}
	}
}

func TestImportTransactionsConcurrentSummaries(t *testing.T) {
	t.Parallel()
	const count = 512
	storageErr := errors.New("insert failed")
	input := importTransactions(count)
	wantErrors := make([]domain.BulkImportError, 0)
	for index := range input {
		input[index].Amount = float64(index + 1)
		switch {
		case index%5 == 0:
			input[index].Amount = 0
			wantErrors = append(wantErrors, domain.BulkImportError{Index: index, Err: service.ErrValidation})
		case (index+1)%3 == 0:
			wantErrors = append(wantErrors, domain.BulkImportError{Index: index, Err: storageErr})
		}
	}
	expenses := transactionStub{add: func(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
		if int(transaction.Amount)%3 == 0 {
			return domain.Transaction{}, storageErr
		}
		return transaction, nil
	}}
	application := importService(noImportBudget(), expenses)
	type outcome struct {
		workers int
		summary domain.BulkImportResult
		err     error
	}
	// Несколько импортов используют один сервис: их счётчики и ошибки
	// должны оставаться независимыми при разном числе воркеров.
	workerCounts := []int{1, service.DefaultImportWorkers, service.MaxImportWorkers}
	results := make(chan outcome, len(workerCounts))
	for _, workers := range workerCounts {
		go func() {
			summary, err := application.ImportTransactions(t.Context(), input, workers)
			results <- outcome{workers: workers, summary: summary, err: err}
		}()
	}
	for range workerCounts {
		select {
		case got := <-results:
			if got.err != nil || got.summary.Accepted != count-len(wantErrors) || got.summary.Rejected != len(wantErrors) || len(got.summary.Errors) != len(wantErrors) {
				t.Fatalf("workers %d: inconsistent counts: %+v, error = %v", got.workers, got.summary, got.err)
			}
			for index, want := range wantErrors {
				failure := got.summary.Errors[index]
				if failure.Index != want.Index || !errors.Is(failure.Err, want.Err) {
					t.Fatalf("workers %d: failure %d = %+v, want %+v", got.workers, index, failure, want)
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent imports did not finish")
		}
	}
}

func TestImportTransactionsBoundedConcurrency(t *testing.T) {
	t.Parallel()
	const workers = 4
	type contextKey struct{}
	ctx := context.WithValue(t.Context(), contextKey{}, "import")
	started := make(chan struct{}, 20)
	release := make(chan struct{})
	var active, peak, processed atomic.Int32
	expenses := transactionStub{add: func(got context.Context, transaction domain.Transaction) (domain.Transaction, error) {
		if got != ctx || got.Value(contextKey{}) != "import" {
			t.Error("worker lost the caller's context")
		}
		current := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); current > old; old = peak.Load() {
			if peak.CompareAndSwap(old, current) {
				break
			}
		}
		started <- struct{}{}
		<-release
		processed.Add(1)
		return transaction, nil
	}}
	application := importService(noImportBudget(), expenses)
	done := make(chan struct{})
	go func() {
		defer close(done)
		result, err := application.ImportTransactions(ctx, importTransactions(20), workers)
		if err != nil || result.Accepted != 20 || result.Rejected != 0 || result.Errors == nil || len(result.Errors) != 0 {
			t.Errorf("result = %+v, error = %v", result, err)
		}
	}()
	for i := 0; i < workers; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("workers did not start concurrently")
		}
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("import did not finish")
	}
	if peak.Load() != workers || active.Load() != 0 || processed.Load() != 20 {
		t.Fatalf("peak = %d, active = %d, processed = %d", peak.Load(), active.Load(), processed.Load())
	}
}

func TestImportTransactionsCancellationWaitsForWorkers(t *testing.T) {
	t.Parallel()
	for _, deadline := range []bool{false, true} {
		name := "cancel"
		if deadline {
			name = "deadline"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			wantErr := context.Canceled
			if deadline {
				cancel()
				ctx, cancel = context.WithTimeout(t.Context(), 200*time.Millisecond)
				wantErr = context.DeadlineExceeded
			}
			defer cancel()
			started := make(chan struct{}, 3)
			var completed atomic.Int32
			expenses := transactionStub{add: func(got context.Context, _ domain.Transaction) (domain.Transaction, error) {
				defer completed.Add(1)
				started <- struct{}{}
				<-got.Done()
				return domain.Transaction{}, got.Err()
			}}
			type outcome struct {
				summary domain.BulkImportResult
				err     error
			}
			done := make(chan outcome, 1)
			go func() {
				summary, err := importService(noImportBudget(), expenses).ImportTransactions(ctx, importTransactions(100), 3)
				done <- outcome{summary: summary, err: err}
			}()
			for i := 0; i < 3; i++ {
				select {
				case <-started:
				case <-time.After(5 * time.Second):
					t.Fatal("workers did not start")
				}
			}
			if !deadline {
				cancel()
			}
			select {
			case got := <-done:
				if !errors.Is(got.err, wantErr) || completed.Load() != 3 || got.summary.Accepted != 0 || got.summary.Rejected != 3 || len(got.summary.Errors) != 3 {
					t.Fatalf("summary = %+v, error = %v, completed = %d, want %v and 3 rejected", got.summary, got.err, completed.Load(), wantErr)
				}
				for index, failure := range got.summary.Errors {
					if failure.Index != index || !errors.Is(failure.Err, wantErr) {
						t.Fatalf("canceled operation lost its index or cause: %+v", failure)
					}
				}
			case <-time.After(5 * time.Second):
				t.Fatal("import ignored cancellation")
			}
		})
	}
}

func TestImportTransactionsPartialSummaryOnCancellation(t *testing.T) {
	t.Parallel()
	for _, deadline := range []bool{false, true} {
		name := "cancel"
		if deadline {
			name = "deadline"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				wantErr := context.Canceled
				if deadline {
					cancel()
					ctx, cancel = context.WithTimeout(t.Context(), time.Second)
					wantErr = context.DeadlineExceeded
				}
				defer cancel()
				var attempts atomic.Int32
				blocked := make(chan struct{})
				expenses := transactionStub{add: func(got context.Context, transaction domain.Transaction) (domain.Transaction, error) {
					attempts.Add(1)
					if got != ctx {
						t.Error("database operation lost the import context")
					}
					if transaction.Amount == 3 {
						close(blocked)
						<-got.Done()
						return domain.Transaction{}, got.Err()
					}
					return transaction, nil
				}}
				input := importTransactions(5)
				input[0].Amount = 1
				input[1].Amount = 0
				input[2].Amount = 3
				type outcome struct {
					summary domain.BulkImportResult
					err     error
				}
				done := make(chan outcome, 1)
				go func() {
					summary, err := importService(noImportBudget(), expenses).ImportTransactions(ctx, input, 1)
					done <- outcome{summary: summary, err: err}
				}()
				synctest.Wait()
				select {
				case <-blocked:
				default:
					t.Fatal("import did not reach the blocking operation")
				}
				if deadline {
					time.Sleep(time.Second)
				} else {
					cancel()
				}
				synctest.Wait()
				got := <-done
				if !errors.Is(got.err, wantErr) || got.summary.Accepted != 1 || got.summary.Rejected != 2 || len(got.summary.Errors) != 2 || attempts.Load() != 2 {
					t.Fatalf("partial summary = %+v, error = %v, database attempts = %d", got.summary, got.err, attempts.Load())
				}
				for index, cause := range []error{service.ErrValidation, wantErr} {
					failure := got.summary.Errors[index]
					if failure.Index != index+1 || !errors.Is(failure.Err, cause) {
						t.Fatalf("partial error lost its index or cause: %+v", failure)
					}
				}
			})
		})
	}
}

func TestImportTransactionsKeepsCommittedResultAfterCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var commits atomic.Int32
	expenses := transactionStub{add: func(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
		return transaction, nil
	}}
	unitOfWork := unitOfWorkStub(func(_ context.Context, fn func(domain.BudgetRepository, domain.TransactionRepository) error) error {
		if err := fn(noImportBudget(), expenses); err != nil {
			return err
		}
		// Моделируем отмену сразу после успешного commit, до передачи исхода.
		commits.Add(1)
		cancel()
		return nil
	})
	summary, err := service.New(budgetStub{}, transactionStub{}, unitOfWork).ImportTransactions(ctx, importTransactions(5), 1)
	if !errors.Is(err, context.Canceled) || commits.Load() != 1 || summary.Accepted != 1 || summary.Rejected != 0 || summary.Errors == nil || len(summary.Errors) != 0 {
		t.Fatalf("committed result lost: summary = %+v, error = %v, commits = %d", summary, err, commits.Load())
	}
}

func TestImportTransactionsEmptyAndInvalidOptions(t *testing.T) {
	t.Parallel()
	application := service.New(budgetStub{}, transactionStub{}, nil)
	for _, workers := range []int{1, service.DefaultImportWorkers, service.MaxImportWorkers} {
		result, err := application.ImportTransactions(t.Context(), nil, workers)
		if err != nil || result.Accepted != 0 || result.Rejected != 0 || result.Errors == nil || len(result.Errors) != 0 {
			t.Fatalf("empty result = %+v, error = %v", result, err)
		}
	}
	for _, workers := range []int{-1, 0, service.MaxImportWorkers + 1} {
		if _, err := application.ImportTransactions(t.Context(), importTransactions(1), workers); !errors.Is(err, service.ErrValidation) {
			t.Fatalf("workers %d: error = %v, want validation error", workers, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if summary, err := application.ImportTransactions(ctx, importTransactions(1), 1); !errors.Is(err, context.Canceled) || summary.Accepted != 0 || summary.Rejected != 0 || summary.Errors == nil || len(summary.Errors) != 0 {
		t.Fatalf("canceled import summary = %+v, error = %v", summary, err)
	}
}

func TestImportTransactionsWaitsForFinalResult(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name           string
		count, workers int
	}{
		{"single worker", 8, 1},
		{"several workers", 17, 4},
		{"more workers than items", 2, 8},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				input := importTransactions(tt.count)
				for index := range input {
					// Положительные разные суммы позволяют распознать задания.
					input[index].Amount = float64(index + 1)
				}
				processed := make([]atomic.Int32, len(input))
				lastStarted := make(chan struct{})
				releaseLast := make(chan struct{})
				lastErr := errors.New("last insert failed")
				expenses := transactionStub{add: func(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
					index := int(transaction.Amount) - 1
					processed[index].Add(1)
					if index == len(input)-1 {
						close(lastStarted)
						<-releaseLast
						return domain.Transaction{}, lastErr
					}
					return transaction, nil
				}}
				type outcome struct {
					summary domain.BulkImportResult
					err     error
				}
				done := make(chan outcome, 1)
				go func() {
					summary, err := importService(noImportBudget(), expenses).ImportTransactions(t.Context(), input, tt.workers)
					done <- outcome{summary: summary, err: err}
				}()

				// Ждём блокировки последнего работника. Остальные задания к этому
				// моменту прочитаны; проверка не зависит от Sleep и планировщика.
				synctest.Wait()
				select {
				case <-lastStarted:
				default:
					t.Fatal("last job did not reach a worker")
				}
				select {
				case got := <-done:
					t.Fatalf("import returned before the final worker completed: %+v", got)
				default:
				}
				for index := range processed {
					if count := processed[index].Load(); count != 1 {
						t.Fatalf("job %d processed %d times, want exactly once", index, count)
					}
				}

				close(releaseLast)
				synctest.Wait()
				select {
				case got := <-done:
					if got.err != nil || got.summary.Accepted != len(input)-1 || got.summary.Rejected != 1 || len(got.summary.Errors) != 1 {
						t.Fatalf("final result = %+v, error = %v", got.summary, got.err)
					}
					failure := got.summary.Errors[0]
					if failure.Index != len(input)-1 || !errors.Is(failure.Err, lastErr) {
						t.Fatalf("last result lost its index or cause: %+v", failure)
					}
				default:
					t.Fatal("import did not close its result stream after all workers finished")
				}
			})
		})
	}
}
