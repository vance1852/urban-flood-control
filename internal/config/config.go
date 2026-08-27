package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr          string
	DatabasePath      string
	SessionTTL        time.Duration
	WorkerPoll        time.Duration
	WorkerLease       time.Duration
	WorkerAttempts    int
	ShutdownTimeout   time.Duration
	BootstrapAdmin    string
	BootstrapPassword string
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:          env("FLOOD_HTTP_ADDR", ":8080"),
		DatabasePath:      env("FLOOD_DB_PATH", "./data/flood-control.db"),
		BootstrapAdmin:    env("FLOOD_BOOTSTRAP_ADMIN", "commander"),
		BootstrapPassword: env("FLOOD_BOOTSTRAP_PASSWORD", "change-this-before-production"),
	}
	var err error
	if cfg.SessionTTL, err = duration("FLOOD_SESSION_TTL", 8*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.WorkerPoll, err = duration("FLOOD_WORKER_POLL", 500*time.Millisecond); err != nil {
		return Config{}, err
	}
	if cfg.WorkerLease, err = duration("FLOOD_WORKER_LEASE", 30*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = duration("FLOOD_SHUTDOWN_TIMEOUT", 10*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.WorkerAttempts, err = integer("FLOOD_WORKER_ATTEMPTS", 5, 1, 25); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(cfg.HTTPAddr) == "" {
		return Config{}, fmt.Errorf("FLOOD_HTTP_ADDR must not be empty")
	}
	if strings.TrimSpace(cfg.DatabasePath) == "" {
		return Config{}, fmt.Errorf("FLOOD_DB_PATH must not be empty")
	}
	if len(cfg.BootstrapPassword) < 12 {
		return Config{}, fmt.Errorf("FLOOD_BOOTSTRAP_PASSWORD must contain at least 12 characters")
	}
	return cfg, nil
}

func env(name, fallback string) string {
	if value, ok := os.LookupEnv(name); ok {
		return strings.TrimSpace(value)
	}
	return fallback
}

func duration(name string, fallback time.Duration) (time.Duration, error) {
	value := env(name, fallback.String())
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be positive", name)
	}
	return parsed, nil
}

func integer(name string, fallback, minimum, maximum int) (int, error) {
	value := env(name, strconv.Itoa(fallback))
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	if parsed < minimum || parsed > maximum {
		return 0, fmt.Errorf("%s must be between %d and %d", name, minimum, maximum)
	}
	return parsed, nil
}
