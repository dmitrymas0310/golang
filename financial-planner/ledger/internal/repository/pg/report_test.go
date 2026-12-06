package pg_test

import (
	"context"
	"reflect"
	"testing"

	"ledger"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"ledger/testutil"
)

func TestReportRepositoryPeriod(t *testing.T) {
	testutil.Database(t)
	ctx := context.Background()
	expenses := pg.NewTransactionRepository(ledger.DB)
	for _, transaction := range []domain.Transaction{
		{Amount: 0.1, Category: "Food's category", Date: "2026-01-01"},
		{Amount: 0.2, Category: "Food's category", Date: "2026-01-31"},
		{Amount: 5, Category: "Transport", Date: "2026-01-15"},
		{Amount: 50, Category: "Food's category", Date: "2025-12-31"},
		{Amount: 60, Category: "Food's category", Date: "2026-02-01"},
		{Amount: 100, Category: "Outside", Date: "2025-12-31"},
	} {
		if _, err := expenses.Add(ctx, transaction); err != nil {
			t.Fatal(err)
		}
	}
	reports := pg.NewReportRepository(ledger.DB)
	got, err := reports.Categories(ctx, "2026-01-01", "2026-01-31")
	want := []string{"Food's category", "Transport"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("categories=%v error=%v, want %v", got, err, want)
	}
	for category, total := range map[string]float64{"Food's category": 0.3, "Transport": 5, "Outside": 0, "missing": 0} {
		got, err := reports.SumByCategory(ctx, category, "2026-01-01", "2026-01-31")
		if err != nil || got != total {
			t.Fatalf("sum for %q=%v error=%v, want %v", category, got, err, total)
		}
	}
	if got, err := reports.SumByCategory(ctx, "Food's category", "2026-01-31", "2026-01-31"); err != nil || got != 0.2 {
		t.Fatalf("same-day sum=%v error=%v, want 0.2", got, err)
	}
	if got, err := reports.Categories(ctx, "2027-01-01", "2027-01-31"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty categories=%v error=%v", got, err)
	}
}
