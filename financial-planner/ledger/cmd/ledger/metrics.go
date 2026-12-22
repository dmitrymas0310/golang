package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"ledger/internal/service"
)

func metricsHandler(stats func() service.CacheStats) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		s := stats()
		fmt.Fprintf(w, `# HELP ledger_budget_cache_requests_total Budget list cache lookups; misses include fallback to PostgreSQL.
# TYPE ledger_budget_cache_requests_total counter
ledger_budget_cache_requests_total{result="hit"} %d
ledger_budget_cache_requests_total{result="miss"} %d
# HELP ledger_budget_cache_errors_total Budget list cache errors by operation.
# TYPE ledger_budget_cache_errors_total counter
ledger_budget_cache_errors_total{operation="read"} %d
ledger_budget_cache_errors_total{operation="write"} %d
ledger_budget_cache_errors_total{operation="invalidate"} %d
# HELP ledger_budget_cache_rejected_fills_total Budget fills rejected after a generation change or loss.
# TYPE ledger_budget_cache_rejected_fills_total counter
ledger_budget_cache_rejected_fills_total %d
`, s.Hits, s.Misses, s.ReadErrors, s.WriteErrors, s.InvalidationErrors, s.RejectedFills)
	})
	return mux
}

func serveMetrics(ctx context.Context, listener net.Listener, stats func() service.CacheStats, shutdownTimeout time.Duration) error {
	server := &http.Server{
		Handler: metricsHandler(stats), ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
	}
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			server.Close()
			return err
		}
		err := <-result
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
