package api

import (
	"net/http"

	"ledger"
)

// Handler обслуживает HTTP API через переданный интерфейс приложения.
type Handler struct {
	service ledger.Service
}

// NewHandler создаёт HTTP-обработчики. Сервис должен быть инициализирован вызывающим кодом.
func NewHandler(application ledger.Service) *Handler {
	return &Handler{service: application}
}

// RegisterRoutes подключает HTTP API с общим префиксом /api.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/ping", ping)

	routes := http.NewServeMux()
	routes.HandleFunc("GET /transactions", h.listTransactions)
	routes.HandleFunc("POST /transactions", h.createTransaction)
	routes.HandleFunc("GET /budgets", h.listBudgets)
	routes.HandleFunc("POST /budgets", h.createBudget)
	routes.HandleFunc("PUT /budgets", notImplemented)
	routes.HandleFunc("GET /reports/summary", h.reportSummary)

	mux.Handle("/api/", http.StripPrefix("/api", routes))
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
