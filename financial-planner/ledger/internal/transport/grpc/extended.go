package grpcserver

import (
	"context"
	"errors"

	"ledger/internal/service"
	pb "ledger/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func (s *Server) ExportCSV(ctx context.Context, _ *emptypb.Empty) (*pb.CSVExportResponse, error) {
	rows, err := s.application.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	data, err := service.ExportCSV(ctx, rows)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.CSVExportResponse{Data: data}, nil
}
func (s *Server) ImportCSV(ctx context.Context, r *pb.CSVImportRequest) (*pb.BulkImportResponse, error) {
	result, err := service.ImportCSV(ctx, s.application, r.GetCsv(), int(r.GetWorkers()))
	if err != nil {
		if errors.Is(err, service.ErrCSV) {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, rpcError(err)
	}
	response := &pb.BulkImportResponse{Accepted: int64(result.Accepted), Rejected: int64(result.Rejected)}
	for _, failure := range result.Errors {
		response.Errors = append(response.Errors, &pb.BulkImportError{Index: int64(failure.Index), Error: status.Convert(rpcError(failure.Err)).Message()})
	}
	return response, nil
}

func (s *Server) GetReportDetails(ctx context.Context, r *pb.ReportSummaryRequest) (*pb.ReportDetailsResponse, error) {
	summary, err := s.application.GetReportSummary(ctx, r.GetFrom(), r.GetTo())
	if err != nil {
		return nil, rpcError(err)
	}
	budgets, err := s.application.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	details := service.Details(summary, budgets)
	response := &pb.ReportDetailsResponse{Total: details.Total}
	for _, row := range details.Categories {
		response.Categories = append(response.Categories, &pb.CategoryBudget{Category: row.Category, Total: row.Total, Limit: row.Limit, UsedPercent: row.UsedPercent})
	}
	return response, nil
}
