package api_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"gateway/internal/api"
	"ledger"
)

func testReportHandlers(t *testing.T) {
	server := miniredis.RunT(t)
	t.Setenv("REDIS_ADDR", server.Addr())
	t.Setenv("REDIS_DB", "0")
	t.Setenv("REDIS_PASSWORD", "")
	handler := newTestHandler(t)
	assertHTTPJSON(t, handler, http.MethodPost, "/api/transactions",
		`{"amount":450,"category":"еда","date":"2025-09-10"}`, http.StatusCreated,
		`{"id":1,"amount":450,"category":"еда","description":"","date":"2025-09-10"}`)
	const path = "/api/reports/summary?from=2025-09-01&to=2025-09-30"
	const key = "report:summary:2025-09-01:2025-09-30"
	const initial = `{"еда":450}`
	assertHTTPJSON(t, handler, http.MethodGet, path, "", http.StatusOK, initial)
	if !server.Exists(key) || server.TTL(key) != ledger.ReportCacheTTL {
		t.Fatal("report was not cached with the expected TTL")
	}
	assertHTTPJSON(t, handler, http.MethodGet, path, "", http.StatusOK, initial)
	assertHTTPJSON(t, handler, http.MethodPost, "/api/transactions",
		`{"amount":50,"category":"еда","date":"2025-09-11"}`, http.StatusCreated,
		`{"id":2,"amount":50,"category":"еда","description":"","date":"2025-09-11"}`)
	assertHTTPJSON(t, handler, http.MethodGet, path, "", http.StatusOK, initial)
	server.FastForward(31 * time.Second)
	assertHTTPJSON(t, handler, http.MethodGet, path, "", http.StatusOK, `{"еда":500}`)
}

func TestReportHandlerInvalidRange(t *testing.T) {
	// Некорректный диапазон не должен доходить до интерфейса Ledger.
	t.Parallel()

	for _, tt := range []struct{ name, path, want string }{
		{"missing dates", "/api/reports/summary",
			`{"error":"invalid report date range: from must have format YYYY-MM-DD"}`},
		{"missing from", "/api/reports/summary?to=2025-09-30",
			`{"error":"invalid report date range: from must have format YYYY-MM-DD"}`},
		{"missing to", "/api/reports/summary?from=2025-09-01",
			`{"error":"invalid report date range: to must have format YYYY-MM-DD"}`},
		{"invalid from", "/api/reports/summary?from=2025/09/01&to=2025-09-30",
			`{"error":"invalid report date range: from must have format YYYY-MM-DD"}`},
		{"invalid to", "/api/reports/summary?from=2025-09-01&to=bad",
			`{"error":"invalid report date range: to must have format YYYY-MM-DD"}`},
		{"invalid calendar date", "/api/reports/summary?from=2025-02-29&to=2025-09-30",
			`{"error":"invalid report date range: from must have format YYYY-MM-DD"}`},
		{"timestamp instead of date", "/api/reports/summary?from=2025-09-01T00:00:00Z&to=2025-09-30",
			`{"error":"invalid report date range: from must have format YYYY-MM-DD"}`},
		{"reversed", "/api/reports/summary?from=2025-10-01&to=2025-09-30",
			`{"error":"invalid report date range: from must not be after to"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			application := &failingService{err: errors.New("must not be called")}
			mux := http.NewServeMux()
			api.NewHandler(application).RegisterRoutes(mux)
			assertHTTPJSON(t, api.JSONMiddleware(mux), http.MethodGet, tt.path, "", http.StatusBadRequest, tt.want)
			if application.calls != 0 {
				t.Fatalf("invalid dates reached Ledger %d times", application.calls)
			}
		})
	}
}

func TestReportSummaryResponse(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, from, to string
		summary        []ledger.ReportSummary
		want           string
	}{
		{"categories", "2026-11-01", "2026-11-30", []ledger.ReportSummary{{Category: "еда", Total: 1234.56}, {Category: "транспорт", Total: 789}}, `{"еда":1234.56,"транспорт":789}`},
		{"nil summary", "2026-11-01", "2026-11-30", nil, `{}`},
		{"empty summary", "2026-11-01", "2026-11-30", []ledger.ReportSummary{}, `{}`},
		{"same day", "2026-11-01", "2026-11-01", []ledger.ReportSummary{{Category: "еда", Total: 10}}, `{"еда":10}`},
		{"leap day", "2024-02-29", "2024-02-29", []ledger.ReportSummary{{Category: "еда", Total: 10}}, `{"еда":10}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			called := false
			application := contractService{reportSummary: func(ctx context.Context, from, to string) ([]ledger.ReportSummary, error) {
				called = true
				if from != tt.from || to != tt.to {
					t.Errorf("unexpected Ledger interval: %q, %q", from, to)
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Error("report service did not receive request deadline")
				}
				return tt.summary, nil
			}}
			assertContract(t, application, context.Background(), http.MethodGet, "/api/reports/summary?from="+tt.from+"&to="+tt.to, "", http.StatusOK, tt.want)
			if !called {
				t.Fatal("Ledger service was not called")
			}
		})
	}
}
