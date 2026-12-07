package api

import (
	"encoding/json"
	"io"
	"net/http"

	"google.golang.org/protobuf/types/known/emptypb"
)

func (h *Handler) listBudgets(w http.ResponseWriter, r *http.Request) {
	budgets, err := h.client.ListBudgets(r.Context(), &emptypb.Empty{})
	if writeRPCError(w, r, err) {
		return
	}
	response := make([]BudgetResponse, 0, len(budgets.GetBudgets()))
	for _, budget := range budgets.GetBudgets() {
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

	budget, err := h.client.SetBudget(r.Context(), request.ToProto())
	if writeRPCError(w, r, err) {
		return
	}

	writeJSON(w, http.StatusCreated, NewBudgetResponse(budget))
}
