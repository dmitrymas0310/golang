package grpcserver_test

import (
	"context"
	"errors"
	"google.golang.org/grpc/codes"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"ledger/internal/domain"
	"ledger/internal/service"
	grpcserver "ledger/internal/transport/grpc"
	pb "ledger/ledger/v1"
	"testing"
)

type bulkApplication struct {
	grpcserver.Application
	importFn func(context.Context, []domain.Transaction, int) (domain.BulkImportResult, error)
}

func (a bulkApplication) ImportTransactions(ctx context.Context, transactions []domain.Transaction, workers int) (domain.BulkImportResult, error) {
	return a.importFn(ctx, transactions, workers)
}
func TestRPCBulkDelegatesToExistingPool(t *testing.T) {
	t.Parallel()
	client := newClient(t, bulkApplication{importFn: func(ctx context.Context, txs []domain.Transaction, workers int) (domain.BulkImportResult, error) {
		if workers != service.DefaultImportWorkers || len(txs) != 3 || txs[0].Amount != 10 || txs[0].Category != "Food" || txs[0].Date != "2026-11-02" {
			t.Errorf("input=%v workers=%d", txs, workers)
		}
		return domain.BulkImportResult{Accepted: 1, Rejected: 2, Errors: []domain.BulkImportError{{Index: 1, Err: &service.ValidationError{Cause: errors.New("invalid amount")}}, {Index: 2, Err: domain.ErrBudgetExceeded}}}, nil
	}})
	result, err := client.ImportTransactions(t.Context(), &pb.BulkImportRequest{Transactions: []*pb.CreateTransactionRequest{{Amount: 10, Category: "Food", Date: "2026-11-02"}, {}, {}}})
	want := &pb.BulkImportResponse{Accepted: 1, Rejected: 2, Errors: []*pb.BulkImportError{{Index: 1, Error: "invalid amount"}, {Index: 2, Error: "budget exceeded"}}}
	if err != nil || !proto.Equal(result, want) {
		t.Fatalf("result=%v err=%v", result, err)
	}
}
func TestRPCBulkCancellationIsStatus(t *testing.T) {
	t.Parallel()
	client := newClient(t, bulkApplication{importFn: func(context.Context, []domain.Transaction, int) (domain.BulkImportResult, error) {
		return domain.BulkImportResult{Accepted: 1}, context.DeadlineExceeded
	}})
	if _, err := client.ImportTransactions(t.Context(), &pb.BulkImportRequest{}); status.Code(err) != codes.DeadlineExceeded {
		t.Fatal(err)
	}
}
func TestReadinessChecksApplication(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		s := grpcserver.NewHealthServer(applicationStub{budgets: func(ctx context.Context) ([]domain.Budget, error) {
			if unavailable {
				return nil, errors.New("private SQL")
			}
			return nil, nil
		}})
		response, err := s.Check(t.Context(), &healthv1.HealthCheckRequest{Service: pb.LedgerService_ServiceDesc.ServiceName})
		want := healthv1.HealthCheckResponse_SERVING
		if unavailable {
			want = healthv1.HealthCheckResponse_NOT_SERVING
		}
		if err != nil || response.Status != want {
			t.Fatalf("health=%v err=%v", response, err)
		}
		if _, err := s.Check(t.Context(), &healthv1.HealthCheckRequest{Service: "unknown"}); status.Code(err) != codes.NotFound {
			t.Fatal(err)
		}
	}
}
