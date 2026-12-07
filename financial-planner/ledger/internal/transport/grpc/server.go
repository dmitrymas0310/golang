// Package grpcserver адаптирует бизнес-сервис Ledger к protobuf/gRPC.
package grpcserver

import (
	"context"
	"errors"
	"log"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"ledger/internal/domain"
	"ledger/internal/service"
	ledgerv1 "ledger/ledger/v1"
)

type Application interface {
	service.Service
	service.ReportService
}

type Server struct {
	ledgerv1.UnimplementedLedgerServiceServer
	application Application
}

var _ ledgerv1.LedgerServiceServer = (*Server)(nil)

func NewServer(application Application) *Server {
	return &Server{application: application}
}

func (s *Server) AddTransaction(ctx context.Context, request *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	if request == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	created, err := s.application.AddTransaction(ctx, domain.Transaction{
		Amount: request.GetAmount(), Category: request.GetCategory(),
		Description: request.GetDescription(), Date: request.GetDate(),
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return transactionMessage(created), nil
}

func (s *Server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	transactions, err := s.application.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ListTransactionsResponse{Transactions: make([]*ledgerv1.Transaction, 0, len(transactions))}
	for _, transaction := range transactions {
		response.Transactions = append(response.Transactions, transactionMessage(transaction))
	}
	return response, nil
}

func (s *Server) SetBudget(ctx context.Context, request *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
	if request == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	budget := domain.Budget{Category: request.GetCategory(), Limit: request.GetLimit()}
	if err := s.application.SetBudget(ctx, budget); err != nil {
		return nil, rpcError(err)
	}
	return budgetMessage(budget), nil
}

func (s *Server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListBudgetsResponse, error) {
	budgets, err := s.application.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ListBudgetsResponse{Budgets: make([]*ledgerv1.Budget, 0, len(budgets))}
	for _, budget := range budgets {
		response.Budgets = append(response.Budgets, budgetMessage(budget))
	}
	return response, nil
}

func (s *Server) GetReportSummary(ctx context.Context, request *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
	if request == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	summary, err := s.application.GetReportSummary(ctx, request.GetFrom(), request.GetTo())
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ReportSummaryResponse{Totals: make(map[string]float64, len(summary))}
	for _, category := range summary {
		response.Totals[category.Category] = category.Total
	}
	return response, nil
}

func transactionMessage(transaction domain.Transaction) *ledgerv1.Transaction {
	return &ledgerv1.Transaction{
		Id: int64(transaction.ID), Amount: transaction.Amount, Category: transaction.Category,
		Description: transaction.Description, Date: transaction.Date,
	}
}

func (s *Server) ImportTransactions(ctx context.Context, request *ledgerv1.BulkImportRequest) (*ledgerv1.BulkImportResponse, error) {
	if request == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	workers := int(request.GetWorkers())
	if workers == 0 {
		workers = service.DefaultImportWorkers
	}
	transactions := make([]domain.Transaction, len(request.GetTransactions()))
	for index, transaction := range request.GetTransactions() {
		transactions[index] = domain.Transaction{Amount: transaction.GetAmount(), Category: transaction.GetCategory(), Description: transaction.GetDescription(), Date: transaction.GetDate()}
	}
	result, err := s.application.ImportTransactions(ctx, transactions, workers)
	if err != nil {
		log.Printf("Ledger import interrupted: accepted=%d rejected=%d: %v", result.Accepted, result.Rejected, err)
		return nil, rpcError(err)
	}
	response := &ledgerv1.BulkImportResponse{Accepted: int64(result.Accepted), Rejected: int64(result.Rejected), Errors: make([]*ledgerv1.BulkImportError, 0, len(result.Errors))}
	for _, failure := range result.Errors {
		response.Errors = append(response.Errors, &ledgerv1.BulkImportError{Index: int64(failure.Index), Error: status.Convert(rpcError(failure.Err)).Message()})
	}
	return response, nil
}

func budgetMessage(budget domain.Budget) *ledgerv1.Budget {
	return &ledgerv1.Budget{Category: budget.Category, Limit: budget.Limit, Period: budget.Period}
}

func rpcError(err error) error {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	case errors.Is(err, service.ErrValidation), errors.Is(err, domain.ErrInvalidReportRange):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, "budget exceeded")
	default:
		log.Printf("Ledger gRPC operation failed: %v", err)
		return status.Error(codes.Internal, "internal server error")
	}
}
