package service_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alicebob/miniredis/v2"
	"ledger/internal/cache"

	"ledger/internal/domain"
	"ledger/internal/service"
)

type budgetApplication struct {
	service.Service
	list func(context.Context) ([]domain.Budget, error)
	set  func(context.Context, domain.Budget) error
}

func (s budgetApplication) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	return s.list(ctx)
}
func (s budgetApplication) SetBudget(ctx context.Context, budget domain.Budget) error {
	return s.set(ctx, budget)
}

func budgetCache(t *testing.T) (*miniredis.Miniredis, *cache.Cache) {
	t.Helper()
	server := miniredis.RunT(t)
	t.Setenv("REDIS_ADDR", server.Addr())
	t.Setenv("REDIS_DB", "0")
	t.Setenv("REDIS_PASSWORD", "")
	client, err := cache.New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return server, client
}

func TestBudgetCacheHitMissExpiryAndInvalidation(t *testing.T) {
	server, cache := budgetCache(t)
	ctx := domain.WithUser(t.Context(), "alice")
	key := "user:alice:budgets:list"
	limit, reads := 100.0, 0
	metrics := new(service.CacheMetrics)
	application := service.WithBudgetCache(budgetApplication{
		list: func(got context.Context) ([]domain.Budget, error) {
			if got != ctx {
				t.Error("context not forwarded")
			}
			reads++
			return []domain.Budget{{Category: "Food", Limit: limit}}, nil
		},
		set: func(got context.Context, budget domain.Budget) error {
			if got != ctx {
				t.Error("context not forwarded")
			}
			limit = budget.Limit
			return nil
		},
	}, cache, metrics)
	first, err := application.ListBudgets(ctx)
	if err != nil || len(first) != 1 || reads != 1 || server.TTL(key) != service.BudgetCacheTTL {
		t.Fatal(first, reads, err)
	}
	first[0].Limit = 999 // Returned slices must not alias future cached responses.
	if got, err := application.ListBudgets(ctx); err != nil || got[0].Limit != 100 || reads != 1 {
		t.Fatal(got, reads, err)
	}
	server.FastForward(31 * time.Second)
	if _, err := application.ListBudgets(ctx); err != nil || reads != 2 {
		t.Fatal(reads, err)
	}
	if err := application.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 200}); err != nil {
		t.Fatal(err)
	}
	if server.Exists(key) {
		t.Fatal("cached list survived successful write")
	}
	if got, err := application.ListBudgets(ctx); err != nil || got[0].Limit != 200 || reads != 3 {
		t.Fatal(got, reads, err)
	}
	if got := metrics.Snapshot(); got.Hits != 1 || got.Misses != 3 || got.ReadErrors != 0 || got.WriteErrors != 0 || got.InvalidationErrors != 0 || got.RejectedFills != 0 {
		t.Fatal(got)
	}
}

func TestBudgetCacheIsolationAndEmptyLists(t *testing.T) {
	server, cache := budgetCache(t)
	reads := map[string]int{}
	application := service.WithBudgetCache(budgetApplication{
		list: func(ctx context.Context) ([]domain.Budget, error) { reads[domain.UserID(ctx)]++; return nil, nil },
		set:  func(context.Context, domain.Budget) error { return nil },
	}, cache, nil)
	for _, id := range []string{"alice", "bob", "alice"} {
		got, err := application.ListBudgets(domain.WithUser(t.Context(), id))
		if err != nil || got == nil || len(got) != 0 {
			t.Fatal(got, err)
		}
	}
	if !reflect.DeepEqual(reads, map[string]int{"alice": 1, "bob": 1}) {
		t.Fatal(reads)
	}
	if value, _ := server.Get("user:alice:budgets:list"); value != "[]" {
		t.Fatal(value)
	}
	if err := application.SetBudget(domain.WithUser(t.Context(), "alice"), domain.Budget{Category: "Food", Limit: 100}); err != nil {
		t.Fatal(err)
	}
	if server.Exists("user:alice:budgets:list") || !server.Exists("user:bob:budgets:list") {
		t.Fatal("wrong user invalidated")
	}
}

type failingBudgetCache struct {
	get func(context.Context) ([]byte, bool, error)
	set func(context.Context) error
	del func(context.Context) error
}

func (c failingBudgetCache) GetVersioned(ctx context.Context, _ string) ([]byte, string, bool, error) {
	value, found, err := c.get(ctx)
	return value, "version", found, err
}
func (c failingBudgetCache) SetIfVersion(ctx context.Context, _ string, _ []byte, _ string, _ time.Duration) (bool, error) {
	err := c.set(ctx)
	return err == nil, err
}
func (c failingBudgetCache) Invalidate(ctx context.Context, _ string) error { return c.del(ctx) }

func TestBudgetCacheFailures(t *testing.T) {
	want := []domain.Budget{{Category: "Food", Limit: 100}}
	cacheErr := errors.New("Redis unavailable")
	for _, name := range []string{"read failure", "write failure", "damaged JSON", "database failure", "failed update", "invalidation failure"} {
		t.Run(name, func(t *testing.T) {
			reads, writes, deletes := 0, 0, 0
			metrics := new(service.CacheMetrics)
			cache := failingBudgetCache{
				get: func(context.Context) ([]byte, bool, error) {
					if name == "read failure" {
						return nil, false, cacheErr
					}
					if name == "damaged JSON" {
						return []byte("{"), true, nil
					}
					return nil, false, nil
				},
				set: func(context.Context) error {
					writes++
					if name == "write failure" {
						return cacheErr
					}
					return nil
				},
				del: func(context.Context) error { deletes++; return cacheErr },
			}
			application := service.WithBudgetCache(budgetApplication{
				list: func(context.Context) ([]domain.Budget, error) {
					reads++
					if name == "database failure" {
						return nil, cacheErr
					}
					return want, nil
				},
				set: func(context.Context, domain.Budget) error {
					if name == "failed update" {
						return cacheErr
					}
					return nil
				},
			}, cache, metrics)
			if name == "failed update" || name == "invalidation failure" {
				err := application.SetBudget(t.Context(), want[0])
				if name == "failed update" {
					if !errors.Is(err, cacheErr) || deletes != 0 {
						t.Fatal(err, deletes)
					}
				} else if err != nil || deletes != 1 {
					t.Fatal(err, deletes)
				}
				if got := metrics.Snapshot(); (name == "invalidation failure" && got.InvalidationErrors != 1) || (name == "failed update" && got.InvalidationErrors != 0) {
					t.Fatal(got)
				}
				return
			}
			got, err := application.ListBudgets(t.Context())
			if name == "database failure" {
				if !errors.Is(err, cacheErr) || writes != 0 {
					t.Fatal(err, writes)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, want) || reads != 1 {
				t.Fatal(got, err, reads)
			}
			stats := metrics.Snapshot()
			if stats.Hits != 0 || stats.Misses != 1 {
				t.Fatal(stats)
			}
			if (name == "read failure" || name == "damaged JSON") && stats.ReadErrors != 1 {
				t.Fatal(stats)
			}
			if name == "write failure" && stats.WriteErrors != 1 {
				t.Fatal(stats)
			}
			if name == "read failure" && writes != 0 {
				t.Fatal("wrote after Redis read failure")
			}
		})
	}
}

type memoryBudgetCache struct {
	mu      sync.Mutex
	value   []byte
	version int
}

func (c *memoryBudgetCache) GetVersioned(context.Context, string) ([]byte, string, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.value...), strconv.Itoa(c.version), c.value != nil, nil
}
func (c *memoryBudgetCache) SetIfVersion(_ context.Context, _ string, value []byte, version string, _ time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if version != strconv.Itoa(c.version) {
		return false, nil
	}
	c.value = append([]byte(nil), value...)
	return true, nil
}
func (c *memoryBudgetCache) Invalidate(context.Context, string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.value = nil
	c.version++
	return nil
}
func TestBudgetCacheReadWriteOrderingAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := new(memoryBudgetCache)
		release := make(chan struct{})
		limit := 100.0
		application := service.WithBudgetCache(budgetApplication{
			list: func(context.Context) ([]domain.Budget, error) {
				snapshot := limit
				<-release
				return []domain.Budget{{Category: "Food", Limit: snapshot}}, nil
			},
			set: func(_ context.Context, b domain.Budget) error { limit = b.Limit; return nil },
		}, cache, nil)
		ctx := domain.WithUser(t.Context(), "alice")
		readDone, writeDone := make(chan error, 1), make(chan error, 1)
		go func() { _, err := application.ListBudgets(ctx); readDone <- err }()
		synctest.Wait() // Read has reached the repository and holds its old snapshot.
		go func() { writeDone <- application.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 200}) }()
		synctest.Wait()
		select {
		case err := <-writeDone:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("write blocked behind a reader")
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := application.ListBudgets(canceled); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if err := application.SetBudget(canceled, domain.Budget{Category: "Food", Limit: 999}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		close(release)
		synctest.Wait()
		if err := <-readDone; err != nil {
			t.Fatal(err)
		}
		if _, _, found, _ := cache.GetVersioned(ctx, ""); found {
			t.Fatal("stale read repopulated cache after write")
		}
	})
}

func TestBudgetCacheCanceledDatabaseReadIsNotCached(t *testing.T) {
	server, cache := budgetCache(t)
	ctx, cancel := context.WithCancel(domain.WithUser(t.Context(), "alice"))
	defer cancel()
	application := service.WithBudgetCache(budgetApplication{list: func(context.Context) ([]domain.Budget, error) {
		cancel()
		return []domain.Budget{{Category: "Food", Limit: 1}}, nil
	}}, cache, nil)
	if _, err := application.ListBudgets(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if server.Exists("user:alice:budgets:list") {
		t.Fatal("canceled result cached")
	}
}

func TestBudgetCacheNullJSON(t *testing.T) {
	server, cache := budgetCache(t)
	if _, _, _, err := cache.GetVersioned(t.Context(), "user:legacy:budgets:list"); err != nil {
		t.Fatal(err)
	}
	server.Set("user:legacy:budgets:list", "null")
	application := service.WithBudgetCache(budgetApplication{}, cache, nil)
	got, err := application.ListBudgets(t.Context())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

// Three independent decorators and Redis clients model separate Ledger replicas.
func TestBudgetCacheRejectsStaleFillAcrossReplicas(t *testing.T) {
	server, redisA := budgetCache(t)
	redisB, err := cache.New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { redisB.Close() })
	redisC, err := cache.New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { redisC.Close() })
	ctx, cancel := context.WithTimeout(domain.WithUser(t.Context(), "alice"), 5*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	metrics := new(service.CacheMetrics)
	a := service.WithBudgetCache(budgetApplication{
		list: func(ctx context.Context) ([]domain.Budget, error) {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return []domain.Budget{{Category: "Food", Limit: 100}}, nil
		},
	}, redisA, metrics)
	b := service.WithBudgetCache(budgetApplication{set: func(context.Context, domain.Budget) error { return nil }}, redisB, nil)
	c := service.WithBudgetCache(budgetApplication{list: func(context.Context) ([]domain.Budget, error) {
		return []domain.Budget{{Category: "Food", Limit: 200}}, nil
	}}, redisC, nil)
	readDone := make(chan error, 1)
	go func() { _, err := a.ListBudgets(ctx); readDone <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := b.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 200}); err != nil {
		t.Fatal(err)
	}
	if got, err := c.ListBudgets(ctx); err != nil || len(got) != 1 || got[0].Limit != 200 {
		t.Fatal(got, err)
	}
	// Let the old snapshot arrive after both invalidation and a fresh fill.
	release <- struct{}{}
	select {
	case err := <-readDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if metrics.Snapshot().RejectedFills != 1 {
		t.Fatal(metrics.Snapshot())
	}
	if got, err := a.ListBudgets(ctx); err != nil || got[0].Limit != 200 {
		t.Fatal("old snapshot replaced fresh cache", got, err)
	}
	if !server.Exists("user:alice:budgets:list") {
		t.Fatal("fresh cache disappeared")
	}
}

func TestBudgetCacheInvalidatesAfterCommittedRequestIsCanceled(t *testing.T) {
	server, redisCache := budgetCache(t)
	ctx, cancel := context.WithCancel(domain.WithUser(t.Context(), "alice"))
	defer cancel()
	application := service.WithBudgetCache(budgetApplication{
		list: func(context.Context) ([]domain.Budget, error) {
			return []domain.Budget{{Category: "Food", Limit: 100}}, nil
		},
		set: func(context.Context, domain.Budget) error { cancel(); return nil },
	}, redisCache, nil)
	if _, err := application.ListBudgets(ctx); err != nil {
		t.Fatal(err)
	}
	if err := application.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 200}); err != nil {
		t.Fatal(err)
	}
	if server.Exists("user:alice:budgets:list") {
		t.Fatal("committed update failed to invalidate after cancellation")
	}
}

func TestSlowCacheDoesNotBlockAnotherUser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		blocked, release := make(chan struct{}), make(chan struct{})
		defer close(release)
		application := service.WithBudgetCache(budgetApplication{
			list: func(context.Context) ([]domain.Budget, error) { return []domain.Budget{}, nil },
		}, failingBudgetCache{
			get: func(ctx context.Context) ([]byte, bool, error) {
				if domain.UserID(ctx) == "alice" {
					close(blocked)
					<-release
				}
				return nil, false, nil
			},
			set: func(context.Context) error { return nil },
		}, nil)
		aliceDone := make(chan error, 1)
		go func() { _, err := application.ListBudgets(domain.WithUser(t.Context(), "alice")); aliceDone <- err }()
		<-blocked
		// These keys collided in the former FNV-1a shard table (shard 46).
		bobDone := make(chan error, 1)
		go func() { _, err := application.ListBudgets(domain.WithUser(t.Context(), "user-2")); bobDone <- err }()
		synctest.Wait()
		select {
		case err := <-bobDone:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("another user blocked behind Redis")
		}
		release <- struct{}{}
		if err := <-aliceDone; err != nil {
			t.Fatal(err)
		}
	})
}
