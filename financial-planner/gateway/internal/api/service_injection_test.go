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

func (s budgetServiceStub) ListBudgets(ctx context.Context) ([]ledger.Budget, error) {
	return s.list(ctx)
}

func TestInjectedServiceReceivesRequestContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, category := range []string{"Food", "Transport"} {
		t.Run(category, func(t *testing.T) {
			application := budgetServiceStub{list: func(got context.Context) ([]ledger.Budget, error) {
				if got != ctx {
					t.Fatal("handler did not pass request context")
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
