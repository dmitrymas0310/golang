package ledgerclient

import (
	"context"
	"errors"
	"fmt"

	ledgerv1 "gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
)

type Client struct {
	ledgerv1.LedgerServiceClient
	connection *grpc.ClientConn
}

func Open(ctx context.Context, address string) (*Client, error) {
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("create Ledger gRPC client: %w", err)
	}
	client := &Client{LedgerServiceClient: ledgerv1.NewLedgerServiceClient(connection), connection: connection}
	if err := client.Ready(ctx); err != nil {
		connection.Close()
		return nil, fmt.Errorf("connect Ledger gRPC at %s: %w", address, err)
	}
	return client, nil
}

func (c *Client) Ready(ctx context.Context) error {
	response, err := healthv1.NewHealthClient(c.connection).Check(ctx,
		&healthv1.HealthCheckRequest{Service: ledgerv1.LedgerService_ServiceDesc.ServiceName}, grpc.WaitForReady(true))
	if err != nil {
		return err
	}
	if response.GetStatus() != healthv1.HealthCheckResponse_SERVING {
		return errors.New("Ledger is not ready")
	}
	return nil
}

func (c *Client) Close() error { return c.connection.Close() }
