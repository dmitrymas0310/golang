package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRunRejectsInvalidConfiguration(t *testing.T) {
	t.Setenv("LEDGER_ADDR", "invalid-address")
	if err := run(context.Background()); err == nil || !strings.Contains(err.Error(), "LEDGER_ADDR") {
		t.Fatalf("run: %v", err)
	}
}

func TestHTTPShutdownWaitsForActiveRequest(t *testing.T) {
	t.Parallel()
	entered, release, shuttingDown := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-release:
			io.WriteString(w, "finished")
		case <-r.Context().Done():
		}
	})}
	server.RegisterOnShutdown(func() { close(shuttingDown) })
	address, cancel, served := startHTTP(t, server, time.Second)
	response := make(chan string, 1)
	go func() {
		result, err := http.Get(address)
		if err != nil {
			response <- err.Error()
			return
		}
		defer result.Body.Close()
		body, _ := io.ReadAll(result.Body)
		response <- string(body)
	}()
	awaitSignal(t, entered)
	cancel()
	awaitSignal(t, shuttingDown)
	select {
	case err := <-served:
		t.Fatalf("shutdown returned before request completed: %v", err)
	default:
	}
	close(release)
	if body := <-response; body != "finished" {
		t.Fatalf("response: %s", body)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func TestHTTPShutdownCancelsRequestAfterDeadline(t *testing.T) {
	t.Parallel()
	entered, finished := make(chan struct{}), make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(finished)
	})}
	address, cancel, served := startHTTP(t, server, 25*time.Millisecond)
	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		if response, err := http.Get(address); err == nil {
			response.Body.Close()
		}
	}()
	awaitSignal(t, entered)
	cancel()
	awaitSignal(t, finished)
	awaitSignal(t, requestDone)
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func startHTTP(t *testing.T, server *http.Server, timeout time.Duration) (string, context.CancelFunc, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() { cancel(); server.Close(); listener.Close() })
	served := make(chan error, 1)
	go func() { served <- serveHTTP(ctx, server, listener, timeout) }()
	return "http://" + listener.Addr().String(), cancel, served
}

func awaitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatal("server lifecycle event did not arrive")
	}
}
