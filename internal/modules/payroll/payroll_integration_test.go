package payroll_test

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
	"github.com/khanadnan10/orbit-hr-api/internal/modules/payroll"
	payrollhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/payroll/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupPayrollEnv(t *testing.T) (*pgxpool.Pool, http.Handler) {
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

	_, err = pool.Exec(ctx, "TRUNCATE TABLE payslips, payroll_runs, salary_structures, employees, outbox_events, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	outboxRec := notification.NewOutboxRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	empSvc := employee.NewService(pool, auditRec)
	paySvc := payroll.NewService(pool, auditRec, outboxRec)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 1 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Employee:       employeehttp.NewHandler(empSvc),
		Payroll:        payrollhttp.NewHandler(paySvc),
	})
	return pool, router
}

func doPayReq(t *testing.T, h http.Handler, method, path, token, orgID string, body any) *httptest.ResponseRecorder {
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

func TestPayrollExactMoneyRunAndIsolation(t *testing.T) {
	pool, router := setupPayrollEnv(t)

	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doPayReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	provAndLogin := func(name, slug, email string) (string, string) {
		r := doPayReq(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
			"name": name, "slug": slug, "owner_email": email, "owner_full_name": name, "owner_password": "Password!123",
		})
		var p identity.ProvisionOrganizationResult
		_ = json.NewDecoder(r.Body).Decode(&p)
		l := doPayReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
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

	empRes := doPayReq(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, map[string]any{
		"employee_number": "EMP-1", "full_name": "Dev One", "work_email": "dev@alpha.test", "joining_date": "2026-01-01",
	})
	var empBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(empRes.Body).Decode(&empBody)
	empA := empBody.Employee.ID

	// 1. Set salary structure with exact decimals
	salRes := doPayReq(t, router, http.MethodPost, "/api/v1/salary-structures", tokenA, orgA, map[string]any{
		"employee_id":       empA,
		"currency":          "INR",
		"basic_amount":      "50000.50",
		"hra_amount":        "20000.25",
		"allowances_amount": "5000.00",
		"deductions_amount": "2500.75",
		"effective_from":    "2026-01-01",
	})
	if salRes.Code != http.StatusCreated {
		t.Fatalf("set salary: %d %s", salRes.Code, salRes.Body.String())
	}

	// 2. Create payroll run for 2026-03 -> generates payslip with gross=75000.75, net=72500.00
	runRes := doPayReq(t, router, http.MethodPost, "/api/v1/payroll-runs", tokenA, orgA, map[string]any{
		"year": 2026, "month": 3,
	})
	if runRes.Code != http.StatusCreated {
		t.Fatalf("create payroll run: %d %s", runRes.Code, runRes.Body.String())
	}
	var runBody struct {
		Run payroll.PayrollRunDTO `json:"payroll_run"`
	}
	_ = json.NewDecoder(runRes.Body).Decode(&runBody)
	if runBody.Run.PayslipsCount != 1 {
		t.Fatalf("expected 1 payslip, got %d", runBody.Run.PayslipsCount)
	}

	// Duplicate run for same year/month -> 409
	if r := doPayReq(t, router, http.MethodPost, "/api/v1/payroll-runs", tokenA, orgA, map[string]any{
		"year": 2026, "month": 3,
	}); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate payroll run, got %d", r.Code)
	}

	// 3. Cross-tenant isolation: Tenant B cannot finalize Tenant A's run (404) or list Tenant A's payslips
	if r := doPayReq(t, router, http.MethodPost, "/api/v1/payroll-runs/"+runBody.Run.ID.String()+"/finalize", tokenB, orgB, nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant finalize, got %d", r.Code)
	}
	psB := doPayReq(t, router, http.MethodGet, "/api/v1/payslips", tokenB, orgB, nil)
	var psBBody struct {
		Payslips []payroll.PayslipDTO `json:"payslips"`
	}
	_ = json.NewDecoder(psB.Body).Decode(&psBBody)
	if len(psBBody.Payslips) != 0 {
		t.Fatalf("expected 0 payslips in Tenant B, got %d", len(psBBody.Payslips))
	}

	// 4. Finalize in Tenant A (idempotent) and verify payslip math
	if r := doPayReq(t, router, http.MethodPost, "/api/v1/payroll-runs/"+runBody.Run.ID.String()+"/finalize", tokenA, orgA, nil); r.Code != http.StatusOK {
		t.Fatalf("finalize run: %d %s", r.Code, r.Body.String())
	}
	psA := doPayReq(t, router, http.MethodGet, "/api/v1/payslips?payroll_run_id="+runBody.Run.ID.String(), tokenA, orgA, nil)
	var psABody struct {
		Payslips []payroll.PayslipDTO `json:"payslips"`
	}
	_ = json.NewDecoder(psA.Body).Decode(&psABody)
	if len(psABody.Payslips) != 1 || psABody.Payslips[0].GrossAmount != "75000.75" || psABody.Payslips[0].NetAmount != "72500.00" {
		t.Fatalf("unexpected payslip math: %+v", psABody.Payslips)
	}
}
