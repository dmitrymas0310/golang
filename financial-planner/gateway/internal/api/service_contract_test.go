package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateway/internal/api"
	"ledger"
)

type contractService struct {
	ledger.Service
	setBudget        func(context.Context, ledger.Budget) error
	addTransaction   func(context.Context, ledger.Transaction) (ledger.Transaction, error)
	listTransactions func(context.Context) ([]ledger.Transaction, error)
	reportSummary    func(context.Context, string, string) ([]ledger.ReportSummary, error)
}

func (s contractService) SetBudget(ctx context.Context, b ledger.Budget) error {
	return s.setBudget(ctx, b)
}
func (s contractService) AddTransaction(ctx context.Context, tx ledger.Transaction) (ledger.Transaction, error) {
	return s.addTransaction(ctx, tx)
}
func (s contractService) ListTransactions(ctx context.Context) ([]ledger.Transaction, error) {
	return s.listTransactions(ctx)
}
func (s contractService) GetReportSummary(ctx context.Context, from, to string) ([]ledger.ReportSummary, error) {
	return s.reportSummary(ctx, from, to)
}

func TestHandlerDTOsAndRequestContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), requestContextKey{}, "contract request"))
	defer cancel()
	checkContext := func(t *testing.T, got context.Context) {
		t.Helper()
		if got.Value(requestContextKey{}) != ctx.Value(requestContextKey{}) {
			t.Fatal("handler lost a value from the parent request context")
		}
		if _, ok := got.Deadline(); !ok {
			t.Fatal("service context does not have the request deadline")
		}
	}
	t.Run("create budget", func(t *testing.T) {
		called := false
		application := contractService{setBudget: func(got context.Context, budget ledger.Budget) error {
			checkContext(t, got)
			called = true
			if budget != (ledger.Budget{Category: "Food", Limit: 100}) {
				t.Fatalf("service received unexpected budget: %v", budget)
			}
			return nil
		}}
		assertContract(t, application, ctx, http.MethodPost, "/api/budgets",
			`{"category":"Food","limit":100,"period":"ignored"}`, http.StatusCreated,
			`{"category":"Food","limit":100,"period":""}`)
		if !called {
			t.Fatal("budget service was not called")
		}
	})
	t.Run("create transaction", func(t *testing.T) {
		called := false
		application := contractService{addTransaction: func(got context.Context, tx ledger.Transaction) (ledger.Transaction, error) {
			checkContext(t, got)
			called = true
			if tx != (ledger.Transaction{Amount: 10, Category: "Food", Description: "Lunch", Date: "2026-11-02"}) {
				t.Fatalf("service received unexpected transaction: %v", tx)
			}
			tx.ID = 42
			return tx, nil
		}}
		assertContract(t, application, ctx, http.MethodPost, "/api/transactions",
			`{"id":999,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}`, http.StatusCreated,
			`{"id":42,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}`)
		if !called {
			t.Fatal("transaction service was not called")
		}
	})
	t.Run("list transactions", func(t *testing.T) {
		application := contractService{listTransactions: func(got context.Context) ([]ledger.Transaction, error) {
			checkContext(t, got)
			return []ledger.Transaction{{ID: 42, Amount: 10, Category: "Food", Description: "Lunch", Date: "2026-11-02"}}, nil
		}}
		assertContract(t, application, ctx, http.MethodGet, "/api/transactions", "", http.StatusOK,
			`[{"id":42,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}]`)
	})
	t.Run("report", func(t *testing.T) {
		application := contractService{reportSummary: func(got context.Context, from, to string) ([]ledger.ReportSummary, error) {
			checkContext(t, got)
			if from != "2026-11-01" || to != "2026-11-30" {
				t.Fatalf("service received unexpected range: %q, %q", from, to)
			}
			return []ledger.ReportSummary{{Category: "Food", Total: 10}}, nil
		}}
		assertContract(t, application, ctx, http.MethodGet, "/api/reports/summary?from=2026-11-01&to=2026-11-30", "", http.StatusOK,
			`{"Food":10}`)
	})
	t.Run("empty collections", func(t *testing.T) {
		application := contractService{
			Service: budgetServiceStub{list: func(got context.Context) ([]ledger.Budget, error) {
				checkContext(t, got)
				return nil, nil
			}},
			listTransactions: func(got context.Context) ([]ledger.Transaction, error) {
				checkContext(t, got)
				return nil, nil
			},
		}
		for _, path := range []string{"/api/budgets", "/api/transactions"} {
			assertContract(t, application, ctx, http.MethodGet, path, "", http.StatusOK, `[]`)
		}
	})
}

type failingService struct {
	err   error
	calls int
}

func (s *failingService) SetBudget(context.Context, ledger.Budget) error {
	s.calls++
	return s.err
}
func (s *failingService) ListBudgets(context.Context) ([]ledger.Budget, error) {
	s.calls++
	return nil, s.err
}
func (s *failingService) AddTransaction(context.Context, ledger.Transaction) (ledger.Transaction, error) {
	s.calls++
	return ledger.Transaction{}, s.err
}
func (s *failingService) ListTransactions(context.Context) ([]ledger.Transaction, error) {
	s.calls++
	return nil, s.err
}
func (s *failingService) GetReportSummary(context.Context, string, string) ([]ledger.ReportSummary, error) {
	s.calls++
	return nil, s.err
}

func (s *failingService) ImportTransactions(context.Context, []ledger.Transaction, int) (ledger.BulkImportResult, error) {
	s.calls++
	return ledger.BulkImportResult{}, s.err
}

type inputError struct {
	message string
}

func (e inputError) Error() string { return e.message }
func (e inputError) Unwrap() error { return ledger.ErrValidation }

func TestHandlerServiceErrorContracts(t *testing.T) {
	t.Parallel()
	storageErr := errors.New("private storage details")
	tests := []struct {
		name, method, path, body string
		err                      error
		status                   int
		want                     string
	}{
		{"budget validation", http.MethodPost, "/api/budgets", `{"category":"Food","limit":0}`,
			inputError{"budget limit must be greater than zero"}, 400, `{"error":"budget limit must be greater than zero"}`},
		{"transaction validation", http.MethodPost, "/api/transactions", `{"amount":0}`,
			inputError{"transaction amount must be greater than zero"}, 400, `{"error":"transaction amount must be greater than zero"}`},
		{"budget exceeded", http.MethodPost, "/api/transactions", `{"amount":10,"category":"Food","date":"2026-11-02"}`,
			fmt.Errorf("add transaction: %w", ledger.ErrBudgetExceeded), 409, `{"error":"budget exceeded"}`},
		{"Ledger report range error", http.MethodGet, "/api/reports/summary?from=2026-11-01&to=2026-11-30", "",
			fmt.Errorf("%w: from must have format YYYY-MM-DD", ledger.ErrInvalidReportRange), 400,
			`{"error":"invalid report date range: from must have format YYYY-MM-DD"}`},
		{"report canceled", http.MethodGet, "/api/reports/summary?from=2026-11-01&to=2026-11-30", "",
			fmt.Errorf("report worker: %w", context.Canceled), 504, `{"error":"request canceled"}`},
		{"report deadline", http.MethodGet, "/api/reports/summary?from=2026-11-01&to=2026-11-30", "",
			fmt.Errorf("report worker: %w", context.DeadlineExceeded), 504, `{"error":"request timed out"}`},
		{"budget storage", http.MethodPost, "/api/budgets", `{"category":"Food","limit":100}`,
			storageErr, 500, `{"error":"internal server error"}`},
		{"transaction storage", http.MethodPost, "/api/transactions", `{"amount":10,"category":"Food","date":"2026-11-02"}`,
			storageErr, 500, `{"error":"internal server error"}`},
		{"budget list storage", http.MethodGet, "/api/budgets", "", storageErr, 500, `{"error":"internal server error"}`},
		{"transaction list storage", http.MethodGet, "/api/transactions", "", storageErr, 500, `{"error":"internal server error"}`},
		{"report storage", http.MethodGet, "/api/reports/summary?from=2026-11-01&to=2026-11-30", "",
			storageErr, 500, `{"error":"internal server error"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			application := &failingService{err: tt.err}
			assertContract(t, application, context.Background(), tt.method, tt.path, tt.body, tt.status, tt.want)
			if application.calls != 1 {
				t.Fatalf("service calls = %d, want 1", application.calls)
			}
		})
	}
}

func TestInvalidJSONDoesNotCallService(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/api/budgets", "/api/transactions"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			application := &failingService{err: errors.New("must not be called")}
			assertContract(t, application, context.Background(), http.MethodPost, path, `{`, 400, `{"error":"invalid JSON body"}`)
			assertContract(t, application, context.Background(), http.MethodPost, path, `{} {}`, 400, `{"error":"body must contain a single JSON object"}`)
			if application.calls != 0 {
				t.Fatalf("malformed JSON reached service %d times", application.calls)
			}
		})
	}
}

func assertContract(t *testing.T, application ledger.Service, ctx context.Context, method, path, body string, status int, want string) {
	t.Helper()
	mux := http.NewServeMux()
	api.NewHandler(application).RegisterRoutes(mux)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
	api.JSONMiddleware(mux).ServeHTTP(response, request)
	if response.Code != status || response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("response status=%d type=%q body=%s", response.Code, response.Header().Get("Content-Type"), response.Body.String())
	}
	if strings.TrimSpace(response.Body.String()) != want {
		t.Fatalf("response = %s, want %s", response.Body.String(), want)
	}
}
