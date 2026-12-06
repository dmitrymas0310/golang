package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateway/internal/api"
	"ledger"
)

type importServiceStub struct {
	ledger.Service
	importTransactions func(context.Context, []ledger.Transaction, int) (ledger.BulkImportResult, error)
}

func (s importServiceStub) ImportTransactions(ctx context.Context, transactions []ledger.Transaction, workers int) (ledger.BulkImportResult, error) {
	return s.importTransactions(ctx, transactions, workers)
}

func TestBulkImportContract(t *testing.T) {
	t.Parallel()
	for _, query := range []string{"", "?workers=1", "?workers=4", "?workers=32"} {
		t.Run(query, func(t *testing.T) {
			t.Parallel()
			workers := ledger.DefaultImportWorkers
			if query == "?workers=1" {
				workers = 1
			} else if query == "?workers=32" {
				workers = 32
			}
			ctx := context.WithValue(t.Context(), requestContextKey{}, "bulk request")
			called := false
			application := importServiceStub{importTransactions: func(got context.Context, transactions []ledger.Transaction, gotWorkers int) (ledger.BulkImportResult, error) {
				called = true
				want := []ledger.Transaction{{Amount: 10, Category: "Food", Description: "Lunch", Date: "2026-11-02"}, {Amount: 0}}
				if !reflect.DeepEqual(transactions, want) || gotWorkers != workers || got.Value(requestContextKey{}) != "bulk request" {
					t.Errorf("Ledger received transactions=%v workers=%d context=%v", transactions, gotWorkers, got.Value(requestContextKey{}))
				}
				if _, ok := got.Deadline(); !ok {
					t.Error("bulk import did not receive request deadline")
				}
				return ledger.BulkImportResult{Accepted: 1, Rejected: 1, Errors: []ledger.BulkImportError{{Index: 1, Err: inputError{"transaction amount must be greater than zero"}}}}, nil
			}}
			assertContract(t, application, ctx, http.MethodPost, "/api/transactions/bulk"+query,
				`[{"id":999,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"},{"amount":0}]`, 200,
				`{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"transaction amount must be greater than zero"}]}`)
			if !called {
				t.Fatal("bulk service was not called")
			}
		})
	}
}

func TestBulkImportInvalidRequestDoesNotCallService(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, query, body, message string }{
		{"empty", "", "", "invalid JSON body"},
		{"object", "", `{}`, "invalid JSON body"},
		{"malformed", "", `[{`, "invalid JSON body"},
		{"bad item type", "", `[1]`, "invalid JSON body"},
		{"wrong field type", "", `[{"amount":"ten"}]`, "invalid JSON body"},
		{"null", "", `null`, "body must be a JSON array of transaction objects"},
		{"null item", "", `[{},null]`, "body must be a JSON array of transaction objects"},
		{"extra array", "", `[] []`, "body must contain a single JSON array"},
		{"trailing garbage", "", `[] invalid`, "body must contain a single JSON array"},
		{"zero workers", "?workers=0", `[]`, "workers must be an integer between 1 and 32"},
		{"negative workers", "?workers=-1", `[]`, "workers must be an integer between 1 and 32"},
		{"too many workers", "?workers=33", `[]`, "workers must be an integer between 1 and 32"},
		{"text workers", "?workers=many", `[]`, "workers must be an integer between 1 and 32"},
		{"fractional workers", "?workers=1.5", `[]`, "workers must be an integer between 1 and 32"},
		{"empty workers", "?workers=", `[]`, "workers must be an integer between 1 and 32"},
		{"repeated workers", "?workers=1&workers=2", `[]`, "workers must be an integer between 1 and 32"},
		{"overflow workers", "?workers=999999999999999999999999", `[]`, "workers must be an integer between 1 and 32"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			application := &failingService{err: errors.New("must not be called")}
			payload, err := json.Marshal(map[string]string{"error": tt.message})
			if err != nil {
				t.Fatal(err)
			}
			assertContract(t, application, t.Context(), http.MethodPost, "/api/transactions/bulk"+tt.query, tt.body, 400, string(payload))
			if application.calls != 0 {
				t.Fatal("invalid request reached Ledger")
			}
		})
	}
}

func TestBulkImportEmptyResponseAndItemErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, body, want string
		result           ledger.BulkImportResult
	}{
		{"empty", `[]`, `{"accepted":0,"rejected":0,"errors":[]}`, ledger.BulkImportResult{}},
		{"all accepted", `[{},{}]`, `{"accepted":2,"rejected":0,"errors":[]}`, ledger.BulkImportResult{Accepted: 2}},
		{"mixed with multiple errors", `[{},{},{},{}]`, `{"accepted":2,"rejected":2,"errors":[{"index":1,"error":"budget exceeded"},{"index":3,"error":"transaction date must have format YYYY-MM-DD"}]}`,
			ledger.BulkImportResult{Accepted: 2, Rejected: 2, Errors: []ledger.BulkImportError{
				{Index: 1, Err: ledger.ErrBudgetExceeded},
				{Index: 3, Err: inputError{"transaction date must have format YYYY-MM-DD"}},
			}}},
		{"item errors", `[{},{},{}]`, `{"accepted":0,"rejected":3,"errors":[{"index":0,"error":"budget exceeded"},{"index":1,"error":"invalid transaction"},{"index":2,"error":"internal server error"}]}`,
			ledger.BulkImportResult{Rejected: 3, Errors: []ledger.BulkImportError{
				{Index: 0, Err: fmt.Errorf("budget: %w", ledger.ErrBudgetExceeded)},
				{Index: 1, Err: inputError{"invalid transaction"}},
				{Index: 2, Err: errors.New("private SQL connection details")},
			}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			application := importServiceStub{importTransactions: func(context.Context, []ledger.Transaction, int) (ledger.BulkImportResult, error) {
				return tt.result, nil
			}}
			assertContract(t, application, t.Context(), http.MethodPost, "/api/transactions/bulk", tt.body, 200, tt.want)
		})
	}
}

func TestBulkImportServiceErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, want string
		err        error
		status     int
	}{
		{"canceled", `{"error":"request canceled"}`, fmt.Errorf("import: %w", context.Canceled), 504},
		{"deadline", `{"error":"request timed out"}`, fmt.Errorf("import: %w", context.DeadlineExceeded), 504},
		{"storage", `{"error":"internal server error"}`, errors.New("private SQL details"), 500},
		{"validation", `{"error":"invalid workers"}`, inputError{"invalid workers"}, 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			application := &failingService{err: tt.err}
			assertContract(t, application, t.Context(), http.MethodPost, "/api/transactions/bulk", `[]`, tt.status, tt.want)
			if application.calls != 1 {
				t.Fatalf("service calls = %d, want 1", application.calls)
			}
		})
	}
}

func TestBulkImportPartialSummaryReturnsTimeout(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, message string
		cause         error
	}{
		{"cancel", "request canceled", context.Canceled},
		{"deadline", "request timed out", context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			application := importServiceStub{importTransactions: func(context.Context, []ledger.Transaction, int) (ledger.BulkImportResult, error) {
				return ledger.BulkImportResult{Accepted: 2, Rejected: 1, Errors: []ledger.BulkImportError{{Index: 2, Err: tt.cause}}}, fmt.Errorf("import interrupted: %w", tt.cause)
			}}
			assertContract(t, application, t.Context(), http.MethodPost, "/api/transactions/bulk", `[{},{},{},{}]`, 504, `{"error":"`+tt.message+`"}`)
		})
	}
}

func TestBulkImportStopsOnRequestTimeout(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	application := importServiceStub{importTransactions: func(got context.Context, _ []ledger.Transaction, _ int) (ledger.BulkImportResult, error) {
		defer close(done)
		<-got.Done()
		return ledger.BulkImportResult{}, got.Err()
	}}
	assertContract(t, application, ctx, http.MethodPost, "/api/transactions/bulk", `[{}]`, 504, `{"error":"request timed out"}`)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("import survived request cancellation")
	}
}

func TestBulkImportPostOnly(t *testing.T) {
	t.Parallel()
	application := &failingService{}
	assertContract(t, application, t.Context(), http.MethodGet, "/api/transactions/bulk", "", 405, `{"error":"Method Not Allowed"}`)
	if application.calls != 0 {
		t.Fatal("wrong HTTP method reached Ledger")
	}
}

func TestBulkImportPostgreSQL(t *testing.T) {
	handler, application := newTestApplication(t)
	if err := application.SetBudget(t.Context(), ledger.Budget{Category: "Food", Limit: 100}); err != nil {
		t.Fatal(err)
	}
	items := make([]api.CreateTransactionRequest, 21)
	for i := range items {
		items[i] = api.CreateTransactionRequest{Amount: 10, Category: "Food", Date: "2026-11-02"}
	}
	items[20].Amount = 0
	body, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/transactions/bulk?workers=4", strings.NewReader(string(body))))
	var result api.BulkImportResponse
	if response.Code != 200 {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Accepted != 10 || result.Rejected != 11 || len(result.Errors) != 11 {
		t.Fatalf("result = %+v", result)
	}
	previous := -1
	for _, failure := range result.Errors {
		if failure.Index <= previous || failure.Index > 20 {
			t.Fatalf("unexpected error index order: %+v", result.Errors)
		}
		previous = failure.Index
		want := "budget exceeded"
		if failure.Index == 20 {
			want = "transaction amount must be greater than zero"
		}
		if failure.Error != want {
			t.Fatalf("failure = %+v, want %q", failure, want)
		}
	}
	saved, err := application.ListTransactions(t.Context())
	if err != nil || len(saved) != 10 {
		t.Fatalf("saved transactions = %v, error = %v", saved, err)
	}
	var total float64
	for _, transaction := range saved {
		total += transaction.Amount
	}
	if total != 100 {
		t.Fatalf("import exceeded budget: %v", total)
	}
	assertHTTPJSON(t, handler, http.MethodPost, "/api/transactions/bulk", `[]`, 200, `{"accepted":0,"rejected":0,"errors":[]}`)
}
