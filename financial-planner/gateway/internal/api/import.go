package api

import ledgerv1 "gateway/ledger/v1"

const (
	DefaultImportWorkers = 4
	MaxImportWorkers     = 32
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

func newBulkImportResponse(result *ledgerv1.BulkImportResponse) BulkImportResponse {
	response := BulkImportResponse{
		Accepted: int(result.GetAccepted()),
		Rejected: int(result.GetRejected()),
		Errors:   make([]BulkImportErrorResponse, 0, len(result.GetErrors())),
	}
	for _, failure := range result.GetErrors() {
		response.Errors = append(response.Errors, BulkImportErrorResponse{Index: int(failure.GetIndex()), Error: failure.GetError()})
	}
	return response
}
