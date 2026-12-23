package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	DiscordToken            string
	DatabaseURL             string
	DatabaseMaxConns        int32
	DatabaseMinConns        int32
	DatabaseConnMaxLifetime time.Duration
	LogLevel                string
	CommandScope            string
}

func Load() (Config, error) {
	c := Config{
		DiscordToken: os.Getenv("DISCORD_TOKEN"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		LogLevel:     os.Getenv("LOG_LEVEL"),
		CommandScope: os.Getenv("COMMAND_SCOPE"),
	}
	if c.DiscordToken == "" || c.DatabaseURL == "" {
		return Config{}, errors.New("DISCORD_TOKEN and DATABASE_URL are required")
	}
	if c.LogLevel == "" {
		c.LogLevel = "info"
	}
	if c.CommandScope == "" {
		c.CommandScope = "global"
	}
	if c.CommandScope != "global" {
		return Config{}, errors.New("COMMAND_SCOPE must be global")
	}
	var err error
	if c.DatabaseMaxConns, err = int32Env("DATABASE_MAX_CONNS", 20); err != nil {
		return Config{}, err
	}
	if c.DatabaseMinConns, err = int32Env("DATABASE_MIN_CONNS", 2); err != nil {
		return Config{}, err
	}
	if c.DatabaseMinConns < 0 || c.DatabaseMaxConns < 1 || c.DatabaseMinConns > c.DatabaseMaxConns {
		return Config{}, errors.New("database connection limits are invalid")
	}
	lifetime := os.Getenv("DATABASE_CONN_MAX_LIFETIME")
	if lifetime == "" {
		lifetime = "1h"
	}
	if c.DatabaseConnMaxLifetime, err = time.ParseDuration(lifetime); err != nil || c.DatabaseConnMaxLifetime <= 0 {
		return Config{}, fmt.Errorf("invalid DATABASE_CONN_MAX_LIFETIME: %q", lifetime)
	}
	return c, nil
}

func int32Env(name string, fallback int32) (int32, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", name, err)
	}
	return int32(n), nil
}
