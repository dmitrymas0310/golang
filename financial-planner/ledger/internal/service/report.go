package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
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
	value, found, cacheErr := s.cache.Get(ctx, key)
	if cacheErr != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		log.Printf("cannot read report cache; using report repository: %v", cacheErr)
	}
	if found {
		var summary []domain.ReportSummary
		if err := json.Unmarshal(value, &summary); err == nil {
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
	summary, err := s.repository.Summary(ctx, fromDate.Format(time.DateOnly), toDate.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	if summary == nil {
		summary = make([]domain.ReportSummary, 0)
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
	return summary, nil
}
