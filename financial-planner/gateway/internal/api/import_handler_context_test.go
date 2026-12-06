package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"ledger"
)

type completedImportService struct {
	ledger.Service
	interrupt func(context.Context)
}

func (s completedImportService) ImportTransactions(ctx context.Context, _ []ledger.Transaction, _ int) (ledger.BulkImportResult, error) {
	s.interrupt(ctx)
	// Даже nil-ошибка не превращает результат после отмены в успешный HTTP-ответ.
	return ledger.BulkImportResult{Accepted: 1}, nil
}

func TestBulkImportHandlerDiscardsResultAfterCancellation(t *testing.T) {
	t.Parallel()
	for _, deadline := range []bool{false, true} {
		message := "request canceled"
		if deadline {
			message = "request timed out"
		}
		t.Run(message, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				if deadline {
					cancel()
					ctx, cancel = context.WithTimeout(t.Context(), time.Second)
				}
				defer cancel()
				application := completedImportService{interrupt: func(got context.Context) {
					if deadline {
						<-got.Done()
					} else {
						cancel()
					}
				}}
				response := httptest.NewRecorder()
				request := httptest.NewRequest(http.MethodPost, "/api/transactions/bulk", strings.NewReader(`[{}]`)).WithContext(ctx)
				// Проверяем сам обработчик: timeout-middleware не подменяет его ответ.
				NewHandler(application).importTransactions(response, request)
				assertTimeoutResponse(t, response, message)
			})
		})
	}
}
