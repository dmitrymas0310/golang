package authclient

import (
	"context"
	"errors"
	pb "gateway/auth/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

type Client struct {
	pb.AuthServiceClient
	conn *grpc.ClientConn
}

func Open(ctx context.Context, address string) (*Client, error) {
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	c := &Client{AuthServiceClient: pb.NewAuthServiceClient(conn), conn: conn}
	if err = c.Ready(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}
func (c *Client) Ready(ctx context.Context) error {
	r, err := healthpb.NewHealthClient(c.conn).Check(ctx, &healthpb.HealthCheckRequest{Service: pb.AuthService_ServiceDesc.ServiceName}, grpc.WaitForReady(true))
	if err != nil {
		return err
	}
	if r.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return errors.New("Auth is not ready")
	}
	return nil
}
func (c *Client) Close() error { return c.conn.Close() }
