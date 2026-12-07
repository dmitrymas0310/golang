package service_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"ledger/internal/domain"
	"ledger/internal/service"
)

// Test adapter uses a real Redis protocol server and production-like TTLs.
type budgetRedis struct{ client *redis.Client }

func (c budgetRedis) Get(ctx context.Context, key string) ([]byte, bool, error) {
	value, err := c.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	return value, err == nil, err
}
func (c budgetRedis) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return c.client.Set(ctx, key, value, ttl).Err()
}
func (c budgetRedis) Delete(ctx context.Context, key string) error {
	return c.client.Del(ctx, key).Err()
}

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

func budgetCache(t *testing.T) (*miniredis.Miniredis, budgetRedis) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	t.Cleanup(func() { client.Close() })
	return server, budgetRedis{client: client}
}

func TestBudgetCacheHitMissExpiryAndInvalidation(t *testing.T) {
	t.Parallel()
	server, cache := budgetCache(t)
	ctx := domain.WithUser(t.Context(), "alice")
	key := "user:alice:budgets:list"
	limit, reads := 100.0, 0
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
	}, cache)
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
}

func TestBudgetCacheIsolationAndEmptyLists(t *testing.T) {
	t.Parallel()
	server, cache := budgetCache(t)
	reads := map[string]int{}
	application := service.WithBudgetCache(budgetApplication{
		list: func(ctx context.Context) ([]domain.Budget, error) { reads[domain.UserID(ctx)]++; return nil, nil },
		set:  func(context.Context, domain.Budget) error { return nil },
	}, cache)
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

func (c failingBudgetCache) Get(ctx context.Context, _ string) ([]byte, bool, error) {
	return c.get(ctx)
}
func (c failingBudgetCache) Set(ctx context.Context, _ string, _ []byte, _ time.Duration) error {
	return c.set(ctx)
}
func (c failingBudgetCache) Delete(ctx context.Context, _ string) error { return c.del(ctx) }

func TestBudgetCacheFailures(t *testing.T) {
	t.Parallel()
	want := []domain.Budget{{Category: "Food", Limit: 100}}
	cacheErr := errors.New("Redis unavailable")
	for _, name := range []string{"read failure", "write failure", "damaged JSON", "database failure", "failed update", "invalidation failure"} {
		t.Run(name, func(t *testing.T) {
			reads, writes, deletes := 0, 0, 0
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
			}, cache)
			if name == "failed update" || name == "invalidation failure" {
				err := application.SetBudget(t.Context(), want[0])
				if name == "failed update" {
					if !errors.Is(err, cacheErr) || deletes != 0 {
						t.Fatal(err, deletes)
					}
				} else if err != nil || deletes != 1 {
					t.Fatal(err, deletes)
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
			if name == "read failure" && writes != 0 {
				t.Fatal("wrote after Redis read failure")
			}
		})
	}
}

type memoryBudgetCache struct {
	mu    sync.Mutex
	value []byte
}

func (c *memoryBudgetCache) Get(context.Context, string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.value...), c.value != nil, nil
}
func (c *memoryBudgetCache) Set(_ context.Context, _ string, value []byte, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.value = append([]byte(nil), value...)
	return nil
}
func (c *memoryBudgetCache) Delete(context.Context, string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.value = nil
	return nil
}
func TestBudgetCacheReadWriteOrderingAndCancellation(t *testing.T) {
	t.Parallel()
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
		}, cache)
		ctx := domain.WithUser(t.Context(), "alice")
		readDone, writeDone := make(chan error, 1), make(chan error, 1)
		go func() { _, err := application.ListBudgets(ctx); readDone <- err }()
		synctest.Wait() // Read has reached the repository and holds its old snapshot.
		go func() { writeDone <- application.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 200}) }()
		synctest.Wait()
		select {
		case err := <-writeDone:
			t.Fatalf("write overtook in-flight cache fill: %v", err)
		default:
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
		if err := <-writeDone; err != nil {
			t.Fatal(err)
		}
		if _, found, _ := cache.Get(ctx, ""); found {
			t.Fatal("stale read repopulated cache after write")
		}
	})
}

func TestBudgetCacheCanceledDatabaseReadIsNotCached(t *testing.T) {
	t.Parallel()
	server, cache := budgetCache(t)
	ctx, cancel := context.WithCancel(domain.WithUser(t.Context(), "alice"))
	defer cancel()
	application := service.WithBudgetCache(budgetApplication{list: func(context.Context) ([]domain.Budget, error) {
		cancel()
		return []domain.Budget{{Category: "Food", Limit: 1}}, nil
	}}, cache)
	if _, err := application.ListBudgets(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(server.Keys()) != 0 {
		t.Fatal("canceled result cached")
	}
}

func TestBudgetCacheNullJSON(t *testing.T) {
	t.Parallel()
	server, cache := budgetCache(t)
	server.Set("user:legacy:budgets:list", "null")
	application := service.WithBudgetCache(budgetApplication{}, cache)
	got, err := application.ListBudgets(t.Context())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}
