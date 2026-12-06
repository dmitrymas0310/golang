package service

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"

	"ledger/internal/domain"
)

const (
	DefaultImportWorkers = 4
	MaxImportWorkers     = 32
)

type importJob struct {
	index       int
	transaction domain.Transaction
}

type importResult struct {
	index int
	err   error
}

// ImportTransactions сохраняет элементы независимо, через обычный AddTransaction.
// При отмене возвращает частичную сводку и ошибку контекста.
// Неначатые задания не учитываются; зафиксированные записи остаются в БД.
func (s *ledgerService) ImportTransactions(ctx context.Context, transactions []domain.Transaction, workers int) (domain.BulkImportResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.BulkImportResult{Errors: make([]domain.BulkImportError, 0)}, err
	}
	if workers < 1 || workers > MaxImportWorkers {
		return domain.BulkImportResult{}, &ValidationError{Cause: fmt.Errorf("workers must be between 1 and %d", MaxImportWorkers)}
	}
	if len(transactions) == 0 {
		return domain.BulkImportResult{Errors: make([]domain.BulkImportError, 0)}, nil
	}
	if workers > len(transactions) {
		workers = len(transactions)
	}

	jobs := make(chan importJob)
	results := make(chan importResult, workers)
	collected := make(chan domain.BulkImportResult)
	go func() {
		// Числа накапливаются атомарно; срез ошибок принадлежит коллектору.
		var accepted, rejected int64
		summary := domain.BulkImportResult{Errors: make([]domain.BulkImportError, 0)}
		for result := range results {
			if result.err == nil {
				atomic.AddInt64(&accepted, 1)
			} else {
				atomic.AddInt64(&rejected, 1)
				summary.Errors = append(summary.Errors, domain.BulkImportError{Index: result.index, Err: result.err})
			}
		}
		summary.Accepted = int(atomic.LoadInt64(&accepted))
		summary.Rejected = int(atomic.LoadInt64(&rejected))
		sort.Slice(summary.Errors, func(i, j int) bool { return summary.Errors[i].Index < summary.Errors[j].Index })
		// Сводка передаётся только после закрытия и полного чтения results.
		collected <- summary
	}()

	var pipeline sync.WaitGroup
	// В ожидание включён и отправитель: после возврата не остаётся фоновых задач.
	pipeline.Add(workers + 1)
	for i := 0; i < workers; i++ {
		go func() {
			defer pipeline.Done()
			for {
				var job importJob
				select {
				case <-ctx.Done():
					return
				case next, ok := <-jobs:
					if !ok {
						return
					}
					job = next
				}
				// Если и jobs, и Done готовы одновременно, не начинаем новую операцию.
				select {
				case <-ctx.Done():
					return
				default:
				}
				_, err := s.AddTransaction(ctx, job.transaction)
				// Исход начатой операции нельзя терять при отмене, особенно после commit.
				// Коллектор работает до закрытия results, поэтому отправка завершится.
				results <- importResult{index: job.index, err: err}
			}
		}()
	}
	go func() {
		defer pipeline.Done()
		// Только отправитель закрывает jobs; range в воркерах завершится
		// после чтения всех отправленных заданий.
		defer close(jobs)
		for index, transaction := range transactions {
			select {
			case <-ctx.Done():
				return
			case jobs <- importJob{index: index, transaction: transaction}:
			}
		}
	}()
	// Коллектор читает results параллельно с ожиданием: воркеры могут
	// отправлять результаты, даже когда буфер канала заполнен.
	pipeline.Wait()
	close(results)
	summary := <-collected
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	return summary, nil
}
