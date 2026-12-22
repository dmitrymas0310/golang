package service

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"ledger/internal/domain"
)

const BudgetCacheTTL = 30 * time.Second

type BudgetCache interface {
	GetVersioned(context.Context, string) ([]byte, string, bool, error)
	SetIfVersion(context.Context, string, []byte, string, time.Duration) (bool, error)
	Invalidate(context.Context, string) error
}

// Transaction budget checks still use repositories inside UnitOfWork.
type cachedBudgets struct {
	Service
	cache   BudgetCache
	metrics *CacheMetrics
}

func WithBudgetCache(application Service, cache BudgetCache, metrics *CacheMetrics) Service {
	if metrics == nil {
		metrics = new(CacheMetrics)
	}
	return &cachedBudgets{Service: application, cache: cache, metrics: metrics}
}

func budgetKey(ctx context.Context) string {
	return "user:" + domain.UserID(ctx) + ":budgets:list"
}

func (s *cachedBudgets) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.cache == nil {
		s.metrics.misses.Add(1)
		return s.Service.ListBudgets(ctx)
	}
	key := budgetKey(ctx)
	value, version, found, cacheErr := s.cache.GetVersioned(ctx, key)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cacheErr != nil {
		s.metrics.readErrors.Add(1)
		log.Printf("cannot read budget cache; using repository: %v", cacheErr)
	} else if found {
		var budgets []domain.Budget
		if err := json.Unmarshal(value, &budgets); err == nil {
			if budgets == nil {
				budgets = make([]domain.Budget, 0)
			}
			s.metrics.hits.Add(1)
			log.Printf("budgets cache hit: key=%s", key)
			return budgets, ctx.Err()
		} else {
			s.metrics.readErrors.Add(1)
			log.Printf("invalid budget cache JSON; using repository: %v", err)
		}
	}
	s.metrics.misses.Add(1)
	log.Printf("budgets cache miss: key=%s", key)
	budgets, err := s.Service.ListBudgets(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if budgets == nil {
		budgets = make([]domain.Budget, 0)
	}
	if cacheErr == nil {
		value, err := json.Marshal(budgets)
		if err != nil {
			s.metrics.writeErrors.Add(1)
			log.Printf("cannot encode budget cache: %v", err)
		} else if stored, err := s.cache.SetIfVersion(ctx, key, value, version, BudgetCacheTTL); err != nil {
			s.metrics.writeErrors.Add(1)
			log.Printf("cannot write budget cache: %v", err)
		} else if !stored {
			s.metrics.rejectedFills.Add(1)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return budgets, nil
}

func (s *cachedBudgets) SetBudget(ctx context.Context, budget domain.Budget) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.Service.SetBudget(ctx, budget); err != nil {
		return err
	}
	if s.cache != nil {
		// A committed write must invalidate even if its request was canceled.
		invalidateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
		defer cancel()
		if err := s.cache.Invalidate(invalidateCtx, budgetKey(ctx)); err != nil {
			s.metrics.invalidationErrors.Add(1)
			log.Printf("cannot invalidate budget cache (TTL bounds staleness): %v", err)
		} else {
			log.Printf("budgets cache invalidated: key=%s", budgetKey(ctx))
		}
	}
	return nil
}
