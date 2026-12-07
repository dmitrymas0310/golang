package service

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"log"
	"time"

	"ledger/internal/domain"
)

const BudgetCacheTTL = 30 * time.Second

type BudgetCache interface {
	ReportCache
	Delete(context.Context, string) error
}

// cachedBudgets decorates only the budget API. Transaction budget checks still
// use repositories inside UnitOfWork, never potentially stale cached limits.
type cachedBudgets struct {
	Service
	cache BudgetCache
	locks [64]chan struct{}
}

func WithBudgetCache(application Service, cache BudgetCache) Service {
	s := &cachedBudgets{Service: application, cache: cache}
	for i := range s.locks {
		s.locks[i] = make(chan struct{}, 1)
	}
	return s
}

func budgetKey(ctx context.Context) string {
	return "user:" + domain.UserID(ctx) + ":budgets:list"
}

// Serialize reads/fills and writes/invalidation within this Ledger instance.
// A fixed number of shards bounds memory; waiting respects request cancellation.
func (s *cachedBudgets) acquire(ctx context.Context, key string) (func(), error) {
	hash := fnv.New32a()
	hash.Write([]byte(key))
	lock := s.locks[hash.Sum32()%uint32(len(s.locks))]
	select {
	case lock <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-lock
			return nil, err
		}
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *cachedBudgets) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	key := budgetKey(ctx)
	unlock, err := s.acquire(ctx, key)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if s.cache == nil {
		return s.Service.ListBudgets(ctx)
	}
	value, found, cacheErr := s.cache.Get(ctx, key)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cacheErr != nil {
		log.Printf("cannot read budget cache; using repository: %v", cacheErr)
	} else if found {
		var budgets []domain.Budget
		if err := json.Unmarshal(value, &budgets); err == nil {
			if budgets == nil {
				budgets = make([]domain.Budget, 0)
			}
			log.Printf("budgets cache hit: key=%s", key)
			return budgets, ctx.Err()
		} else {
			log.Printf("invalid budget cache JSON; using repository: %v", err)
		}
	}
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
			log.Printf("cannot encode budget cache: %v", err)
		} else if err := s.cache.Set(ctx, key, value, BudgetCacheTTL); err != nil {
			log.Printf("cannot write budget cache: %v", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return budgets, nil
}

func (s *cachedBudgets) SetBudget(ctx context.Context, budget domain.Budget) error {
	key := budgetKey(ctx)
	unlock, err := s.acquire(ctx, key)
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.Service.SetBudget(ctx, budget); err != nil {
		return err
	}
	if s.cache != nil {
		if err := s.cache.Delete(ctx, key); err != nil {
			// The database write has succeeded; cache failure must not undo it.
			log.Printf("cannot invalidate budget cache (TTL bounds staleness): %v", err)
		} else {
			log.Printf("budgets cache invalidated: key=%s", key)
		}
	}
	return nil
}
