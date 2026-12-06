package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"gateway/internal/api"
	"ledger"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	application, closeFn, err := ledger.Open(ctx)
	cancel()
	if err != nil {
		return fmt.Errorf("Gateway Ledger initialization failed: %w", err)
	}
	defer closeFn()
	log.Println("Gateway Ledger service initialized")

	mux := http.NewServeMux()
	api.NewHandler(application).RegisterRoutes(mux)

	addr := ":8080"

	log.Printf("Gateway server started on http://localhost%s", addr)

	handler := api.LoggingMiddleware(api.JSONMiddleware(mux))
	if err := http.ListenAndServe(addr, handler); err != nil {
		return fmt.Errorf("Gateway HTTP server failed: %w", err)
	}
	return nil
}
