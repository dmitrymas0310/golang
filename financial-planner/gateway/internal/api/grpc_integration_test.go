package api_test

import (
	"context"
	"gateway/internal/api"
	pb "gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"
	"net"
	"testing"
	"time"
)

type wireServer struct {
	pb.UnimplementedLedgerServiceServer
	client *rpcClient
	report func(context.Context) (*pb.ReportSummaryResponse, error)
}

func (s wireServer) SetBudget(ctx context.Context, r *pb.CreateBudgetRequest) (*pb.Budget, error) {
	return s.client.SetBudget(ctx, r)
}
func (s wireServer) AddTransaction(ctx context.Context, r *pb.CreateTransactionRequest) (*pb.Transaction, error) {
	return s.client.AddTransaction(ctx, r)
}
func (s wireServer) ListBudgets(ctx context.Context, r *emptypb.Empty) (*pb.ListBudgetsResponse, error) {
	return s.client.ListBudgets(ctx, r)
}
func (s wireServer) ListTransactions(ctx context.Context, r *emptypb.Empty) (*pb.ListTransactionsResponse, error) {
	return s.client.ListTransactions(ctx, r)
}
func (s wireServer) GetReportSummary(ctx context.Context, r *pb.ReportSummaryRequest) (*pb.ReportSummaryResponse, error) {
	if s.report != nil {
		return s.report(ctx)
	}
	return s.client.GetReportSummary(ctx, r)
}
func (s wireServer) ImportTransactions(ctx context.Context, r *pb.BulkImportRequest) (*pb.BulkImportResponse, error) {
	return s.client.ImportTransactions(ctx, r)
}
func wireClient(t *testing.T, server pb.LedgerServiceServer) pb.LedgerServiceClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	s := grpc.NewServer()
	pb.RegisterLedgerServiceServer(s, server)
	done := make(chan error, 1)
	go func() { done <- s.Serve(listener) }()
	conn, err := grpc.NewClient("passthrough:///ledger-test", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		s.Stop()
		listener.Close()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	return pb.NewLedgerServiceClient(conn)
}
func TestHTTPCallsAllLedgerRPCs(t *testing.T) {
	t.Parallel()
	backend := &rpcClient{bulk: &pb.BulkImportResponse{Accepted: 1, Rejected: 1, Errors: []*pb.BulkImportError{{Index: 1, Error: "invalid amount"}}}}
	h := handler(wireClient(t, wireServer{client: backend}))
	for _, tt := range []struct {
		method, path, body, want string
		code                     int
	}{
		{"POST", "/api/budgets", `{"category":"Food","limit":100}`, `{"category":"Food","limit":100,"period":""}`, 201},
		{"GET", "/api/budgets", "", `[{"category":"Food","limit":100,"period":""}]`, 200},
		{"POST", "/api/transactions", `{"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}`, `{"id":42,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}`, 201},
		{"GET", "/api/transactions", "", `[{"id":42,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}]`, 200},
		{"GET", "/api/reports/summary?from=2026-11-01&to=2026-11-30", "", `{"Food":10}`, 200},
		{"POST", "/api/transactions/bulk", `[{},{}]`, `{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"invalid amount"}]}`, 200},
	} {
		assertHTTPJSON(t, h, tt.method, tt.path, tt.body, tt.code, tt.want)
	}
	if backend.calls.Load() != 6 {
		t.Fatalf("RPC calls=%d", backend.calls.Load())
	}
}
func TestHTTPTimeoutCancelsRemoteRPC(t *testing.T) {
	t.Parallel()
	finished := make(chan struct{})
	client := wireClient(t, wireServer{report: func(ctx context.Context) (*pb.ReportSummaryResponse, error) {
		defer close(finished)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	assertHTTPJSON(t, handler(client, api.WithRequestTimeout(200*time.Millisecond)), "GET", "/api/reports/summary?from=2026-11-01&to=2026-11-30", "", 504, `{"error":"request timed out"}`)
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("Ledger did not receive cancellation")
	}
}
