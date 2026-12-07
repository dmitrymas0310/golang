package grpcserver_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"ledger/internal/domain"
	"ledger/internal/service"
	grpcserver "ledger/internal/transport/grpc"
	ledgerv1 "ledger/ledger/v1"
	"ledger/testutil"
)

type applicationStub struct {
	grpcserver.Application
	add     func(context.Context, domain.Transaction) (domain.Transaction, error)
	list    func(context.Context) ([]domain.Transaction, error)
	set     func(context.Context, domain.Budget) error
	budgets func(context.Context) ([]domain.Budget, error)
	report  func(context.Context, string, string) ([]domain.ReportSummary, error)
}

func (s applicationStub) AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	return s.add(ctx, tx)
}
func (s applicationStub) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	return s.list(ctx)
}
func (s applicationStub) SetBudget(ctx context.Context, budget domain.Budget) error {
	return s.set(ctx, budget)
}
func (s applicationStub) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	return s.budgets(ctx)
}
func (s applicationStub) Check(ctx context.Context) error {
	_, err := s.ListBudgets(ctx)
	return err
}
func (s applicationStub) GetReportSummary(ctx context.Context, from, to string) ([]domain.ReportSummary, error) {
	return s.report(ctx, from, to)
}

func newClient(t *testing.T, application grpcserver.Application) ledgerv1.LedgerServiceClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	ledgerv1.RegisterLedgerServiceServer(server, grpcserver.NewServer(application))
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	connection, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		server.Stop()
		listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		connection.Close()
		server.Stop()
		listener.Close()
		if err := <-done; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("gRPC Serve: %v", err)
		}
	})
	return ledgerv1.NewLedgerServiceClient(connection)
}

func TestRPCProxiesServiceAndConvertsMessages(t *testing.T) {
	t.Parallel()
	transaction := domain.Transaction{Amount: 12.5, Category: "еда", Description: "ланч", Date: "2026-11-02"}
	budget := domain.Budget{Category: "еда", Limit: 100.25}
	checkContext := func(ctx context.Context) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("RPC lost the caller's deadline")
		}
	}
	application := applicationStub{
		add: func(ctx context.Context, got domain.Transaction) (domain.Transaction, error) {
			checkContext(ctx)
			if got != transaction {
				t.Errorf("transaction = %+v, want %+v", got, transaction)
			}
			got.ID = 42
			return got, nil
		},
		list: func(ctx context.Context) ([]domain.Transaction, error) {
			checkContext(ctx)
			got := transaction
			got.ID = 42
			return []domain.Transaction{got}, nil
		},
		set: func(ctx context.Context, got domain.Budget) error {
			checkContext(ctx)
			if got != budget {
				t.Errorf("budget = %+v, want %+v", got, budget)
			}
			return nil
		},
		budgets: func(ctx context.Context) ([]domain.Budget, error) {
			checkContext(ctx)
			got := budget
			got.Period = "month"
			return []domain.Budget{got}, nil
		},
		report: func(ctx context.Context, from, to string) ([]domain.ReportSummary, error) {
			checkContext(ctx)
			if from != "2026-11-01" || to != "2026-11-30" {
				t.Errorf("report range = %q..%q", from, to)
			}
			return []domain.ReportSummary{{Category: "еда", Total: 12.5}, {Category: "транспорт", Total: 3}}, nil
		},
	}
	client := newClient(t, application)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	created, err := client.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 12.5, Category: "еда", Description: "ланч", Date: "2026-11-02"})
	wantTransaction := &ledgerv1.Transaction{Id: 42, Amount: 12.5, Category: "еда", Description: "ланч", Date: "2026-11-02"}
	if err != nil || !proto.Equal(created, wantTransaction) {
		t.Fatalf("created = %v, error = %v", created, err)
	}
	transactions, err := client.ListTransactions(ctx, &emptypb.Empty{})
	if err != nil || !proto.Equal(transactions, &ledgerv1.ListTransactionsResponse{Transactions: []*ledgerv1.Transaction{wantTransaction}}) {
		t.Fatalf("transactions = %v, error = %v", transactions, err)
	}
	set, err := client.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "еда", Limit: 100.25})
	if err != nil || !proto.Equal(set, &ledgerv1.Budget{Category: "еда", Limit: 100.25}) {
		t.Fatalf("set budget = %v, error = %v", set, err)
	}
	budgets, err := client.ListBudgets(ctx, &emptypb.Empty{})
	if err != nil || !proto.Equal(budgets, &ledgerv1.ListBudgetsResponse{Budgets: []*ledgerv1.Budget{{Category: "еда", Limit: 100.25, Period: "month"}}}) {
		t.Fatalf("budgets = %v, error = %v", budgets, err)
	}
	summary, err := client.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "2026-11-01", To: "2026-11-30"})
	if err != nil || !proto.Equal(summary, &ledgerv1.ReportSummaryResponse{Totals: map[string]float64{"еда": 12.5, "транспорт": 3}}) {
		t.Fatalf("summary = %v, error = %v", summary, err)
	}
}

func rpcCalls() map[string]func(context.Context, ledgerv1.LedgerServiceClient) error {
	return map[string]func(context.Context, ledgerv1.LedgerServiceClient) error{
		"add": func(ctx context.Context, client ledgerv1.LedgerServiceClient) error {
			_, err := client.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 1, Category: "Food", Date: "2026-11-02"})
			return err
		},
		"list transactions": func(ctx context.Context, client ledgerv1.LedgerServiceClient) error {
			_, err := client.ListTransactions(ctx, &emptypb.Empty{})
			return err
		},
		"set budget": func(ctx context.Context, client ledgerv1.LedgerServiceClient) error {
			_, err := client.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "Food", Limit: 100})
			return err
		},
		"list budgets": func(ctx context.Context, client ledgerv1.LedgerServiceClient) error {
			_, err := client.ListBudgets(ctx, &emptypb.Empty{})
			return err
		},
		"report": func(ctx context.Context, client ledgerv1.LedgerServiceClient) error {
			_, err := client.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "2026-11-01", To: "2026-11-30"})
			return err
		},
	}
}

func TestRPCErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, message string
		err           error
		code          codes.Code
	}{
		{"validation", "invalid transaction", &service.ValidationError{Cause: errors.New("invalid transaction")}, codes.InvalidArgument},
		{"report range", "invalid report date range: reversed", fmt.Errorf("%w: reversed", domain.ErrInvalidReportRange), codes.InvalidArgument},
		{"budget exceeded", "budget exceeded", fmt.Errorf("transaction: %w", domain.ErrBudgetExceeded), codes.FailedPrecondition},
		{"internal", "internal server error", errors.New("private SQL connection details"), codes.Internal},
		{"cancel", "operation: context canceled", fmt.Errorf("operation: %w", context.Canceled), codes.Canceled},
		{"deadline", "operation: context deadline exceeded", fmt.Errorf("operation: %w", context.DeadlineExceeded), codes.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := newClient(t, applicationStub{
				add: func(context.Context, domain.Transaction) (domain.Transaction, error) {
					return domain.Transaction{}, tt.err
				},
				list:    func(context.Context) ([]domain.Transaction, error) { return nil, tt.err },
				set:     func(context.Context, domain.Budget) error { return tt.err },
				budgets: func(context.Context) ([]domain.Budget, error) { return nil, tt.err },
				report:  func(context.Context, string, string) ([]domain.ReportSummary, error) { return nil, tt.err },
			})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			for name, call := range rpcCalls() {
				if err := call(ctx, client); status.Code(err) != tt.code || status.Convert(err).Message() != tt.message {
					t.Errorf("%s: error = %v, want %s: %s", name, err, tt.code, tt.message)
				}
			}
		})
	}
}

func TestRPCContextCancellationReachesService(t *testing.T) {
	t.Parallel()
	started, finished := make(chan struct{}), make(chan struct{})
	client := newClient(t, applicationStub{add: func(ctx context.Context, _ domain.Transaction) (domain.Transaction, error) {
		close(started)
		<-ctx.Done()
		close(finished)
		return domain.Transaction{}, ctx.Err()
	}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := client.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 1})
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("RPC did not reach service")
	}
	cancel()
	select {
	case err := <-result:
		if status.Code(err) != codes.Canceled {
			t.Fatalf("error = %v, want Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RPC did not stop")
	}
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("service did not receive cancellation")
	}
}

func TestNilRequests(t *testing.T) {
	t.Parallel()
	server := grpcserver.NewServer(nil)
	_, addErr := server.AddTransaction(t.Context(), nil)
	_, budgetErr := server.SetBudget(t.Context(), nil)
	_, reportErr := server.GetReportSummary(t.Context(), nil)
	for _, err := range []error{addErr, budgetErr, reportErr} {
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("nil request error = %v", err)
		}
	}
}

func TestRPCDatabaseErrorsAreInternal(t *testing.T) {
	client := newClient(t, testutil.UnavailableService(t))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for name, call := range rpcCalls() {
		if err := call(ctx, client); status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal server error" {
			t.Errorf("%s: database error exposed or incorrectly mapped: %v", name, err)
		}
	}
}

func TestRPCPostgreSQL(t *testing.T) {
	client := newClient(t, testutil.Service(t))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if budgets, err := client.ListBudgets(ctx, &emptypb.Empty{}); err != nil || len(budgets.GetBudgets()) != 0 {
		t.Fatalf("initial budgets = %v, error = %v", budgets, err)
	}
	if transactions, err := client.ListTransactions(ctx, &emptypb.Empty{}); err != nil || len(transactions.GetTransactions()) != 0 {
		t.Fatalf("initial transactions = %v, error = %v", transactions, err)
	}
	if _, err := client.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "Food", Limit: 100}); err != nil {
		t.Fatal(err)
	}
	created, err := client.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 60, Category: "Food", Description: "Lunch", Date: "2026-11-02"})
	if err != nil || created.GetId() != 1 || created.GetAmount() != 60 || created.GetDescription() != "Lunch" || created.GetDate() != "2026-11-02" {
		t.Fatalf("created = %v, error = %v", created, err)
	}
	if _, err := client.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 50, Category: "Food", Date: "2026-11-02"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("budget violation = %v", err)
	}
	if _, err := client.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 0}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("validation = %v", err)
	}
	if _, err := client.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 5.25, Category: "Transport", Date: "2026-11-03"}); err != nil {
		t.Fatal(err)
	}
	transactions, err := client.ListTransactions(ctx, &emptypb.Empty{})
	if err != nil || len(transactions.GetTransactions()) != 2 {
		t.Fatalf("transactions = %v, error = %v", transactions, err)
	}
	if _, err := client.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "Food", Limit: 80}); err != nil {
		t.Fatal(err)
	}
	budgets, err := client.ListBudgets(ctx, &emptypb.Empty{})
	if err != nil || len(budgets.GetBudgets()) != 1 || budgets.Budgets[0].Limit != 80 {
		t.Fatalf("budgets = %v, error = %v", budgets, err)
	}
	summary, err := client.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "2026-11-01", To: "2026-11-30"})
	if err != nil || !proto.Equal(summary, &ledgerv1.ReportSummaryResponse{Totals: map[string]float64{"Food": 60, "Transport": 5.25}}) {
		t.Fatalf("summary = %v, error = %v", summary, err)
	}
	if _, err := client.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "bad", To: "2026-11-30"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("report validation = %v", err)
	}
	empty, err := client.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "2020-01-01", To: "2020-01-31"})
	if err != nil || len(empty.GetTotals()) != 0 {
		t.Fatalf("empty report = %v, error = %v", empty, err)
	}
}
