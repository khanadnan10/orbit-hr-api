package notification_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/app"
	"github.com/khanadnan10/orbit-hr-api/internal/middleware"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	notificationhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/notification/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func TestDeviceTokenRegistration(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set; skipping PostgreSQL integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	t.Cleanup(pool.Close)

	_, err = pool.Exec(ctx, "TRUNCATE TABLE device_tokens, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	devSvc := notification.NewDeviceService(pool)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 1 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Notification:   notificationhttp.NewHandler(devSvc),
	})

	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	do := func(method, path, token, orgID string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if orgID != "" {
			req.Header.Set(middleware.OrganizationIDHeader, orgID)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	opsRes := do(http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{"email": "ops@orbit.test", "password": "OpsPass!123"})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsRes.Body).Decode(&ol)

	provRes := do(http.MethodPost, "/api/v1/platform/organizations", ol.Tokens.AccessToken, "", map[string]string{
		"name": "Alpha", "slug": "alpha", "owner_email": "a@alpha.test", "owner_full_name": "A", "owner_password": "Password!123",
	})
	var p identity.ProvisionOrganizationResult
	_ = json.NewDecoder(provRes.Body).Decode(&p)

	loginRes := do(http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{"email": "a@alpha.test", "password": "Password!123"})
	var l struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(loginRes.Body).Decode(&l)

	orgID := p.Organization.ID.String()
	tok := l.Tokens.AccessToken

	// Register Android FCM token
	regRes := do(http.MethodPost, "/api/v1/devices", tok, orgID, map[string]string{
		"platform": "android", "fcm_token": "fcm-device-token-123456",
	})
	if regRes.Code != http.StatusCreated {
		t.Fatalf("register device failed: %d %s", regRes.Code, regRes.Body.String())
	}

	// Unregister FCM token
	unregRes := do(http.MethodPost, "/api/v1/devices/unregister", tok, orgID, map[string]string{
		"fcm_token": "fcm-device-token-123456",
	})
	if unregRes.Code != http.StatusNoContent {
		t.Fatalf("unregister device failed: %d %s", unregRes.Code, unregRes.Body.String())
	}
}
