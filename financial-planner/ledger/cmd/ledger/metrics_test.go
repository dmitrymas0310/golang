package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ledger/internal/service"
)

func TestMetricsEndpoint(t *testing.T) {
	t.Parallel()
	stats := service.CacheStats{Hits: 7, Misses: 3, ReadErrors: 1, WriteErrors: 2, InvalidationErrors: 4, RejectedFills: 5}
	handler := metricsHandler(func() service.CacheStats { return stats })
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/plain; version=0.0.4; charset=utf-8" {
		t.Fatal(response)
	}
	for _, line := range []string{
		`ledger_budget_cache_requests_total{result="hit"} 7`,
		`ledger_budget_cache_requests_total{result="miss"} 3`,
		`ledger_budget_cache_errors_total{operation="read"} 1`,
		`ledger_budget_cache_errors_total{operation="write"} 2`,
		`ledger_budget_cache_errors_total{operation="invalidate"} 4`,
		`ledger_budget_cache_rejected_fills_total 5`,
	} {
		if !strings.Contains(response.Body.String(), line+"\n") {
			t.Errorf("missing metric %s", line)
		}
	}
	// The next scrape must collect fresh values rather than a startup snapshot.
	stats.Hits = 8
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(response.Body.String(), `result="hit"} 8`) {
		t.Fatal(response.Body.String())
	}
}

func TestMetricsPort(t *testing.T) {
	for _, port := range []string{"", "9091", "0", "65536", "bad"} {
		t.Run(port, func(t *testing.T) {
			t.Setenv("METRICS_PORT", port)
			address, err := portAddress("METRICS_PORT", "9090")
			if port == "" && (err != nil || address != "0.0.0.0:9090") {
				t.Fatal(address, err)
			}
			if port == "9091" && (err != nil || address != "0.0.0.0:9091") {
				t.Fatal(address, err)
			}
			if port != "" && port != "9091" && err == nil {
				t.Fatal("invalid port accepted")
			}
		})
	}
}

func TestMetricsServerStopsWithContext(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serveMetrics(ctx, listener, func() service.CacheStats { return service.CacheStats{} }, time.Second)
	}()
	client := &http.Client{Timeout: time.Second}
	response, err := client.Get("http://" + listener.Addr().String() + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatal(response.Status)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("metrics server did not stop")
	}
}
