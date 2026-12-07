package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	pb "auth/auth/v1"
	"auth/internal/repository/pg"
	"auth/internal/service"
	transport "auth/internal/transport/grpc"

	_ "github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
func duration(name, fallback string) (time.Duration, error) {
	v := os.Getenv(name)
	if v == "" {
		v = fallback
	}
	d, e := time.ParseDuration(v)
	if e != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return d, nil
}
func run(ctx context.Context) error {
	port := os.Getenv("AUTH_GRPC_PORT")
	if port == "" {
		port = "50052"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("invalid AUTH_GRPC_PORT")
	}
	startup, err := duration("STARTUP_TIMEOUT", "5s")
	if err != nil {
		return err
	}
	shutdown, err := duration("SHUTDOWN_TIMEOUT", "5s")
	if err != nil {
		return err
	}
	ttl, err := duration("JWT_TTL", "1h")
	if err != nil {
		return err
	}
	// Validate secrets before opening infrastructure resources.
	application, err := service.New(nil, os.Getenv("JWT_SECRET"), ttl)
	if err != nil {
		return err
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return errors.New("invalid Auth DATABASE_URL")
	}
	defer db.Close()
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	startupCtx, cancel := context.WithTimeout(ctx, startup)
	err = db.PingContext(startupCtx)
	cancel()
	if err != nil {
		return errors.New("cannot connect Auth PostgreSQL")
	}
	application, err = service.New(pg.Users{DB: db}, os.Getenv("JWT_SECRET"), ttl)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	defer listener.Close()
	server := grpc.NewServer()
	defer server.Stop()
	pb.RegisterAuthServiceServer(server, transport.Server{Service: application})
	healthpb.RegisterHealthServer(server, healthServer{db: db})
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	log.Printf("Auth gRPC server listening on :%s", port)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	stopped := make(chan struct{})
	go func() { server.GracefulStop(); close(stopped) }()
	timer := time.NewTimer(shutdown)
	defer timer.Stop()
	select {
	case <-stopped:
	case <-timer.C:
		server.Stop()
		<-stopped
	}
	err = <-done
	if errors.Is(err, grpc.ErrServerStopped) {
		return nil
	}
	return err
}

type healthServer struct {
	healthpb.UnimplementedHealthServer
	db *sql.DB
}

func (s healthServer) Check(ctx context.Context, _ *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	state := healthpb.HealthCheckResponse_SERVING
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM auth_users LIMIT 0`)
	if err != nil {
		state = healthpb.HealthCheckResponse_NOT_SERVING
	} else {
		rows.Close()
	}
	return &healthpb.HealthCheckResponse{Status: state}, nil
}
