package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"ledger/internal/domain"
)

const ReportCacheTTL = 30 * time.Second

// ReportCache — контракт кеша сценария отчётов; сервис не зависит от Redis.
type ReportCache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
}

type ReportService interface {
	GetReportSummary(ctx context.Context, from, to string) ([]domain.ReportSummary, error)
}

type reportService struct {
	repository domain.ReportRepository
	cache      ReportCache
}

func NewReportService(repository domain.ReportRepository, cache ReportCache) ReportService {
	return &reportService{repository: repository, cache: cache}
}

func (s *reportService) GetReportSummary(ctx context.Context, from, to string) ([]domain.ReportSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fromDate, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil, fmt.Errorf("%w: from must have format YYYY-MM-DD", domain.ErrInvalidReportRange)
	}
	toDate, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return nil, fmt.Errorf("%w: to must have format YYYY-MM-DD", domain.ErrInvalidReportRange)
	}
	if fromDate.After(toDate) {
		return nil, fmt.Errorf("%w: from must not be after to", domain.ErrInvalidReportRange)
	}
	key := "report:summary:" + fromDate.Format(time.DateOnly) + ":" + toDate.Format(time.DateOnly)
	if user := domain.UserID(ctx); user != "legacy" {
		key = "user:" + user + ":" + key
	}
	value, found, cacheErr := s.cache.Get(ctx, key)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cacheErr != nil {
		log.Printf("cannot read report cache; using report repository: %v", cacheErr)
	}
	if found {
		var summary []domain.ReportSummary
		if err := json.Unmarshal(value, &summary); err == nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if summary == nil {
				summary = make([]domain.ReportSummary, 0)
			}
			log.Printf("report summary cache hit: key=%s", key)
			return summary, nil
		} else {
			log.Printf("invalid report cache JSON; using report repository: %v", err)
		}
	}
	log.Printf("report summary cache miss: key=%s", key)
	summary, err := s.calculateSummary(ctx, fromDate.Format(time.DateOnly), toDate.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Ошибка кеша не меняет успешный результат отчёта.
	if cacheErr == nil {
		encoded, err := json.Marshal(summary)
		if err != nil {
			log.Printf("cannot encode report cache: %v", err)
		} else if err := s.cache.Set(ctx, key, encoded, ReportCacheTTL); err != nil {
			log.Printf("cannot write report cache: %v", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return summary, nil
}

func (s *reportService) calculateSummary(ctx context.Context, from, to string) ([]domain.ReportSummary, error) {
	stopHeartbeat := startReportHeartbeat(ctx)
	defer func() {
		stopHeartbeat()
		if err := ctx.Err(); err != nil {
			log.Printf("report calculation canceled via ctx.Done(): %v; workers finished", err)
		}
	}()

	categories, err := s.repository.Categories(ctx, from, to)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if err != nil {
		return nil, fmt.Errorf("get report categories: %w", err)
	}

	workerCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	summary := make([]domain.ReportSummary, len(categories))
	var workers sync.WaitGroup
	for index, category := range categories {
		if workerCtx.Err() != nil {
			break
		}
		workers.Add(1)
		go func(index int, category string) {
			defer workers.Done()
			if workerCtx.Err() != nil {
				return
			}
			total, err := s.repository.SumByCategory(workerCtx, category, from, to)
			if err != nil {
				// WithCancelCause сохраняет первую ошибку и отменяет соседние запросы.
				cancel(fmt.Errorf("calculate report category %q: %w", category, err))
				return
			}
			// Срез не расширяется: у каждой горутины собственный индекс.
			summary[index] = domain.ReportSummary{Category: category, Total: total}
		}(index, category)
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := context.Cause(workerCtx); err != nil {
		return nil, err
	}
	// Результат читается и сортируется только после завершения всех работников.
	sort.Slice(summary, func(i, j int) bool { return summary[i].Category < summary[j].Category })
	return summary, nil
}
