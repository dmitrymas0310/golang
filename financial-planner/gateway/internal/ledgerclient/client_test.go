package ledgerclient

import (
	"context"
	pb "gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"net"
	"testing"
	"time"
)

func TestConnectionAndReadiness(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	h := health.NewServer()
	h.SetServingStatus(pb.LedgerService_ServiceDesc.ServiceName, healthv1.HealthCheckResponse_SERVING)
	healthv1.RegisterHealthServer(server, h)
	go server.Serve(listener)
	defer server.Stop()
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	client, err := Open(ctx, listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	h.SetServingStatus(pb.LedgerService_ServiceDesc.ServiceName, healthv1.HealthCheckResponse_NOT_SERVING)
	if err := client.Ready(ctx); err == nil {
		t.Fatal("unready Ledger accepted")
	}
}
func TestUnavailableLedger(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	client, err := Open(ctx, "127.0.0.1:1")
	if err == nil || client != nil {
		t.Fatalf("client=%v err=%v", client, err)
	}
}
