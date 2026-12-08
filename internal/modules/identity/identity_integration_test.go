package identity_test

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

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/app"
	"github.com/khanadnan10/orbit-hr-api/internal/middleware"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupTestEnv(t *testing.T) (*pgxpool.Pool, http.Handler, *security.JWTManager) {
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

	// Clean tables for deterministic test run
	_, err = pool.Exec(ctx, "TRUNCATE TABLE audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	jwtMgr, err := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	if err != nil {
		t.Fatalf("jwt manager: %v", err)
	}
	auditRec := audit.NewRecorder()
	outboxRec := notification.NewOutboxRecorder()
	svc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour).WithOutbox(outboxRec)
	handler := identityhttp.NewHandler(svc, auditRec, pool)

	router := app.NewRouter(app.Dependencies{
		Config: config.Config{
			AppEnv:       "test",
			MaxBodyBytes: 1 << 20,
		},
		Logger:         logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo),
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: svc,
		Identity:       handler,
	})
	return pool, router, jwtMgr
}

func seedPlatformOperator(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := db.New(pool)
	u, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:              "ops@orbit-hr.test",
		FullName:           "Platform Ops",
		Status:             "active",
		IsPlatformOperator: true,
		EmailVerifiedAt:    pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		t.Fatalf("create platform operator: %v", err)
	}
	hash, err := security.HashPassword("OpsPass!234")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if err := q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: u.ID, PasswordHash: hash}); err != nil {
		t.Fatalf("upsert cred: %v", err)
	}
	return u.ID
}

func doJSON(t *testing.T, h http.Handler, method, path, token, orgID string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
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

func TestIdentityTenancyAndIsolation(t *testing.T) {
	pool, router, _ := setupTestEnv(t)
	seedPlatformOperator(t, pool)

	// 1. Platform operator logs in
	res := doJSON(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email":    "ops@orbit-hr.test",
		"password": "OpsPass!234",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("ops login failed: %d %s", res.Code, res.Body.String())
	}
	var opsLogin struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(res.Body).Decode(&opsLogin)
	opsToken := opsLogin.Tokens.AccessToken

	// 2. Provision Tenant A and Tenant B
	resA := doJSON(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
		"name":            "Acme India",
		"slug":            "acme-india",
		"owner_email":     "owner-a@acme.test",
		"owner_full_name": "Owner A",
		"owner_password":  "OwnerAPass!1",
	})
	if resA.Code != http.StatusCreated {
		t.Fatalf("provision A failed: %d %s", resA.Code, resA.Body.String())
	}
	var provA identity.ProvisionOrganizationResult
	_ = json.NewDecoder(resA.Body).Decode(&provA)

	resB := doJSON(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
		"name":            "Beta Corp",
		"slug":            "beta-corp",
		"owner_email":     "owner-b@beta.test",
		"owner_full_name": "Owner B",
		"owner_password":  "OwnerBPass!1",
	})
	if resB.Code != http.StatusCreated {
		t.Fatalf("provision B failed: %d %s", resB.Code, resB.Body.String())
	}
	var provB identity.ProvisionOrganizationResult
	_ = json.NewDecoder(resB.Body).Decode(&provB)

	// 3. Owner A logs in
	loginA := doJSON(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email":    "owner-a@acme.test",
		"password": "OwnerAPass!1",
	})
	if loginA.Code != http.StatusOK {
		t.Fatalf("owner A login failed: %d", loginA.Code)
	}
	var ownerALogin struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(loginA.Body).Decode(&ownerALogin)
	ownerAToken := ownerALogin.Tokens.AccessToken

	// Non-platform operator cannot provision an organization
	nonOpsProv := doJSON(t, router, http.MethodPost, "/api/v1/platform/organizations", ownerAToken, "", map[string]string{
		"name":            "Rogue Org",
		"slug":            "rogue-org",
		"owner_email":     "x@rogue.test",
		"owner_full_name": "Rogue",
		"owner_password":  "RoguePass!1",
	})
	if nonOpsProv.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-platform operator, got %d", nonOpsProv.Code)
	}

	// 4. Cross-tenant isolation: Owner A cannot access Tenant B's org, memberships, or audit logs
	orgA := provA.Organization.ID.String()
	orgB := provB.Organization.ID.String()

	if r := doJSON(t, router, http.MethodGet, "/api/v1/organization", ownerAToken, orgB, nil); r.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant org read should be 403, got %d", r.Code)
	}
	if r := doJSON(t, router, http.MethodGet, "/api/v1/memberships", ownerAToken, orgB, nil); r.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant memberships list should be 403, got %d", r.Code)
	}
	if r := doJSON(t, router, http.MethodGet, "/api/v1/audit-logs", ownerAToken, orgB, nil); r.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant audit logs should be 403, got %d", r.Code)
	}

	// Owner A cannot update Tenant B's membership ID even when supplying Tenant A's X-Organization-Id
	if r := doJSON(t, router, http.MethodPatch, "/api/v1/memberships/"+provB.Membership.ID.String(), ownerAToken, orgA, map[string]string{
		"role":   "employee",
		"status": "revoked",
	}); r.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant membership update should be 404, got %d", r.Code)
	}

	// 5. Invite Employee A into Tenant A and activate
	invRes := doJSON(t, router, http.MethodPost, "/api/v1/memberships/invite", ownerAToken, orgA, map[string]string{
		"email":     "emp-a@acme.test",
		"full_name": "Employee A",
		"role":      "employee",
	})
	if invRes.Code != http.StatusCreated {
		t.Fatalf("invite failed: %d %s", invRes.Code, invRes.Body.String())
	}
	var invBody identity.InviteMemberResult
	_ = json.NewDecoder(invRes.Body).Decode(&invBody)

	var outboxCount int
	if err := pool.QueryRow(context.Background(), "SELECT COUNT(*) FROM outbox_events WHERE event_type = 'membership.invited'").Scan(&outboxCount); err != nil || outboxCount != 1 {
		t.Fatalf("expected 1 membership.invited outbox event, got %d (err=%v)", outboxCount, err)
	}

	accRes := doJSON(t, router, http.MethodPost, "/api/v1/invitations/accept", "", "", map[string]string{
		"token":    invBody.InvitationToken,
		"password": "EmpAPass!123",
	})
	if accRes.Code != http.StatusOK {
		t.Fatalf("accept invitation failed: %d %s", accRes.Code, accRes.Body.String())
	}

	// Employee A logs in
	empLoginRes := doJSON(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email":    "emp-a@acme.test",
		"password": "EmpAPass!123",
	})
	if empLoginRes.Code != http.StatusOK {
		t.Fatalf("emp login failed: %d", empLoginRes.Code)
	}
	var empLogin struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(empLoginRes.Body).Decode(&empLogin)
	empToken := empLogin.Tokens.AccessToken

	// Employee A can read org A, but cannot invite or read audit logs (RBAC deny-by-default)
	if r := doJSON(t, router, http.MethodGet, "/api/v1/organization", empToken, orgA, nil); r.Code != http.StatusOK {
		t.Fatalf("employee org read should be 200, got %d", r.Code)
	}
	if r := doJSON(t, router, http.MethodPost, "/api/v1/memberships/invite", empToken, orgA, map[string]string{
		"email": "someone@acme.test", "full_name": "Someone", "role": "employee",
	}); r.Code != http.StatusForbidden {
		t.Fatalf("employee invite should be 403, got %d", r.Code)
	}
	if r := doJSON(t, router, http.MethodGet, "/api/v1/audit-logs", empToken, orgA, nil); r.Code != http.StatusForbidden {
		t.Fatalf("employee audit log read should be 403, got %d", r.Code)
	}

	// 6. Refresh token rotation & reuse detection
	rotRes := doJSON(t, router, http.MethodPost, "/api/v1/auth/refresh", "", "", map[string]string{
		"refresh_token": empLogin.Tokens.RefreshToken,
	})
	if rotRes.Code != http.StatusOK {
		t.Fatalf("refresh failed: %d %s", rotRes.Code, rotRes.Body.String())
	}
	var rotBody struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(rotRes.Body).Decode(&rotBody)

	// Reusing old refresh token must fail and revoke family
	reuseRes := doJSON(t, router, http.MethodPost, "/api/v1/auth/refresh", "", "", map[string]string{
		"refresh_token": empLogin.Tokens.RefreshToken,
	})
	if reuseRes.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on refresh reuse, got %d", reuseRes.Code)
	}
	// Newly issued token in same family must also be revoked now
	revokedRes := doJSON(t, router, http.MethodPost, "/api/v1/auth/refresh", "", "", map[string]string{
		"refresh_token": rotBody.Tokens.RefreshToken,
	})
	if revokedRes.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked family token, got %d", revokedRes.Code)
	}

	// 7. Revoking Employee A membership blocks access immediately
	revMem := doJSON(t, router, http.MethodPatch, "/api/v1/memberships/"+invBody.Membership.ID.String(), ownerAToken, orgA, map[string]string{
		"role":   "employee",
		"status": "revoked",
	})
	if revMem.Code != http.StatusOK {
		t.Fatalf("revoke membership failed: %d %s", revMem.Code, revMem.Body.String())
	}
	if r := doJSON(t, router, http.MethodGet, "/api/v1/organization", empToken, orgA, nil); r.Code != http.StatusForbidden {
		t.Fatalf("revoked member should get 403, got %d", r.Code)
	}

	// 8. Suspending Organization A blocks Owner A from tenant endpoints
	suspOrg := doJSON(t, router, http.MethodPatch, "/api/v1/platform/organizations/"+orgA+"/status", opsToken, "", map[string]string{
		"status": "suspended",
	})
	if suspOrg.Code != http.StatusOK {
		t.Fatalf("suspend org failed: %d %s", suspOrg.Code, suspOrg.Body.String())
	}
	if r := doJSON(t, router, http.MethodGet, "/api/v1/organization", ownerAToken, orgA, nil); r.Code != http.StatusForbidden {
		t.Fatalf("suspended org should return 403, got %d", r.Code)
	}

	// 9. Password reset flow: anti-enumeration, outbox enqueue, session revocation, single-use token
	if r := doJSON(t, router, http.MethodPost, "/api/v1/auth/password-reset/request", "", "", map[string]string{
		"email": "nobody@unknown.test",
	}); r.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for unknown email, got %d", r.Code)
	}

	if r := doJSON(t, router, http.MethodPost, "/api/v1/auth/password-reset/request", "", "", map[string]string{
		"email": "owner-a@acme.test",
	}); r.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for known email, got %d", r.Code)
	}

	var resetPayload struct {
		ResetToken string `json:"reset_token"`
	}
	var rawPayload []byte
	if err := pool.QueryRow(context.Background(), "SELECT payload FROM outbox_events WHERE event_type = 'auth.password_reset_requested' ORDER BY created_at DESC LIMIT 1").Scan(&rawPayload); err != nil {
		t.Fatalf("fetch reset outbox payload: %v", err)
	}
	_ = json.Unmarshal(rawPayload, &resetPayload)
	if resetPayload.ResetToken == "" {
		t.Fatalf("expected reset_token in outbox payload")
	}

	if r := doJSON(t, router, http.MethodPost, "/api/v1/auth/password-reset/confirm", "", "", map[string]string{
		"token":        resetPayload.ResetToken,
		"new_password": "NewOwnerAPass!99",
	}); r.Code != http.StatusNoContent {
		t.Fatalf("confirm password reset failed: %d %s", r.Code, r.Body.String())
	}

	// Reusing reset token must fail with 401
	if r := doJSON(t, router, http.MethodPost, "/api/v1/auth/password-reset/confirm", "", "", map[string]string{
		"token":        resetPayload.ResetToken,
		"new_password": "AnotherPass!99",
	}); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on reused reset token, got %d", r.Code)
	}

	// Old refresh token for Owner A must be revoked
	if r := doJSON(t, router, http.MethodPost, "/api/v1/auth/refresh", "", "", map[string]string{
		"refresh_token": ownerALogin.Tokens.RefreshToken,
	}); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked refresh token after password reset, got %d", r.Code)
	}

	// Login with new password succeeds (from a fresh client IP to avoid the 10-burst test limit)
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"email":"owner-a@acme.test","password":"NewOwnerAPass!99"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.RemoteAddr = "192.0.2.20:1234"
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login with new password failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
}
