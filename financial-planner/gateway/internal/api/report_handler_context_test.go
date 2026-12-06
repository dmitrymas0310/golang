package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"ledger"
)

type cancelingReportService struct {
	ledger.Service
	cancel context.CancelFunc
}

func (s cancelingReportService) GetReportSummary(context.Context, string, string) ([]ledger.ReportSummary, error) {
	s.cancel()
	// Результат, полученный после отмены, не должен попадать в ответ.
	return []ledger.ReportSummary{{Category: "Food", Total: 10}}, nil
}

func TestReportHandlerDiscardsResultAfterCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := NewHandler(cancelingReportService{cancel: cancel})
	request := httptest.NewRequest(http.MethodGet, "/api/reports/summary?from=2026-11-01&to=2026-11-30", nil).WithContext(ctx)
	response := httptest.NewRecorder()
	// Проверяем сам обработчик, без подмены ответа timeout-middleware.
	handler.reportSummary(response, request)
	assertTimeoutResponse(t, response, "request canceled")
}
