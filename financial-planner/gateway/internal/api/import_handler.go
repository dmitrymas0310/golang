package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"

	"ledger"
)

func (h *Handler) importTransactions(w http.ResponseWriter, r *http.Request) {
	workers := ledger.DefaultImportWorkers
	if values, exists := r.URL.Query()["workers"]; exists {
		var err error
		if len(values) == 1 {
			workers, err = strconv.Atoi(values[0])
		}
		if len(values) != 1 || err != nil || workers < 1 || workers > ledger.MaxImportWorkers {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: fmt.Sprintf("workers must be an integer between 1 and %d", ledger.MaxImportWorkers)})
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
	transactions := make([]ledger.Transaction, len(request))
	for index, transaction := range request {
		if transaction == nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "body must be a JSON array of transaction objects"})
			return
		}
		transactions[index] = transaction.ToDomain()
	}

	result, err := h.service.ImportTransactions(r.Context(), transactions, workers)
	if contextErr := r.Context().Err(); contextErr != nil {
		err = contextErr
	}
	if err != nil {
		switch {
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			log.Printf("transaction import interrupted: accepted=%d rejected=%d: %v", result.Accepted, result.Rejected, err)
			writeRequestTimeout(w, err)
		case errors.Is(err, ledger.ErrValidation):
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		default:
			log.Printf("failed to import transactions: %v", err)
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
		}
		return
	}
	// Отказы отдельных элементов входят в сводку и не меняют HTTP-код.
	writeJSON(w, http.StatusOK, newBulkImportResponse(result))
}
