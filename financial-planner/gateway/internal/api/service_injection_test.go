package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateway/internal/api"
	"ledger"
)

type budgetServiceStub struct {
	ledger.Service
	list func(context.Context) ([]ledger.Budget, error)
}

type requestContextKey struct{}

func (s budgetServiceStub) ListBudgets(ctx context.Context) ([]ledger.Budget, error) {
	return s.list(ctx)
}

func TestInjectedServiceReceivesRequestContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), requestContextKey{}, "request value"))
	defer cancel()
	for _, category := range []string{"Food", "Transport"} {
		t.Run(category, func(t *testing.T) {
			application := budgetServiceStub{list: func(got context.Context) ([]ledger.Budget, error) {
				if got.Value(requestContextKey{}) != ctx.Value(requestContextKey{}) {
					t.Fatal("handler lost a value from the parent request context")
				}
				if _, ok := got.Deadline(); !ok {
					t.Fatal("service context does not have the request deadline")
				}
				return []ledger.Budget{{Category: category, Limit: 100}}, nil
			}}
			mux := http.NewServeMux()
			api.NewHandler(application).RegisterRoutes(mux)
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/api/budgets", nil).WithContext(ctx)
			api.JSONMiddleware(mux).ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("response = %d: %s", response.Code, response.Body.String())
			}
			var want = `[{"category":"` + category + `","limit":100,"period":""}]`
			if response.Body.String() != want+"\n" {
				t.Fatalf("response = %s, want %s", response.Body.String(), want)
			}
		})
	}
}
