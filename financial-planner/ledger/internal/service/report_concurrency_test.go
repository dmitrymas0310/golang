package service_test

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"ledger/internal/domain"
	"ledger/internal/service"
)

type reportResult struct {
	summary []domain.ReportSummary
	err     error
}

func startReport(ctx context.Context, application service.ReportService) <-chan reportResult {
	result := make(chan reportResult, 1)
	go func() {
		summary, err := application.GetReportSummary(ctx, "2026-01-01", "2026-01-31")
		result <- reportResult{summary: summary, err: err}
	}()
	return result
}

func awaitReport(t *testing.T, result <-chan reportResult) reportResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("report did not finish")
		return reportResult{}
	}
}

func awaitCategories(t *testing.T, started <-chan string, count int) map[string]bool {
	t.Helper()
	seen := make(map[string]bool, count)
	for i := 0; i < count; i++ {
		select {
		case category := <-started:
			if seen[category] {
				t.Fatalf("category %q calculated more than once", category)
			}
			seen[category] = true
		case <-time.After(5 * time.Second):
			t.Fatal("category calculations did not start concurrently")
		}
	}
	return seen
}

func missingReportCache(onWrite func()) reportCacheStub {
	return reportCacheStub{
		get: func(context.Context, string) ([]byte, bool, error) { return nil, false, nil },
		set: func(context.Context, string, []byte, time.Duration) error { onWrite(); return nil },
	}
}

func TestReportCalculatesCategoriesConcurrently(t *testing.T) {
	t.Parallel()
	type contextKey struct{}
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), contextKey{}, "report"), 5*time.Second)
	defer cancel()
	started := make(chan string, 3)
	release := make(chan struct{})
	totals := map[string]float64{"Transport": 789, "Food": 1234.56, "Books": 25}
	repository := reportRepositoryStub{
		categories: func(got context.Context, from, to string) ([]string, error) {
			if got != ctx || from != "2026-01-01" || to != "2026-01-31" {
				t.Error("category query lost context or date range")
			}
			return []string{"Transport", "Food", "Books"}, nil
		},
		sum: func(got context.Context, category, from, to string) (float64, error) {
			if got.Value(contextKey{}) != "report" || from != "2026-01-01" || to != "2026-01-31" {
				t.Error("worker lost context values or date range")
			}
			parentDeadline, _ := ctx.Deadline()
			if deadline, ok := got.Deadline(); !ok || !deadline.Equal(parentDeadline) {
				t.Error("worker lost parent deadline")
			}
			started <- category
			select {
			case <-release:
				return totals[category], nil
			case <-got.Done():
				return 0, got.Err()
			}
		},
	}
	var cached bool
	result := startReport(ctx, service.NewReportService(repository, missingReportCache(func() { cached = true })))
	// Все работники должны войти в репозиторий до освобождения хотя бы одного.
	seen := awaitCategories(t, started, 3)
	if len(seen) != len(totals) {
		t.Fatalf("unexpected categories: %v", seen)
	}
	close(release)
	got := awaitReport(t, result)
	want := []domain.ReportSummary{{Category: "Books", Total: 25}, {Category: "Food", Total: 1234.56}, {Category: "Transport", Total: 789}}
	if got.err != nil || !reflect.DeepEqual(got.summary, want) || !cached {
		t.Fatalf("report=%v error=%v cached=%t", got.summary, got.err, cached)
	}
	if ctx.Err() != nil {
		t.Fatal("service canceled the caller's context")
	}
}

func TestReportWorkersStopAndDiscardPartialResults(t *testing.T) {
	t.Parallel()
	storageErr := errors.New("category query failed")
	for _, scenario := range []string{"caller cancel", "caller deadline", "worker error"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if scenario == "caller deadline" {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), time.Second)
			}
			defer cancel()
			started := make(chan string, 3)
			fail := make(chan struct{})
			var completed atomic.Int32
			var cached bool
			repository := reportRepositoryStub{
				categories: func(context.Context, string, string) ([]string, error) {
					return []string{"A", "Broken", "Z"}, nil
				},
				sum: func(got context.Context, category, _, _ string) (float64, error) {
					defer completed.Add(1)
					started <- category
					if category == "A" {
						return 10, nil
					}
					if scenario == "worker error" && category == "Broken" {
						select {
						case <-fail:
							return 0, storageErr
						case <-got.Done():
							return 0, got.Err()
						}
					}
					<-got.Done()
					return 0, got.Err()
				},
			}
			result := startReport(ctx, service.NewReportService(repository, missingReportCache(func() { cached = true })))
			awaitCategories(t, started, 3)
			wantErr := error(context.Canceled)
			switch scenario {
			case "caller cancel":
				cancel()
			case "caller deadline":
				wantErr = context.DeadlineExceeded
			case "worker error":
				wantErr = storageErr
				close(fail)
			}
			got := awaitReport(t, result)
			if !errors.Is(got.err, wantErr) || got.summary != nil || cached {
				t.Fatalf("report=%v error=%v cached=%t, want %v and no result/cache", got.summary, got.err, cached, wantErr)
			}
			if completed.Load() != 3 {
				t.Fatalf("report returned before all workers finished: %d/3", completed.Load())
			}
			if scenario == "worker error" && ctx.Err() != nil {
				t.Fatal("worker failure canceled caller context")
			}
		})
	}
}

func TestReportCancelsCategoryLookup(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	repository := reportRepositoryStub{categories: func(got context.Context, _, _ string) ([]string, error) {
		close(started)
		<-got.Done()
		return nil, got.Err()
	}}
	result := startReport(ctx, service.NewReportService(repository, missingReportCache(func() { t.Error("canceled report was cached") })))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("category query did not start")
	}
	cancel()
	got := awaitReport(t, result)
	if !errors.Is(got.err, context.Canceled) || got.summary != nil {
		t.Fatalf("report=%v error=%v, want context.Canceled", got.summary, got.err)
	}
}

func TestReportDiscardsCacheHitAfterCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache := reportCacheStub{get: func(context.Context, string) ([]byte, bool, error) {
		cancel()
		return []byte(`[{"category":"Food","total":10}]`), true, nil
	}}
	got, err := service.NewReportService(nil, cache).GetReportSummary(ctx, "2026-01-01", "2026-01-31")
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("report=%v error=%v, want context.Canceled", got, err)
	}
}
