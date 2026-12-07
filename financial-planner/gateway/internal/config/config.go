package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPPort                                                                                          string
	LedgerAddr                                                                                        string
	AuthAddr                                                                                          string
	JWTSecret                                                                                         string
	RequestTimeout, StartupTimeout, ShutdownTimeout, ReadinessTimeout, ReadHeaderTimeout, IdleTimeout time.Duration
}

func Load() (Config, error) {
	c := Config{HTTPPort: value("HTTP_PORT", "8080"), LedgerAddr: value("LEDGER_ADDR", "localhost:50051")}
	if err := validPort("HTTP_PORT", c.HTTPPort); err != nil {
		return c, err
	}
	host, port, err := net.SplitHostPort(c.LedgerAddr)
	if err != nil || host == "" {
		return c, fmt.Errorf("LEDGER_ADDR must be host:port")
	}
	if err := validPort("LEDGER_ADDR port", port); err != nil {
		return c, err
	}
	c.AuthAddr = value("AUTH_ADDR", "localhost:50052")
	host, port, err = net.SplitHostPort(c.AuthAddr)
	if err != nil || host == "" {
		return c, fmt.Errorf("AUTH_ADDR must be host:port")
	}
	if err := validPort("AUTH_ADDR port", port); err != nil {
		return c, err
	}
	c.JWTSecret = os.Getenv("JWT_SECRET")
	for _, setting := range []struct {
		name, fallback string
		target         *time.Duration
	}{
		{"REQUEST_TIMEOUT", "2s", &c.RequestTimeout}, {"STARTUP_TIMEOUT", "5s", &c.StartupTimeout},
		{"SHUTDOWN_TIMEOUT", "5s", &c.ShutdownTimeout}, {"READINESS_TIMEOUT", "500ms", &c.ReadinessTimeout},
		{"READ_HEADER_TIMEOUT", "5s", &c.ReadHeaderTimeout}, {"IDLE_TIMEOUT", "60s", &c.IdleTimeout},
	} {
		duration, err := time.ParseDuration(value(setting.name, setting.fallback))
		if err != nil || duration <= 0 {
			return c, fmt.Errorf("%s must be a positive duration", setting.name)
		}
		*setting.target = duration
	}
	return c, nil
}

func value(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
func validPort(name, value string) error {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("%s must be an integer between 1 and 65535", name)
	}
	return nil
}
