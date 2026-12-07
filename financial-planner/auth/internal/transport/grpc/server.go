package grpcserver

import (
	"context"
	"errors"
	"log"

	pb "auth/auth/v1"
	"auth/internal/domain"
	"auth/internal/service"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	pb.UnimplementedAuthServiceServer
	Service *service.Service
}

func (s Server) Register(ctx context.Context, r *pb.Credentials) (*pb.TokenResponse, error) {
	token, ttl, err := s.Service.Register(ctx, r.GetEmail(), r.GetPassword())
	return response(token, ttl, err)
}
func (s Server) Login(ctx context.Context, r *pb.Credentials) (*pb.TokenResponse, error) {
	token, ttl, err := s.Service.Login(ctx, r.GetEmail(), r.GetPassword())
	return response(token, ttl, err)
}
func response(token string, ttl int64, err error) (*pb.TokenResponse, error) {
	if err == nil {
		return &pb.TokenResponse{AccessToken: token, TokenType: "Bearer", ExpiresIn: ttl}, nil
	}
	switch {
	case errors.Is(err, domain.ErrValidation):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrExists):
		return nil, status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, domain.ErrCredentials):
		return nil, status.Error(codes.Unauthenticated, err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(err).Err()
	default:
		log.Printf("Auth operation failed: %v", err)
		return nil, status.Error(codes.Internal, "internal server error")
	}
}
