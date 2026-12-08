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
	"github.com/khanadnan10/orbit-hr-api/internal/platform/push"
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

	var mailSender mail.Sender
	if smtpHost := strings.TrimSpace(os.Getenv("SMTP_HOST")); smtpHost != "" {
		port := strings.TrimSpace(os.Getenv("SMTP_PORT"))
		if port == "" {
			port = "1025"
		}
		mailSender = mail.NewSMTPSender(mail.SMTPConfig{
			Host:     smtpHost,
			Port:     port,
			Username: os.Getenv("SMTP_USERNAME"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     os.Getenv("SMTP_FROM"),
		})
		log.Info("worker SMTP enabled", slog.String("host", smtpHost), slog.String("port", port))
	}

	var pushSender push.Sender
	if credJSON := strings.TrimSpace(os.Getenv("FCM_CREDENTIALS_JSON")); credJSON != "" {
		fcm, err := push.NewFCMSenderFromJSON([]byte(credJSON))
		if err != nil {
			return err
		}
		pushSender = fcm
		log.Info("worker FCM push enabled (inline credentials)")
	} else if credFile := strings.TrimSpace(os.Getenv("FCM_CREDENTIALS_FILE")); credFile != "" {
		raw, err := os.ReadFile(credFile)
		if err != nil {
			return err
		}
		fcm, err := push.NewFCMSenderFromJSON(raw)
		if err != nil {
			return err
		}
		pushSender = fcm
		log.Info("worker FCM push enabled (credentials file)")
	}

	var handler notification.EventHandler = notification.NewLogEventHandler(log)
	if mailSender != nil || pushSender != nil {
		to := strings.TrimSpace(os.Getenv("SMTP_FALLBACK_TO"))
		if to == "" && cfg.AppEnv == "local" {
			to = "dev@orbit-hr.local"
		}
		publicAppURL := strings.TrimSpace(os.Getenv("PUBLIC_APP_URL"))
		disp := notification.NewSMTPDispatcher(db.New(pool), mailSender, publicAppURL, to, log)
		if pushSender != nil {
			disp.WithPush(pushSender)
		}
		handler = disp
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
