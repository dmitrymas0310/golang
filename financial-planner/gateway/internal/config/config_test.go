package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	for _, key := range []string{"HTTP_PORT", "LEDGER_ADDR", "REQUEST_TIMEOUT", "STARTUP_TIMEOUT", "SHUTDOWN_TIMEOUT", "READINESS_TIMEOUT", "READ_HEADER_TIMEOUT", "IDLE_TIMEOUT"} {
		t.Setenv(key, "")
	}
	c, err := Load()
	if err != nil || c.HTTPPort != "8080" || c.LedgerAddr != "localhost:50051" || c.RequestTimeout != 2*time.Second {
		t.Fatalf("config=%+v err=%v", c, err)
	}
	t.Setenv("HTTP_PORT", "8088")
	t.Setenv("LEDGER_ADDR", "ledger:50061")
	t.Setenv("REQUEST_TIMEOUT", "50ms")
	c, err = Load()
	if err != nil || c.HTTPPort != "8088" || c.LedgerAddr != "ledger:50061" || c.RequestTimeout != 50*time.Millisecond {
		t.Fatalf("config=%+v err=%v", c, err)
	}
}
func TestInvalidConfig(t *testing.T) {
	for _, tt := range []struct{ key, value string }{{"HTTP_PORT", "0"}, {"HTTP_PORT", "65536"}, {"LEDGER_ADDR", "missing-port"}, {"REQUEST_TIMEOUT", "bad"}, {"STARTUP_TIMEOUT", "0s"}, {"SHUTDOWN_TIMEOUT", "-1s"}, {"READINESS_TIMEOUT", "0"}} {
		t.Run(tt.key+tt.value, func(t *testing.T) {
			t.Setenv(tt.key, tt.value)
			if _, err := Load(); err == nil {
				t.Fatal("accepted invalid config")
			}
		})
	}
}
