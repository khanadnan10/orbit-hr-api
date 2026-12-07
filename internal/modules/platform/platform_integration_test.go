package platform_test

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
	"github.com/khanadnan10/orbit-hr-api/internal/modules/platform"
	platformhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/platform/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupPlatformEnv(t *testing.T) (*pgxpool.Pool, http.Handler) {
	t.Helper()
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

	_, err = pool.Exec(ctx, "TRUNCATE TABLE support_access_grants, subscriptions, plans, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	platSvc := platform.NewService(pool, auditRec)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 1 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Platform:       platformhttp.NewHandler(platSvc),
	})
	return pool, router
}

func doPlatReq(t *testing.T, h http.Handler, method, path, token, orgID string, body any) *httptest.ResponseRecorder {
	t.Helper()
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
	h.ServeHTTP(rec, req)
	return rec
}

func TestCommercialPlansSubscriptionsAndSupportAccess(t *testing.T) {
	pool, router := setupPlatformEnv(t)

	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doPlatReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	// Provision Tenant A and Tenant B
	provA := doPlatReq(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
		"name": "Alpha", "slug": "alpha", "owner_email": "a@alpha.test", "owner_full_name": "A", "owner_password": "Password!123",
	})
	var pA identity.ProvisionOrganizationResult
	_ = json.NewDecoder(provA.Body).Decode(&pA)

	provB := doPlatReq(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
		"name": "Beta", "slug": "beta", "owner_email": "b@beta.test", "owner_full_name": "B", "owner_password": "Password!123",
	})
	var pB identity.ProvisionOrganizationResult
	_ = json.NewDecoder(provB.Body).Decode(&pB)

	loginA := doPlatReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": "a@alpha.test", "password": "Password!123",
	})
	var lA struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(loginA.Body).Decode(&lA)
	tokenA := lA.Tokens.AccessToken

	// Non-platform operator cannot create plans or grant support access
	if r := doPlatReq(t, router, http.MethodPost, "/api/v1/platform/plans", tokenA, "", map[string]any{
		"code": "starter", "name": "Starter", "monthly_price": "999.00", "max_employees": 25,
	}); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-operator plan create, got %d", r.Code)
	}

	// Platform operator creates plan
	planRes := doPlatReq(t, router, http.MethodPost, "/api/v1/platform/plans", opsToken, "", map[string]any{
		"code": "starter", "name": "Starter", "monthly_price": "999.00", "currency": "INR", "max_employees": 25,
		"features": map[string]bool{"leave": true, "attendance": true},
	})
	if planRes.Code != http.StatusCreated {
		t.Fatalf("create plan: %d %s", planRes.Code, planRes.Body.String())
	}
	var planBody struct {
		Plan platform.PlanDTO `json:"plan"`
	}
	_ = json.NewDecoder(planRes.Body).Decode(&planBody)

	// Assign subscription to Tenant A
	subRes := doPlatReq(t, router, http.MethodPut, "/api/v1/platform/organizations/"+pA.Organization.ID.String()+"/subscription", opsToken, "", map[string]any{
		"plan_id": planBody.Plan.ID, "status": "active", "period_days": 30,
	})
	if subRes.Code != http.StatusOK {
		t.Fatalf("assign subscription: %d %s", subRes.Code, subRes.Body.String())
	}

	// Tenant A reads its subscription
	getSub := doPlatReq(t, router, http.MethodGet, "/api/v1/subscription", tokenA, pA.Organization.ID.String(), nil)
	if getSub.Code != http.StatusOK {
		t.Fatalf("get subscription: %d %s", getSub.Code, getSub.Body.String())
	}
	var getSubBody struct {
		Subscription platform.SubscriptionDTO `json:"subscription"`
	}
	_ = json.NewDecoder(getSub.Body).Decode(&getSubBody)
	if getSubBody.Subscription.PlanCode != "starter" || getSubBody.Subscription.MonthlyPrice != "999.00" {
		t.Fatalf("unexpected subscription: %+v", getSubBody.Subscription)
	}

	// Tenant A cannot read Tenant B's subscription
	if r := doPlatReq(t, router, http.MethodGet, "/api/v1/subscription", tokenA, pB.Organization.ID.String(), nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-tenant subscription read, got %d", r.Code)
	}

	// Time-bounded support access grant & revoke
	if r := doPlatReq(t, router, http.MethodPost, "/api/v1/platform/organizations/"+pA.Organization.ID.String()+"/support-access", opsToken, "", map[string]any{
		"reason": "Ticket #42", "ttl_minutes": 2000, // exceeds 24h
	}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for ttl > 1440, got %d", r.Code)
	}

	grantRes := doPlatReq(t, router, http.MethodPost, "/api/v1/platform/organizations/"+pA.Organization.ID.String()+"/support-access", opsToken, "", map[string]any{
		"reason": "Investigate leave balance ticket #42", "ttl_minutes": 60,
	})
	if grantRes.Code != http.StatusCreated {
		t.Fatalf("grant support access: %d %s", grantRes.Code, grantRes.Body.String())
	}
	var grantBody struct {
		Grant platform.SupportAccessGrantDTO `json:"support_access_grant"`
	}
	_ = json.NewDecoder(grantRes.Body).Decode(&grantBody)

	revRes := doPlatReq(t, router, http.MethodPost, "/api/v1/platform/support-access/"+grantBody.Grant.ID.String()+"/revoke", opsToken, "", nil)
	if revRes.Code != http.StatusOK {
		t.Fatalf("revoke support access: %d %s", revRes.Code, revRes.Body.String())
	}
}
