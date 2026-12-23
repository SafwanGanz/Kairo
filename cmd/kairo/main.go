package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SafwanGanz/Kairo/internal/bot"
	"github.com/SafwanGanz/Kairo/internal/config"
	"github.com/SafwanGanz/Kairo/internal/database"
)

func main() {
	if err := run(); err != nil {
		slog.Error("Kairo stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	level := slog.LevelInfo
	if cfg.LogLevel == "debug" {
		level = slog.LevelDebug
	} else if cfg.LogLevel == "warn" {
		level = slog.LevelWarn
	} else if cfg.LogLevel == "error" {
		level = slog.LevelError
	} else if cfg.LogLevel != "info" {
		return errors.New("LOG_LEVEL must be debug, info, warn, or error")
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startupCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	db, err := database.Open(startupCtx, cfg.DatabaseURL, cfg.DatabaseMinConns, cfg.DatabaseMaxConns, cfg.DatabaseConnMaxLifetime)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := database.Migrate(startupCtx, db); err != nil {
		return err
	}
	client, err := bot.New(cfg.DiscordToken, db, log)
	if err != nil {
		return err
	}
	if err := client.Start(); err != nil {
		return err
	}
	log.Info("Kairo started")
	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	closed := make(chan error, 1)
	go func() { closed <- client.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			return err
		}
	case <-shutdownCtx.Done():
		return shutdownCtx.Err()
	}
	log.Info("Kairo stopped")
	return nil
}
