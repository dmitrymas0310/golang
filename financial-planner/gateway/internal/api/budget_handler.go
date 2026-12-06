package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"ledger"
)

func (h *Handler) listBudgets(w http.ResponseWriter, r *http.Request) {
	budgets, err := h.service.ListBudgets(r.Context())
	if err != nil {
		log.Printf("failed to list budgets: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
		return
	}
	response := make([]BudgetResponse, 0, len(budgets))
	for _, budget := range budgets {
		response = append(response, NewBudgetResponse(budget))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) createBudget(w http.ResponseWriter, r *http.Request) {
	var request CreateBudgetRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON body"})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "body must contain a single JSON object"})
		return
	}

	budget := request.ToDomain()
	if err := h.service.SetBudget(r.Context(), budget); err != nil {
		if errors.Is(err, ledger.ErrValidation) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		log.Printf("failed to set budget: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
		return
	}

	writeJSON(w, http.StatusCreated, NewBudgetResponse(budget))
}
