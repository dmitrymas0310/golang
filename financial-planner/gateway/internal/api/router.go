package api

import (
	"context"
	"net/http"
	"time"

	authv1 "gateway/auth/v1"
	"gateway/internal/security"
	ledgerv1 "gateway/ledger/v1"
)

// Handler обслуживает HTTP API через переданный gRPC-клиент Ledger.
type Handler struct {
	auth     authv1.AuthServiceClient
	verifier *security.Verifier
	client   ledgerv1.LedgerServiceClient
	timeout  time.Duration
	ready    func(context.Context) error
}

type Option func(*Handler)

func WithRequestTimeout(timeout time.Duration) Option {
	return func(h *Handler) { h.timeout = timeout }
}
func WithReadiness(ready func(context.Context) error) Option {
	return func(h *Handler) { h.ready = ready }
}

// NewHandler получает gRPC-клиент, соединением владеет вызывающий код.
func NewHandler(client ledgerv1.LedgerServiceClient, options ...Option) *Handler {
	h := &Handler{client: client, timeout: DefaultRequestTimeout}
	for _, option := range options {
		option(h)
	}
	return h
}

// RegisterRoutes подключает маршруты Gateway с общим таймаутом запросов.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	rootRoutes := http.NewServeMux()
	rootRoutes.HandleFunc("/ping", ping)
	rootRoutes.HandleFunc("GET /openapi.json", openAPI)
	rootRoutes.HandleFunc("GET /ready", h.readiness)
	if h.auth != nil {
		rootRoutes.HandleFunc("POST /auth/register", func(w http.ResponseWriter, r *http.Request) { h.credentials(w, r, true) })
		rootRoutes.HandleFunc("POST /auth/login", func(w http.ResponseWriter, r *http.Request) { h.credentials(w, r, false) })
	}

	routes := http.NewServeMux()
	routes.HandleFunc("GET /transactions", h.listTransactions)
	routes.HandleFunc("GET /transactions/export.csv", h.exportCSV)
	routes.HandleFunc("POST /transactions/import.csv", h.importCSV)
	routes.HandleFunc("GET /reports/details", h.reportDetails)
	routes.HandleFunc("POST /transactions", h.createTransaction)
	routes.HandleFunc("POST /transactions/bulk", h.importTransactions)
	routes.HandleFunc("GET /budgets", h.listBudgets)
	routes.HandleFunc("POST /budgets", h.createBudget)
	routes.HandleFunc("PUT /budgets", notImplemented)
	routes.HandleFunc("GET /reports/summary", h.reportSummary)

	rootRoutes.Handle("/api/", http.StripPrefix("/api", h.authenticate(routes)))
	mux.Handle("/", timeoutMiddleware(rootRoutes, h.timeout))
}

func (h *Handler) readiness(w http.ResponseWriter, r *http.Request) {
	if h.ready == nil || h.ready(r.Context()) != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "service not ready"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, errorResponse{Error: "handler not implemented"})
}

func ping(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "pong"})
}
