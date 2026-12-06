package service_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"ledger/internal/domain"
	"ledger/internal/service"
)

type reportRepositoryStub struct {
	categories func(context.Context, string, string) ([]string, error)
	sum        func(context.Context, string, string, string) (float64, error)
}

func (s reportRepositoryStub) Categories(ctx context.Context, from, to string) ([]string, error) {
	return s.categories(ctx, from, to)
}

func (s reportRepositoryStub) SumByCategory(ctx context.Context, category, from, to string) (float64, error) {
	return s.sum(ctx, category, from, to)
}

type reportCacheStub struct {
	get func(context.Context, string) ([]byte, bool, error)
	set func(context.Context, string, []byte, time.Duration) error
}

func (s reportCacheStub) Get(ctx context.Context, key string) ([]byte, bool, error) {
	return s.get(ctx, key)
}
func (s reportCacheStub) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return s.set(ctx, key, value, ttl)
}

func TestReportServiceUsesContracts(t *testing.T) {
	t.Parallel()
	storageErr := errors.New("report repository unavailable")
	cacheErr := errors.New("cache unavailable")
	want := []domain.ReportSummary{{Category: "Food", Total: 12.5}}
	for _, tt := range []struct {
		name          string
		cached        string
		found         bool
		getErr        error
		setErr        error
		repositoryErr error
		empty         bool
		wantRead      bool
		wantWrite     bool
	}{
		{name: "hit", cached: `[{"category":"Food","total":12.5}]`, found: true},
		{name: "miss", wantRead: true, wantWrite: true},
		{name: "damaged cache", cached: "{", found: true, wantRead: true, wantWrite: true},
		{name: "cache read failure", getErr: cacheErr, wantRead: true},
		{name: "cache write failure", setErr: cacheErr, wantRead: true, wantWrite: true},
		{name: "repository failure", repositoryErr: storageErr, wantRead: true},
		{name: "empty repository result", empty: true, wantRead: true, wantWrite: true},
		{name: "null cache result", cached: "null", found: true, empty: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var read, written bool
			expected := want
			if tt.empty {
				expected = []domain.ReportSummary{}
			}
			repository := reportRepositoryStub{
				categories: func(got context.Context, from, to string) ([]string, error) {
					read = true
					if got != ctx || from != "2026-01-01" || to != "2026-01-31" {
						t.Errorf("unexpected repository context or interval: %q, %q", from, to)
					}
					if tt.empty {
						return nil, tt.repositoryErr
					}
					return []string{"Food"}, tt.repositoryErr
				},
				sum: func(got context.Context, category, from, to string) (float64, error) {
					if category != "Food" || from != "2026-01-01" || to != "2026-01-31" || got.Done() == nil {
						t.Errorf("unexpected category sum arguments: %q, %q, %q", category, from, to)
					}
					return 12.5, nil
				},
			}
			cache := reportCacheStub{
				get: func(got context.Context, key string) ([]byte, bool, error) {
					if got != ctx || key != "report:summary:2026-01-01:2026-01-31" {
						t.Fatalf("unexpected cache context or key: %s", key)
					}
					return []byte(tt.cached), tt.found, tt.getErr
				},
				set: func(got context.Context, key string, value []byte, ttl time.Duration) error {
					written = true
					if got != ctx || key != "report:summary:2026-01-01:2026-01-31" || ttl != 30*time.Second {
						t.Fatalf("unexpected cache write: key=%s ttl=%s", key, ttl)
					}
					encoded := `[{"category":"Food","total":12.5}]`
					if tt.empty {
						encoded = "[]"
					}
					if string(value) != encoded {
						t.Fatalf("cached value = %s, want %s", value, encoded)
					}
					return tt.setErr
				},
			}
			application := service.NewReportService(repository, cache)
			got, err := application.GetReportSummary(ctx, "2026-01-01", "2026-01-31")
			if !errors.Is(err, tt.repositoryErr) {
				t.Fatalf("report error = %v, want %v", err, tt.repositoryErr)
			}
			if err == nil && !reflect.DeepEqual(got, expected) {
				t.Fatalf("report = %v, want %v", got, expected)
			}
			if read != tt.wantRead || written != tt.wantWrite {
				t.Fatalf("repository read=%t cache write=%t, want %t/%t", read, written, tt.wantRead, tt.wantWrite)
			}
		})
	}
}

func TestReportValidationBeforeDependencies(t *testing.T) {
	t.Parallel()
	// nil-зависимости не должны использоваться при ошибках входных данных.
	application := service.NewReportService(nil, nil)
	for _, tt := range []struct{ from, to string }{
		{"bad", "2026-01-31"}, {"2026-01-01", "bad"}, {"2026-02-01", "2026-01-31"},
	} {
		if _, err := application.GetReportSummary(context.Background(), tt.from, tt.to); !errors.Is(err, domain.ErrInvalidReportRange) {
			t.Fatalf("error = %v, want ErrInvalidReportRange", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := application.GetReportSummary(ctx, "2026-01-01", "2026-01-31"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
