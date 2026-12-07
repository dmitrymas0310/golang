package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	ledgerv1 "gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestTimeoutMiddlewareSuccess(t *testing.T) {
	t.Parallel()
	type contextKey struct{}
	parent := context.WithValue(context.Background(), contextKey{}, "request value")
	request := authorizedRequest(http.MethodGet, "/", nil).WithContext(parent)
	var child context.Context
	before := time.Now()
	handler := TimeoutMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		child = r.Context()
		w.Header().Set("X-Request-ID", "test-request")
		writeJSON(w, http.StatusCreated, map[string]string{"message": "created"})
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	after := time.Now()
	if response.Code != http.StatusCreated || strings.TrimSpace(response.Body.String()) != `{"message":"created"}` || response.Header().Get("X-Request-ID") != "test-request" {
		t.Fatalf("successful response changed: %d %v %s", response.Code, response.Header(), response.Body.String())
	}
	if child == nil || child == parent || child.Value(contextKey{}) != "request value" {
		t.Fatal("handler did not receive a derived request context with parent values")
	}
	deadline, ok := child.Deadline()
	if !ok || deadline.Before(before.Add(DefaultRequestTimeout)) || deadline.After(after.Add(DefaultRequestTimeout)) {
		t.Fatalf("unexpected deadline: %v, present=%t", deadline, ok)
	}
	if !errors.Is(child.Err(), context.Canceled) || parent.Err() != nil || request.Context() != parent {
		t.Fatal("middleware did not release its context or modified the parent request")
	}
}

func TestTimeoutMiddlewareDiscardsPartialAndLateResponse(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	started := make(chan context.Context, 1)
	lateWrite := make(chan error, 1)
	finished := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	handler := timeoutMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		w.Header().Set("X-Partial", "must not escape")
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("partial response"))
		started <- r.Context()
		// Имитируем обработчик, который не завершился сразу после отмены.
		<-release
		w.Header().Set("X-Late", "must not escape")
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte("late response"))
		lateWrite <- err
	}), 20*time.Millisecond)
	response := httptest.NewRecorder()
	returned := make(chan struct{})
	go func() {
		handler.ServeHTTP(response, authorizedRequest(http.MethodGet, "/", nil))
		close(returned)
	}()
	var child context.Context
	select {
	case child = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not start")
	}
	awaitClosed(t, returned)
	assertTimeoutResponse(t, response, "request timed out")
	if !errors.Is(child.Err(), context.DeadlineExceeded) {
		t.Fatalf("handler context error = %v, want DeadlineExceeded", child.Err())
	}
	if response.Header().Get("X-Partial") != "" || response.Header().Get("Content-Length") != "" {
		t.Fatal("timeout response contains partial handler headers")
	}
	unblock()
	awaitClosed(t, finished)
	if err := <-lateWrite; !errors.Is(err, http.ErrHandlerTimeout) {
		t.Fatalf("late write error = %v, want ErrHandlerTimeout", err)
	}
	assertTimeoutResponse(t, response, "request timed out")
	if response.Header().Get("X-Late") != "" {
		t.Fatal("late response changed client headers")
	}
}

func TestTimeoutMiddlewareHonorsParentDeadline(t *testing.T) {
	t.Parallel()
	parent, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	wantDeadline, _ := parent.Deadline()
	gotDeadline := make(chan time.Time, 1)
	handler := TimeoutMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadline, _ := r.Context().Deadline()
		gotDeadline <- deadline
		writeJSON(w, http.StatusOK, map[string]string{"message": "done"})
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, authorizedRequest(http.MethodGet, "/", nil).WithContext(parent))
	if got := <-gotDeadline; !got.Equal(wantDeadline) {
		t.Fatalf("deadline = %v, want earlier parent deadline %v", got, wantDeadline)
	}
	if response.Code != http.StatusOK {
		t.Fatalf("successful response status = %d", response.Code)
	}
}

func TestTimeoutMiddlewareAlreadyCanceled(t *testing.T) {
	t.Parallel()
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	handler := TimeoutMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("handler started with an already canceled request")
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, authorizedRequest(http.MethodGet, "/", nil).WithContext(parent))
	assertTimeoutResponse(t, response, "request canceled")
}

func TestTimeoutMiddlewarePropagatesPanicToJSONMiddleware(t *testing.T) {
	t.Parallel()
	handler := JSONMiddleware(TimeoutMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("partial private output"))
		panic("private panic details")
	})))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, authorizedRequest(http.MethodGet, "/", nil))
	assertInternalError(t, response)
}

type cancellationService struct {
	ledgerv1.LedgerServiceClient
	started  chan context.Context
	finished chan struct{}
}

func (s *cancellationService) wait(ctx context.Context) error {
	s.started <- ctx
	<-ctx.Done()
	close(s.finished)
	return ctx.Err()
}
func (s *cancellationService) SetBudget(ctx context.Context, _ *ledgerv1.CreateBudgetRequest, _ ...grpc.CallOption) (*ledgerv1.Budget, error) {
	return nil, s.wait(ctx)
}
func (s *cancellationService) ListBudgets(ctx context.Context, _ *emptypb.Empty, _ ...grpc.CallOption) (*ledgerv1.ListBudgetsResponse, error) {
	return nil, s.wait(ctx)
}
func (s *cancellationService) AddTransaction(ctx context.Context, _ *ledgerv1.CreateTransactionRequest, _ ...grpc.CallOption) (*ledgerv1.Transaction, error) {
	return nil, s.wait(ctx)
}
func (s *cancellationService) ListTransactions(ctx context.Context, _ *emptypb.Empty, _ ...grpc.CallOption) (*ledgerv1.ListTransactionsResponse, error) {
	return nil, s.wait(ctx)
}
func (s *cancellationService) GetReportSummary(ctx context.Context, _ *ledgerv1.ReportSummaryRequest, _ ...grpc.CallOption) (*ledgerv1.ReportSummaryResponse, error) {
	return nil, s.wait(ctx)
}
func (s *cancellationService) ImportTransactions(ctx context.Context, _ *ledgerv1.BulkImportRequest, _ ...grpc.CallOption) (*ledgerv1.BulkImportResponse, error) {
	return nil, s.wait(ctx)
}

func TestRegisteredAPIRoutesPropagateCancellation(t *testing.T) {
	for _, tt := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/budgets", ""},
		{http.MethodPost, "/api/budgets", `{"category":"Food","limit":100}`},
		{http.MethodGet, "/api/transactions", ""},
		{http.MethodPost, "/api/transactions", `{"amount":10,"category":"Food","date":"2026-11-02"}`},
		{http.MethodPost, "/api/transactions/bulk", `[{"amount":10,"category":"Food","date":"2026-11-02"}]`},
		{http.MethodGet, "/api/reports/summary?from=2026-11-01&to=2026-11-30", ""},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			t.Parallel()
			application := &cancellationService{started: make(chan context.Context, 1), finished: make(chan struct{})}
			mux := http.NewServeMux()
			authorizedHandler(application).RegisterRoutes(mux)
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			request := authorizedRequest(tt.method, tt.path, strings.NewReader(tt.body)).WithContext(parent)
			response := httptest.NewRecorder()
			returned := make(chan struct{})
			go func() {
				JSONMiddleware(mux).ServeHTTP(response, request)
				close(returned)
			}()
			select {
			case child := <-application.started:
				if _, ok := child.Deadline(); !ok || child == parent {
					t.Fatal("API service did not receive a context with timeout")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("API handler did not call service")
			}
			cancel()
			awaitClosed(t, returned)
			awaitClosed(t, application.finished)
			assertTimeoutResponse(t, response, "request canceled")
		})
	}
}

func awaitClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("request or handler did not finish")
	}
}

func assertTimeoutResponse(t *testing.T, response *httptest.ResponseRecorder, message string) {
	t.Helper()
	if response.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504: %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("unexpected Content-Type: %q", response.Header().Get("Content-Type"))
	}
	want := `{"error":"` + message + `"}`
	if got := strings.TrimSpace(response.Body.String()); got != want {
		t.Fatalf("body = %s, want %s", got, want)
	}
}
