package grpcserver

import (
	"context"

	"google.golang.org/grpc/codes"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	ledgerv1 "ledger/ledger/v1"
)

type HealthServer struct {
	healthv1.UnimplementedHealthServer
	application Application
}

func NewHealthServer(application Application) *HealthServer {
	return &HealthServer{application: application}
}

// Readiness проверяет также доступ к таблицам: одного открытия TCP недостаточно.
func (s *HealthServer) Check(ctx context.Context, request *healthv1.HealthCheckRequest) (*healthv1.HealthCheckResponse, error) {
	if name := request.GetService(); name != "" && name != ledgerv1.LedgerService_ServiceDesc.ServiceName {
		return nil, status.Error(codes.NotFound, "unknown service")
	}
	state := healthv1.HealthCheckResponse_SERVING
	if _, err := s.application.ListBudgets(ctx); err != nil {
		state = healthv1.HealthCheckResponse_NOT_SERVING
	}
	return &healthv1.HealthCheckResponse{Status: state}, nil
}
