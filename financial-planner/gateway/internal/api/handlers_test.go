package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateway/internal/api"
	"gateway/internal/security"
	pb "gateway/ledger/v1"
	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

type rpcClient struct {
	pb.LedgerServiceClient
	err   error
	calls atomic.Int32
	check func(context.Context, proto.Message)
	bulk  *pb.BulkImportResponse
}

func (c *rpcClient) call(ctx context.Context, request proto.Message) error {
	c.calls.Add(1)
	if c.check != nil {
		c.check(ctx, request)
	}
	return c.err
}
func (c *rpcClient) SetBudget(ctx context.Context, r *pb.CreateBudgetRequest, _ ...grpc.CallOption) (*pb.Budget, error) {
	return &pb.Budget{Category: r.Category, Limit: r.Limit}, c.call(ctx, r)
}
func (c *rpcClient) AddTransaction(ctx context.Context, r *pb.CreateTransactionRequest, _ ...grpc.CallOption) (*pb.Transaction, error) {
	return &pb.Transaction{Id: 42, Amount: r.Amount, Category: r.Category, Description: r.Description, Date: r.Date}, c.call(ctx, r)
}
func (c *rpcClient) ListBudgets(ctx context.Context, r *emptypb.Empty, _ ...grpc.CallOption) (*pb.ListBudgetsResponse, error) {
	return &pb.ListBudgetsResponse{Budgets: []*pb.Budget{{Category: "Food", Limit: 100}}}, c.call(ctx, r)
}
func (c *rpcClient) ListTransactions(ctx context.Context, r *emptypb.Empty, _ ...grpc.CallOption) (*pb.ListTransactionsResponse, error) {
	return &pb.ListTransactionsResponse{Transactions: []*pb.Transaction{{Id: 42, Amount: 10, Category: "Food", Description: "Lunch", Date: "2026-11-02"}}}, c.call(ctx, r)
}
func (c *rpcClient) GetReportSummary(ctx context.Context, r *pb.ReportSummaryRequest, _ ...grpc.CallOption) (*pb.ReportSummaryResponse, error) {
	return &pb.ReportSummaryResponse{Totals: map[string]float64{"Food": 10}}, c.call(ctx, r)
}
func (c *rpcClient) ImportTransactions(ctx context.Context, r *pb.BulkImportRequest, _ ...grpc.CallOption) (*pb.BulkImportResponse, error) {
	return c.bulk, c.call(ctx, r)
}

func assertHTTPJSON(t *testing.T, handler http.Handler, method, path, body string, code int, want string) {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
	if response.Code != code || response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body.String())
	}
	assertJSON(t, jsonValue(t, response.Body.String()), want)
}
func handler(client pb.LedgerServiceClient, options ...api.Option) http.Handler {
	mux := http.NewServeMux()
	verifier, _ := security.New(testSecret)
	options = append([]api.Option{api.WithAuth(nil, verifier)}, options...)
	api.NewHandler(client, options...).RegisterRoutes(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			r.Header.Set("Authorization", "Bearer "+testToken())
		}
		api.JSONMiddleware(mux).ServeHTTP(w, r)
	})
}

type contextKey struct{}

func TestHTTPDTOsBecomeRPCRequests(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		method, path, body, want string
		code                     int
		request                  proto.Message
	}{
		{"POST", "/api/budgets", `{"category":"Food","limit":100,"period":"ignored"}`, `{"category":"Food","limit":100,"period":""}`, 201, &pb.CreateBudgetRequest{Category: "Food", Limit: 100}},
		{"GET", "/api/budgets", "", `[{"category":"Food","limit":100,"period":""}]`, 200, &emptypb.Empty{}},
		{"POST", "/api/transactions", `{"id":999,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}`, `{"id":42,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}`, 201, &pb.CreateTransactionRequest{Amount: 10, Category: "Food", Description: "Lunch", Date: "2026-11-02"}},
		{"GET", "/api/transactions", "", `[{"id":42,"amount":10,"category":"Food","description":"Lunch","date":"2026-11-02"}]`, 200, &emptypb.Empty{}},
		{"GET", "/api/reports/summary?from=2026-11-01&to=2026-11-30", "", `{"Food":10}`, 200, &pb.ReportSummaryRequest{From: "2026-11-01", To: "2026-11-30"}},
		{"POST", "/api/transactions/bulk?workers=3", `[{"amount":10,"category":"Food","date":"2026-11-02"}]`, `{"accepted":1,"rejected":0,"errors":[]}`, 200, &pb.BulkImportRequest{Workers: 3, Transactions: []*pb.CreateTransactionRequest{{Amount: 10, Category: "Food", Date: "2026-11-02"}}}},
	} {
		t.Run(tt.method+tt.path, func(t *testing.T) {
			t.Parallel()
			client := &rpcClient{bulk: &pb.BulkImportResponse{Accepted: 1}, check: func(ctx context.Context, r proto.Message) {
				if !proto.Equal(r, tt.request) {
					t.Errorf("RPC request = %v, want %v", r, tt.request)
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Error("missing deadline")
				}
				if ctx.Value(contextKey{}) != "value" {
					t.Error("lost request context")
				}
			}}
			response := httptest.NewRecorder()
			r := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body)).WithContext(context.WithValue(t.Context(), contextKey{}, "value"))
			handler(client).ServeHTTP(response, r)
			if response.Code != tt.code {
				t.Fatalf("status=%d: %s", response.Code, response.Body.String())
			}
			assertJSON(t, jsonValue(t, response.Body.String()), tt.want)
			if client.calls.Load() != 1 {
				t.Fatal("RPC was not called once")
			}
		})
	}
}

func TestRPCStatusMappingForEveryEndpoint(t *testing.T) {
	t.Parallel()
	for _, failure := range []struct {
		code          codes.Code
		http          int
		message, want string
	}{
		{codes.InvalidArgument, 400, "invalid transaction", `{"error":"invalid transaction"}`},
		{codes.FailedPrecondition, 409, "private budget details", `{"error":"budget exceeded"}`},
		{codes.Aborted, 409, "budget exceeded", `{"error":"budget exceeded"}`},
		{codes.DeadlineExceeded, 504, "private timeout", `{"error":"request timed out"}`},
		{codes.Canceled, 504, "private cancel", `{"error":"request canceled"}`},
		{codes.Internal, 500, "private SQL details", `{"error":"internal server error"}`},
		{codes.Unavailable, 500, "private address", `{"error":"internal server error"}`},
		{codes.Unknown, 500, "private unknown", `{"error":"internal server error"}`},
	} {
		t.Run(failure.code.String(), func(t *testing.T) {
			t.Parallel()
			for _, tt := range []struct{ method, path, body string }{
				{"POST", "/api/budgets", `{}`}, {"GET", "/api/budgets", ""}, {"POST", "/api/transactions", `{}`}, {"GET", "/api/transactions", ""}, {"GET", "/api/reports/summary?from=2026-11-01&to=2026-11-30", ""}, {"POST", "/api/transactions/bulk", `[]`},
			} {
				client := &rpcClient{err: status.Error(failure.code, failure.message)}
				assertHTTPJSON(t, handler(client), tt.method, tt.path, tt.body, failure.http, failure.want)
			}
		})
	}
}

func TestInvalidRequestsNeverCallRPC(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ method, path, body string }{
		{"POST", "/api/budgets", `{`}, {"POST", "/api/budgets", `{} {}`}, {"POST", "/api/transactions", `{"amount":"x"}`}, {"POST", "/api/transactions", `{} trailing`},
		{"POST", "/api/transactions/bulk", `{}`}, {"POST", "/api/transactions/bulk", `null`}, {"POST", "/api/transactions/bulk", `[null]`}, {"POST", "/api/transactions/bulk", `[] []`}, {"POST", "/api/transactions/bulk", `[1]`},
		{"POST", "/api/transactions/bulk?workers=0", `[]`}, {"POST", "/api/transactions/bulk?workers=33", `[]`}, {"POST", "/api/transactions/bulk?workers=-1", `[]`}, {"POST", "/api/transactions/bulk?workers=1.5", `[]`}, {"POST", "/api/transactions/bulk?workers=", `[]`}, {"POST", "/api/transactions/bulk?workers=1&workers=2", `[]`},
		{"GET", "/api/reports/summary", ""}, {"GET", "/api/reports/summary?from=2025-02-29&to=2025-03-01", ""}, {"GET", "/api/reports/summary?from=2026-11-30&to=2026-11-01", ""}, {"GET", "/api/reports/summary?from=2026-11-01T00:00:00Z&to=2026-11-30", ""},
	} {
		t.Run(tt.path+tt.body, func(t *testing.T) {
			t.Parallel()
			client := &rpcClient{}
			w := httptest.NewRecorder()
			handler(client).ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body)))
			if w.Code != 400 || client.calls.Load() != 0 {
				t.Fatalf("status=%d calls=%d body=%s", w.Code, client.calls.Load(), w.Body.String())
			}
		})
	}
}

func TestBulkSummaryContract(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		result *pb.BulkImportResponse
		want   string
	}{
		{nil, `{"accepted":0,"rejected":0,"errors":[]}`},
		{&pb.BulkImportResponse{Accepted: 2}, `{"accepted":2,"rejected":0,"errors":[]}`},
		{&pb.BulkImportResponse{Accepted: 1, Rejected: 2, Errors: []*pb.BulkImportError{{Index: 1, Error: "budget exceeded"}, {Index: 2, Error: "invalid date"}}}, `{"accepted":1,"rejected":2,"errors":[{"index":1,"error":"budget exceeded"},{"index":2,"error":"invalid date"}]}`},
		{&pb.BulkImportResponse{Rejected: 1, Errors: []*pb.BulkImportError{{Index: 0, Error: "invalid transaction"}}}, `{"accepted":0,"rejected":1,"errors":[{"index":0,"error":"invalid transaction"}]}`},
	} {
		client := &rpcClient{bulk: tt.result, check: func(_ context.Context, m proto.Message) {
			if m.(*pb.BulkImportRequest).Workers != 4 {
				t.Error("wrong default workers")
			}
		}}
		assertHTTPJSON(t, handler(client), "POST", "/api/transactions/bulk", `[]`, 200, tt.want)
	}
}

func TestReadinessAndLiveness(t *testing.T) {
	t.Parallel()
	client := &rpcClient{}
	assertHTTPJSON(t, handler(client), "GET", "/ping", "", 200, `{"message":"pong"}`)
	assertHTTPJSON(t, handler(client, api.WithReadiness(func(context.Context) error { return status.Error(codes.Unavailable, "down") })), "GET", "/ready", "", 503, `{"error":"service not ready"}`)
	assertHTTPJSON(t, handler(client, api.WithReadiness(func(context.Context) error { return nil })), "GET", "/ready", "", 200, `{"status":"ready"}`)
	if client.calls.Load() != 0 {
		t.Fatal("liveness must not call Ledger")
	}
}

func TestLateRPCResultIsNotSuccess(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := &rpcClient{check: func(context.Context, proto.Message) { cancel() }}
	w := httptest.NewRecorder()
	handler(client).ServeHTTP(w, httptest.NewRequest("GET", "/api/budgets", nil).WithContext(ctx))
	if w.Code != 504 {
		t.Fatalf("status=%d: %s", w.Code, w.Body.String())
	}
}

func TestRequestTimeoutOption(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	client := &rpcClient{check: func(ctx context.Context, _ proto.Message) { defer close(done); <-ctx.Done() }}
	assertHTTPJSON(t, handler(client, api.WithRequestTimeout(25*time.Millisecond)), "GET", "/api/transactions", "", 504, `{"error":"request timed out"}`)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RPC did not observe cancellation")
	}
}

const testSecret = "test-only-secret-at-least-thirty-two-bytes"

func testToken() string {
	token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "11111111111111111111111111111111", Issuer: "financial-planner-auth", Audience: jwt.ClaimStrings{"financial-planner"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}).SignedString([]byte(testSecret))
	return token
}
