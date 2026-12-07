package api

import (
	"encoding/json"
	"io"
	"net/http"

	"google.golang.org/protobuf/types/known/emptypb"
)

func (h *Handler) listTransactions(w http.ResponseWriter, r *http.Request) {
	transactions, err := h.client.ListTransactions(r.Context(), &emptypb.Empty{})
	if writeRPCError(w, r, err) {
		return
	}
	response := make([]TransactionResponse, 0, len(transactions.GetTransactions()))
	for _, tx := range transactions.GetTransactions() {
		response = append(response, NewTransactionResponse(tx))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) createTransaction(w http.ResponseWriter, r *http.Request) {
	var request CreateTransactionRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON body"})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "body must contain a single JSON object"})
		return
	}

	created, err := h.client.AddTransaction(r.Context(), request.ToProto())
	if writeRPCError(w, r, err) {
		return
	}

	writeJSON(w, http.StatusCreated, NewTransactionResponse(created))
}
