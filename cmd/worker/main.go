package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/database"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/mail"
)

type smtpOutboxHandler struct {
	sender mail.Sender
	to     string
	log    *slog.Logger
}

func (h *smtpOutboxHandler) Handle(ctx context.Context, ev db.OutboxEvent) error {
	h.log.InfoContext(ctx, "dispatching outbox event via smtp",
		slog.String("event_id", ev.ID.String()),
		slog.String("event_type", ev.EventType),
	)
	if h.to == "" {
		return nil
	}
	return h.sender.Send(ctx, h.to, "Orbit HR: "+ev.EventType, string(ev.Payload))
}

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

	var handler notification.EventHandler = notification.NewLogEventHandler(log)
	if smtpHost := strings.TrimSpace(os.Getenv("SMTP_HOST")); smtpHost != "" {
		port := strings.TrimSpace(os.Getenv("SMTP_PORT"))
		if port == "" {
			port = "1025"
		}
		sender := mail.NewSMTPSender(mail.SMTPConfig{
			Host:     smtpHost,
			Port:     port,
			Username: os.Getenv("SMTP_USERNAME"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     os.Getenv("SMTP_FROM"),
		})
		to := strings.TrimSpace(os.Getenv("SMTP_FALLBACK_TO"))
		if to == "" && cfg.AppEnv == "local" {
			to = "dev@orbit-hr.local"
		}
		handler = &smtpOutboxHandler{
			sender: sender,
			to:     to,
			log:    log,
		}
		log.Info("worker using SMTP outbox handler", slog.String("host", smtpHost), slog.String("port", port), slog.String("to", to))
	}

	worker := notification.NewWorker(pool, handler, log)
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
