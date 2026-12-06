package api_test

import (
	"net/http"
	"testing"

	"gateway/internal/api"
	"ledger/testutil"
)

func TestServiceValidationBeforeDatabaseAccess(t *testing.T) {
	mux := http.NewServeMux()
	api.NewHandler(testutil.UnavailableService(t)).RegisterRoutes(mux)
	handler := api.JSONMiddleware(mux)
	for _, tt := range []struct{ path, body, want string }{
		{"/api/transactions", `{"amount":0,"category":"Food","date":"2026-11-02"}`, `{"error":"transaction amount must be greater than zero"}`},
		{"/api/transactions", `{"amount":10,"category":" ","date":"2026-11-02"}`, `{"error":"transaction category must not be empty"}`},
		{"/api/transactions", `{"amount":10,"category":"Food","date":"2026-02-30"}`, `{"error":"transaction date must have format YYYY-MM-DD"}`},
		{"/api/budgets", `{"category":"Food","limit":0}`, `{"error":"budget limit must be greater than zero"}`},
		{"/api/budgets", `{"category":" ","limit":100}`, `{"error":"budget category must not be empty"}`},
	} {
		t.Run(tt.body, func(t *testing.T) {
			assertHTTPJSON(t, handler, http.MethodPost, tt.path, tt.body, http.StatusBadRequest, tt.want)
		})
	}
}
