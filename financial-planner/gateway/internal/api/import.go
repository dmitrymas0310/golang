package api

import (
	"context"
	"errors"

	"ledger"
)

// BulkImportErrorResponse — исходный индекс элемента и сообщение для клиента.
type BulkImportErrorResponse struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

// BulkImportResponse возвращается с 200 OK после завершённого импорта,
// включая частичный или полный отказ по отдельным элементам. Errors всегда массив.
type BulkImportResponse struct {
	Accepted int                       `json:"accepted"`
	Rejected int                       `json:"rejected"`
	Errors   []BulkImportErrorResponse `json:"errors"`
}

func newBulkImportResponse(result ledger.BulkImportResult) BulkImportResponse {
	response := BulkImportResponse{
		Accepted: result.Accepted,
		Rejected: result.Rejected,
		Errors:   make([]BulkImportErrorResponse, 0, len(result.Errors)),
	}
	for _, failure := range result.Errors {
		message := "internal server error"
		switch {
		case errors.Is(failure.Err, ledger.ErrValidation):
			message = failure.Err.Error()
		case errors.Is(failure.Err, ledger.ErrBudgetExceeded):
			message = "budget exceeded"
		case errors.Is(failure.Err, context.Canceled):
			message = "request canceled"
		case errors.Is(failure.Err, context.DeadlineExceeded):
			message = "request timed out"
		}
		response.Errors = append(response.Errors, BulkImportErrorResponse{Index: failure.Index, Error: message})
	}
	return response
}
