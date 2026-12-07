package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	ledgerv1 "gateway/ledger/v1"
)

func (h *Handler) importTransactions(w http.ResponseWriter, r *http.Request) {
	workers := DefaultImportWorkers
	if values, exists := r.URL.Query()["workers"]; exists {
		var err error
		if len(values) == 1 {
			workers, err = strconv.Atoi(values[0])
		}
		if len(values) != 1 || err != nil || workers < 1 || workers > MaxImportWorkers {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: fmt.Sprintf("workers must be an integer between 1 and %d", MaxImportWorkers)})
			return
		}
	}

	var request []*CreateTransactionRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON body"})
		return
	}
	if request == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "body must be a JSON array of transaction objects"})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "body must contain a single JSON array"})
		return
	}
	transactions := make([]*ledgerv1.CreateTransactionRequest, len(request))
	for index, transaction := range request {
		if transaction == nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "body must be a JSON array of transaction objects"})
			return
		}
		transactions[index] = transaction.ToProto()
	}

	result, err := h.client.ImportTransactions(r.Context(), &ledgerv1.BulkImportRequest{Transactions: transactions, Workers: int32(workers)})
	if writeRPCError(w, r, err) {
		return
	}
	// Отказы отдельных элементов входят в сводку и не меняют HTTP-код.
	writeJSON(w, http.StatusOK, newBulkImportResponse(result))
}
