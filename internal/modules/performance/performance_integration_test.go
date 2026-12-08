package performance_test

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
	"github.com/khanadnan10/orbit-hr-api/internal/modules/employee"
	employeehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/employee/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/performance"
	performancehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/performance/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupPerfEnv(t *testing.T) (*pgxpool.Pool, http.Handler) {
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

	_, err = pool.Exec(ctx, "TRUNCATE TABLE performance_reviews, performance_goals, review_cycles, employees, outbox_events, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	outboxRec := notification.NewOutboxRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	empSvc := employee.NewService(pool, auditRec)
	perfSvc := performance.NewService(pool, auditRec, outboxRec)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 1 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Employee:       employeehttp.NewHandler(empSvc),
		Performance:    performancehttp.NewHandler(perfSvc),
	})
	return pool, router
}

func doPerfReq(t *testing.T, h http.Handler, method, path, token, orgID string, body any) *httptest.ResponseRecorder {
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

func TestPerformanceWorkflowAndIsolation(t *testing.T) {
	pool, router := setupPerfEnv(t)

	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doPerfReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	provAndLogin := func(name, slug, email string) (string, string) {
		r := doPerfReq(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
			"name": name, "slug": slug, "owner_email": email, "owner_full_name": name, "owner_password": "Password!123",
		})
		var p identity.ProvisionOrganizationResult
		_ = json.NewDecoder(r.Body).Decode(&p)
		l := doPerfReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
			"email": email, "password": "Password!123",
		})
		var lb struct {
			Tokens identity.TokenPair `json:"tokens"`
		}
		_ = json.NewDecoder(l.Body).Decode(&lb)
		return p.Organization.ID.String(), lb.Tokens.AccessToken
	}

	orgA, tokenA := provAndLogin("Alpha", "alpha", "a@alpha.test")
	orgB, tokenB := provAndLogin("Beta", "beta", "b@beta.test")

	empRes := doPerfReq(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, map[string]any{
		"employee_number": "EMP-1", "full_name": "Dev One", "work_email": "dev@alpha.test", "joining_date": "2026-01-01",
	})
	var empBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(empRes.Body).Decode(&empBody)
	empA := empBody.Employee.ID

	// 1. Create review cycle in Tenant A
	cycRes := doPerfReq(t, router, http.MethodPost, "/api/v1/review-cycles", tokenA, orgA, map[string]string{
		"name": "H1 2026", "start_date": "2026-01-01", "end_date": "2026-06-30", "status": "active",
	})
	if cycRes.Code != http.StatusCreated {
		t.Fatalf("create cycle: %d %s", cycRes.Code, cycRes.Body.String())
	}
	var cycBody struct {
		Cycle performance.ReviewCycleDTO `json:"review_cycle"`
	}
	_ = json.NewDecoder(cycRes.Body).Decode(&cycBody)

	// 2. Create goal & update progress
	goalRes := doPerfReq(t, router, http.MethodPost, "/api/v1/performance-goals", tokenA, orgA, map[string]any{
		"review_cycle_id": cycBody.Cycle.ID,
		"employee_id":     empA,
		"title":           "Ship HRMS Backend",
		"weight_percent":  100,
	})
	if goalRes.Code != http.StatusCreated {
		t.Fatalf("create goal: %d %s", goalRes.Code, goalRes.Body.String())
	}
	var goalBody struct {
		Goal performance.GoalDTO `json:"goal"`
	}
	_ = json.NewDecoder(goalRes.Body).Decode(&goalBody)

	updGoal := doPerfReq(t, router, http.MethodPatch, "/api/v1/performance-goals/"+goalBody.Goal.ID.String(), tokenA, orgA, map[string]any{
		"progress_percent": 100, "status": "completed",
	})
	if updGoal.Code != http.StatusOK {
		t.Fatalf("update goal: %d %s", updGoal.Code, updGoal.Body.String())
	}

	// Cross-tenant goal update must fail with 404
	if r := doPerfReq(t, router, http.MethodPatch, "/api/v1/performance-goals/"+goalBody.Goal.ID.String(), tokenB, orgB, map[string]any{
		"progress_percent": 50, "status": "in_progress",
	}); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant goal update, got %d", r.Code)
	}

	// 3. Self review + Manager review
	selfRes := doPerfReq(t, router, http.MethodPost, "/api/v1/performance-reviews/self", tokenA, orgA, map[string]any{
		"review_cycle_id": cycBody.Cycle.ID,
		"employee_id":     empA,
		"self_rating":     4,
		"self_comment":    "Delivered all P0/P1/P2 slices",
	})
	if selfRes.Code != http.StatusOK {
		t.Fatalf("self review: %d %s", selfRes.Code, selfRes.Body.String())
	}

	mgrRes := doPerfReq(t, router, http.MethodPost, "/api/v1/performance-reviews/manager", tokenA, orgA, map[string]any{
		"review_cycle_id": cycBody.Cycle.ID,
		"employee_id":     empA,
		"manager_rating":  5,
		"manager_comment": "Exceeds expectations",
	})
	if mgrRes.Code != http.StatusOK {
		t.Fatalf("manager review: %d %s", mgrRes.Code, mgrRes.Body.String())
	}
	var mgrBody struct {
		Review performance.ReviewDTO `json:"performance_review"`
	}
	_ = json.NewDecoder(mgrRes.Body).Decode(&mgrBody)
	if mgrBody.Review.Status != "completed" {
		t.Fatalf("expected completed review, got %s", mgrBody.Review.Status)
	}
}
