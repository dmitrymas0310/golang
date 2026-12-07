package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"google.golang.org/grpc"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"

	"ledger"
	"ledger/internal/security"
	grpcserver "ledger/internal/transport/grpc"
	ledgerv1 "ledger/ledger/v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatalf("Ledger server failed: %v", err)
	}
}

func run(ctx context.Context) error {
	address, err := grpcAddress()
	if err != nil {
		return err
	}
	startupTimeout, err := durationEnv("STARTUP_TIMEOUT", 5*time.Second)
	if err != nil {
		return err
	}
	shutdownTimeout, err := durationEnv("SHUTDOWN_TIMEOUT", 5*time.Second)
	if err != nil {
		return err
	}
	verifier, err := security.New(os.Getenv("JWT_SECRET"))
	if err != nil {
		return err
	}
	startupCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	application, closeFn, err := ledger.Open(startupCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("initialize Ledger: %w", err)
	}
	defer closeFn()
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return fmt.Errorf("listen Ledger gRPC: %w", err)
	}
	defer listener.Close()
	server := grpc.NewServer(grpc.UnaryInterceptor(verifier.Unary))
	defer server.Stop()
	ledgerv1.RegisterLedgerServiceServer(server, grpcserver.NewServer(application))
	healthv1.RegisterHealthServer(server, grpcserver.NewHealthServer(application))
	log.Printf("Ledger gRPC server listening on %s", listener.Addr())
	if err := serve(ctx, server, listener, shutdownTimeout); err != nil {
		return fmt.Errorf("serve Ledger gRPC: %w", err)
	}
	log.Print("Ledger gRPC server stopped")
	return nil
}

func durationEnv(name string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return duration, nil
}

func grpcAddress() (string, error) {
	value := os.Getenv("GRPC_PORT")
	if value == "" {
		value = "50051"
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("GRPC_PORT must be an integer between 1 and 65535")
	}
	return net.JoinHostPort("0.0.0.0", strconv.Itoa(port)), nil
}

func serve(ctx context.Context, server *grpc.Server, listener net.Listener, shutdownTimeout time.Duration) error {
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		stopped := make(chan struct{})
		go func() {
			server.GracefulStop()
			close(stopped)
		}()
		timer := time.NewTimer(shutdownTimeout)
		defer timer.Stop()
		select {
		case <-stopped:
		case <-timer.C:
			server.Stop()
			<-stopped
		}
		err := <-result
		if errors.Is(err, grpc.ErrServerStopped) {
			return nil
		}
		return err
	}
}
