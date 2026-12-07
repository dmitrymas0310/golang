package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	ledgerv1 "ledger/ledger/v1"
)

func TestGRPCAddress(t *testing.T) {
	for _, tt := range []struct{ port, address string }{
		{"", "0.0.0.0:50051"}, {"50061", "0.0.0.0:50061"},
		{"1", "0.0.0.0:1"}, {"65535", "0.0.0.0:65535"},
	} {
		t.Run(tt.port, func(t *testing.T) {
			t.Setenv("GRPC_PORT", tt.port)
			if got, err := grpcAddress(); err != nil || got != tt.address {
				t.Fatalf("address = %q, error = %v, want %q", got, err, tt.address)
			}
		})
	}
	for _, port := range []string{"0", "-1", "65536", "grpc", "host:50051"} {
		t.Run(port, func(t *testing.T) {
			t.Setenv("GRPC_PORT", port)
			if _, err := grpcAddress(); err == nil {
				t.Fatal("invalid GRPC_PORT was accepted")
			}
			if err := run(t.Context()); err == nil || !strings.Contains(err.Error(), "GRPC_PORT") {
				t.Fatalf("invalid port must fail before initializing the database: %v", err)
			}
		})
	}
}

func TestServeStopsWithCanceledContext(t *testing.T) {
	t.Parallel()
	listener := bufconn.Listen(1024 * 1024)
	defer listener.Close()
	server := grpc.NewServer()
	defer server.Stop()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := serve(ctx, server, listener, time.Second); err != nil {
		t.Fatal(err)
	}
}

type blockedReportServer struct {
	ledgerv1.UnimplementedLedgerServiceServer
	started, finished chan struct{}
}

func (s blockedReportServer) GetReportSummary(ctx context.Context, _ *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
	close(s.started)
	<-ctx.Done()
	close(s.finished)
	return nil, ctx.Err()
}

func TestServeForcesStopAfterGracePeriod(t *testing.T) {
	t.Parallel()
	listener := bufconn.Listen(1024 * 1024)
	defer listener.Close()
	server := grpc.NewServer()
	defer server.Stop()
	application := blockedReportServer{started: make(chan struct{}), finished: make(chan struct{})}
	ledgerv1.RegisterLedgerServiceServer(server, application)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, server, listener, 25*time.Millisecond) }()
	connection, err := grpc.NewClient("passthrough:///shutdown-test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	client := ledgerv1.NewLedgerServiceClient(connection)
	requestCtx, stopRequest := context.WithTimeout(t.Context(), 5*time.Second)
	defer stopRequest()
	requestDone := make(chan error, 1)
	go func() {
		_, err := client.GetReportSummary(requestCtx, &ledgerv1.ReportSummaryRequest{})
		requestDone <- err
	}()
	select {
	case <-application.started:
	case <-time.After(5 * time.Second):
		t.Fatal("RPC did not start")
	}
	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown ignored its grace period")
	}
	select {
	case <-application.finished:
	case <-time.After(2 * time.Second):
		t.Fatal("RPC context was not canceled during forced shutdown")
	}
	if err := <-requestDone; err == nil {
		t.Fatal("interrupted RPC unexpectedly succeeded")
	}
}
