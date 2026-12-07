package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateway/internal/api"
	"gateway/internal/authclient"
	"gateway/internal/config"
	"gateway/internal/ledgerclient"
	"gateway/internal/security"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	verifier, err := security.New(cfg.JWTSecret)
	if err != nil {
		return err
	}
	startupCtx, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	client, err := ledgerclient.Open(startupCtx, cfg.LedgerAddr)
	cancel()
	if err != nil {
		return fmt.Errorf("Gateway Ledger initialization failed: %w", err)
	}
	defer client.Close()
	log.Printf("Gateway connected to Ledger gRPC: LEDGER_ADDR=%s", cfg.LedgerAddr)

	authCtx, authCancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	auth, err := authclient.Open(authCtx, cfg.AuthAddr)
	authCancel()
	if err != nil {
		return fmt.Errorf("Gateway Auth initialization failed: %w", err)
	}
	defer auth.Close()
	mux := http.NewServeMux()
	ready := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, cfg.ReadinessTimeout)
		defer cancel()
		if err := client.Ready(ctx); err != nil {
			return err
		}
		return auth.Ready(ctx)
	}
	api.NewHandler(client, api.WithRequestTimeout(cfg.RequestTimeout), api.WithReadiness(ready), api.WithAuth(auth, verifier)).RegisterRoutes(mux)
	listener, err := net.Listen("tcp", net.JoinHostPort("", cfg.HTTPPort))
	if err != nil {
		return fmt.Errorf("listen Gateway HTTP: %w", err)
	}
	defer listener.Close()
	server := &http.Server{Handler: api.LoggingMiddleware(api.JSONMiddleware(mux)), ReadHeaderTimeout: cfg.ReadHeaderTimeout, IdleTimeout: cfg.IdleTimeout}
	defer server.Close()
	log.Printf("Gateway server started on %s", listener.Addr())
	return serveHTTP(ctx, server, listener, cfg.ShutdownTimeout)
}

func serveHTTP(ctx context.Context, server *http.Server, listener net.Listener, timeout time.Duration) error {
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("Gateway forced shutdown: %v", err)
			server.Close()
		}
		err := <-result
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
