package grpcserver_test

import (
	"context"
	"strings"
	"testing"

	"ledger/internal/domain"
	"ledger/internal/service"
	pb "ledger/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestCSVRemapsOriginalRecordIndices(t *testing.T) {
	client := newClient(t, bulkApplication{importFn: func(ctx context.Context, txs []domain.Transaction, workers int) (domain.BulkImportResult, error) {
		if len(txs) != 2 || workers != 2 {
			t.Errorf("transactions=%v workers=%d", txs, workers)
		}
		return domain.BulkImportResult{Accepted: 1, Rejected: 1, Errors: []domain.BulkImportError{{Index: 1, Err: &service.ValidationError{Cause: domain.ErrBudgetExceeded}}}}, nil
	}})
	result, err := client.ImportCSV(t.Context(), &pb.CSVImportRequest{Csv: "amount,category,description,date\n1,Food,,2026-11-02\nbad,Food,,2026-11-02\n0,Food,,2026-11-02\n", Workers: 2})
	if err != nil || result.Accepted != 1 || result.Rejected != 2 || result.Errors[0].Index != 1 || result.Errors[1].Index != 2 {
		t.Fatalf("result=%v err=%v", result, err)
	}
	if _, err := client.ImportCSV(t.Context(), &pb.CSVImportRequest{Csv: "bad"}); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
}
func TestExportAndDetailsRPC(t *testing.T) {
	client := newClient(t, applicationStub{list: func(context.Context) ([]domain.Transaction, error) {
		return []domain.Transaction{{ID: 1, Amount: 25, Category: "Food", Description: "Lunch, tea", Date: "2026-11-02"}}, nil
	}, report: func(context.Context, string, string) ([]domain.ReportSummary, error) {
		return []domain.ReportSummary{{Category: "Food", Total: 25}}, nil
	}, budgets: func(context.Context) ([]domain.Budget, error) {
		return []domain.Budget{{Category: "Food", Limit: 100}}, nil
	}})
	data, err := client.ExportCSV(t.Context(), &emptypb.Empty{})
	if err != nil || !strings.Contains(string(data.GetData()), `"Lunch, tea"`) {
		t.Fatal(data, err)
	}
	report, err := client.GetReportDetails(t.Context(), &pb.ReportSummaryRequest{From: "2026-11-01", To: "2026-11-30"})
	if err != nil || report.Total != 25 || report.Categories[0].GetUsedPercent() != 25 {
		t.Fatal(report, err)
	}
}
