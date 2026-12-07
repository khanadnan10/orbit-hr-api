package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/database"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker exited with error", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logger.New("orbit-hr-worker", cfg.AppEnv, cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := database.NewPool(ctx, database.PoolConfig{
		URL:      cfg.DatabaseURL,
		MaxConns: cfg.DatabaseMaxConns,
		MinConns: cfg.DatabaseMinConns,
	})
	if err != nil {
		return err
	}
	defer pool.Close()

	worker := notification.NewWorker(pool, notification.NewLogEventHandler(log), log)
	log.Info("outbox worker started")

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info("outbox worker shutting down")
			return nil
		case <-ticker.C:
			if _, err := worker.ProcessBatch(ctx, 25); err != nil && ctx.Err() == nil {
				log.Error("process outbox batch", slog.String("error", err.Error()))
			}
		}
	}
}
