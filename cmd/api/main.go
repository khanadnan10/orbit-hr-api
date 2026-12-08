package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/khanadnan10/orbit-hr-api/internal/app"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/attendance"
	attendancehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/attendance/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/document"
	documenthttp "github.com/khanadnan10/orbit-hr-api/internal/modules/document/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/employee"
	employeehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/employee/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/expense"
	expensehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/expense/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/leave"
	leavehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/leave/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	notificationhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/notification/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/organization"
	orghttp "github.com/khanadnan10/orbit-hr-api/internal/modules/organization/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/payroll"
	payrollhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/payroll/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/performance"
	performancehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/performance/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/platform"
	platformhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/platform/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/recruitment"
	recruitmenthttp "github.com/khanadnan10/orbit-hr-api/internal/modules/recruitment/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/database"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/metrics"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/storage"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api exited with error", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := logger.New("orbit-hr-api", cfg.AppEnv, cfg.LogLevel)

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

	jwtMgr, err := security.NewJWTManager(
		[]byte(cfg.AccessTokenSigningKey),
		cfg.AccessTokenIssuer,
		cfg.AccessTokenAudience,
		cfg.AccessTokenTTL,
	)
	if err != nil {
		return err
	}

	auditRecorder := audit.NewRecorder()
	outboxRecorder := notification.NewOutboxRecorder()
	identitySvc := identity.NewService(
		pool,
		jwtMgr,
		auditRecorder,
		[]byte(cfg.RefreshTokenPepper),
		cfg.RefreshTokenTTL,
	).WithOutbox(outboxRecorder)
	identityHandler := identityhttp.NewHandler(identitySvc, auditRecorder, pool)
	orgSvc := organization.NewService(pool, auditRecorder)
	orgHandler := orghttp.NewHandler(orgSvc)
	empSvc := employee.NewService(pool, auditRecorder)
	empHandler := employeehttp.NewHandler(empSvc)
	leaveSvc := leave.NewService(pool, auditRecorder, outboxRecorder)
	leaveHandler := leavehttp.NewHandler(leaveSvc)
	attSvc := attendance.NewService(pool, auditRecorder, outboxRecorder)
	attHandler := attendancehttp.NewHandler(attSvc)
	var docStore storage.Store
	if cfg.R2AccountID != "" && cfg.R2AccessKeyID != "" && cfg.R2SecretAccessKey != "" && cfg.R2Bucket != "" {
		docStore, err = storage.NewR2Store(storage.R2Config{
			AccountID:       cfg.R2AccountID,
			AccessKeyID:     cfg.R2AccessKeyID,
			SecretAccessKey: cfg.R2SecretAccessKey,
			Bucket:          cfg.R2Bucket,
		})
		if err != nil {
			return err
		}
		log.Info("document storage configured", slog.String("backend", "r2"))
	} else {
		docStore, err = storage.NewLocalStore("./data/uploads")
		if err != nil {
			return err
		}
		log.Info("document storage configured", slog.String("backend", "local"))
	}
	docSvc := document.NewService(pool, docStore, auditRecorder)
	docHandler := documenthttp.NewHandler(docSvc)
	expSvc := expense.NewService(pool, auditRecorder, outboxRecorder)
	expHandler := expensehttp.NewHandler(expSvc)
	perfSvc := performance.NewService(pool, auditRecorder, outboxRecorder)
	perfHandler := performancehttp.NewHandler(perfSvc)
	paySvc := payroll.NewService(pool, auditRecorder, outboxRecorder)
	payHandler := payrollhttp.NewHandler(paySvc)
	recSvc := recruitment.NewService(pool, auditRecorder, outboxRecorder)
	recHandler := recruitmenthttp.NewHandler(recSvc)
	devSvc := notification.NewDeviceService(pool)
	notifHandler := notificationhttp.NewHandler(devSvc)
	platSvc := platform.NewService(pool, auditRecorder)
	platHandler := platformhttp.NewHandler(platSvc)

	router := app.NewRouter(app.Dependencies{
		Config:         cfg,
		Logger:         log,
		DB:             pool,
		Metrics:        metrics.NewCollector(pool),
		JWT:            jwtMgr,
		TenantResolver: identitySvc,
		Identity:       identityHandler,
		Organization:   orgHandler,
		Employee:       empHandler,
		Leave:          leaveHandler,
		Attendance:     attHandler,
		Document:       docHandler,
		Expense:        expHandler,
		Performance:    perfHandler,
		Payroll:        payHandler,
		Recruitment:    recHandler,
		Notification:   notifHandler,
		Platform:       platHandler,
	})

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("http server listening", slog.String("addr", cfg.HTTPAddr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-errCh
	}
}
