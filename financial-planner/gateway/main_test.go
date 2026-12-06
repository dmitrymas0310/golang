package main

import (
	"strings"
	"testing"
)

func TestRunReturnsInitializationError(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:private-password@localhost:invalid/cashapp")
	err := run()
	if err == nil || !strings.Contains(err.Error(), "Ledger initialization failed") {
		t.Fatalf("run error = %v, want Ledger startup error", err)
	}
	if strings.Contains(err.Error(), "private-password") {
		t.Fatal("Gateway startup error exposes password")
	}
}
