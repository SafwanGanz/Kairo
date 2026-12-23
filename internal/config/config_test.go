package config

import (
	"testing"
	"time"
)

func TestLoadDefaultsAndPoolSettings(t *testing.T) {
	t.Setenv("DISCORD_TOKEN", "test-token")
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost/db")
	t.Setenv("DATABASE_MAX_CONNS", "12")
	t.Setenv("DATABASE_MIN_CONNS", "3")
	t.Setenv("DATABASE_CONN_MAX_LIFETIME", "30m")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("COMMAND_SCOPE", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseMaxConns != 12 || cfg.DatabaseMinConns != 3 {
		t.Fatalf("unexpected pool limits: %d/%d", cfg.DatabaseMinConns, cfg.DatabaseMaxConns)
	}
	if cfg.DatabaseConnMaxLifetime != 30*time.Minute {
		t.Fatalf("unexpected lifetime: %s", cfg.DatabaseConnMaxLifetime)
	}
	if cfg.LogLevel != "info" || cfg.CommandScope != "global" {
		t.Fatalf("unexpected defaults: %#v", cfg)
	}
}

func TestLoadRejectsInvalidPoolLimits(t *testing.T) {
	t.Setenv("DISCORD_TOKEN", "test-token")
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost/db")
	t.Setenv("DATABASE_MAX_CONNS", "2")
	t.Setenv("DATABASE_MIN_CONNS", "3")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid pool limits to fail")
	}
}
