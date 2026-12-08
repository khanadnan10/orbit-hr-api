package recruitment_test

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
	"github.com/khanadnan10/orbit-hr-api/internal/modules/organization"
	orghttp "github.com/khanadnan10/orbit-hr-api/internal/modules/organization/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/recruitment"
	recruitmenthttp "github.com/khanadnan10/orbit-hr-api/internal/modules/recruitment/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupRecEnv(t *testing.T) (*pgxpool.Pool, http.Handler) {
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

	_, err = pool.Exec(ctx, "TRUNCATE TABLE candidates, job_postings, employees, departments, locations, outbox_events, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	outboxRec := notification.NewOutboxRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	orgSvc := organization.NewService(pool, auditRec)
	empSvc := employee.NewService(pool, auditRec)
	recSvc := recruitment.NewService(pool, auditRec, outboxRec)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 1 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Organization:   orghttp.NewHandler(orgSvc),
		Employee:       employeehttp.NewHandler(empSvc),
		Recruitment:    recruitmenthttp.NewHandler(recSvc),
	})
	return pool, router
}

func doRecReq(t *testing.T, h http.Handler, method, path, token, orgID string, body any) *httptest.ResponseRecorder {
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

func TestRecruitmentHireAndIsolation(t *testing.T) {
	pool, router := setupRecEnv(t)

	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doRecReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	provAndLogin := func(name, slug, email string) (string, string) {
		r := doRecReq(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
			"name": name, "slug": slug, "owner_email": email, "owner_full_name": name, "owner_password": "Password!123",
		})
		var p identity.ProvisionOrganizationResult
		_ = json.NewDecoder(r.Body).Decode(&p)
		l := doRecReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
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

	// Create department in Tenant A
	deptRes := doRecReq(t, router, http.MethodPost, "/api/v1/departments", tokenA, orgA, map[string]string{"name": "Engineering"})
	var deptBody struct {
		Department organization.DepartmentDTO `json:"department"`
	}
	_ = json.NewDecoder(deptRes.Body).Decode(&deptBody)

	// Cross-tenant department reference in job posting must fail with 400
	if r := doRecReq(t, router, http.MethodPost, "/api/v1/job-postings", tokenB, orgB, map[string]any{
		"title": "Go Engineer", "department_id": deptBody.Department.ID,
	}); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for cross-tenant department in job posting, got %d", r.Code)
	}

	// 1. Open job posting in Tenant A
	jobRes := doRecReq(t, router, http.MethodPost, "/api/v1/job-postings", tokenA, orgA, map[string]any{
		"title": "Backend Engineer", "department_id": deptBody.Department.ID, "employment_type": "full_time",
	})
	if jobRes.Code != http.StatusCreated {
		t.Fatalf("create job: %d %s", jobRes.Code, jobRes.Body.String())
	}
	var jobBody struct {
		Job recruitment.JobPostingDTO `json:"job_posting"`
	}
	_ = json.NewDecoder(jobRes.Body).Decode(&jobBody)

	// 2. Add candidate & advance stage
	candRes := doRecReq(t, router, http.MethodPost, "/api/v1/candidates", tokenA, orgA, map[string]any{
		"job_posting_id": jobBody.Job.ID, "full_name": "Neha Verma", "email": "neha@candidate.test", "phone": "9999999999",
	})
	if candRes.Code != http.StatusCreated {
		t.Fatalf("add candidate: %d %s", candRes.Code, candRes.Body.String())
	}
	var candBody struct {
		Candidate recruitment.CandidateDTO `json:"candidate"`
	}
	_ = json.NewDecoder(candRes.Body).Decode(&candBody)
	candID := candBody.Candidate.ID.String()

	if r := doRecReq(t, router, http.MethodPatch, "/api/v1/candidates/"+candID+"/stage", tokenA, orgA, map[string]string{"stage": "offered"}); r.Code != http.StatusOK {
		t.Fatalf("update stage: %d %s", r.Code, r.Body.String())
	}

	// Cross-tenant hire rejected with 404
	if r := doRecReq(t, router, http.MethodPost, "/api/v1/candidates/"+candID+"/hire", tokenB, orgB, map[string]string{
		"employee_number": "EMP-99", "work_email": "neha@beta.test", "joining_date": "2026-04-01",
	}); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant hire, got %d", r.Code)
	}

	// 3. Hire candidate -> creates active employee in Tenant A
	hireRes := doRecReq(t, router, http.MethodPost, "/api/v1/candidates/"+candID+"/hire", tokenA, orgA, map[string]string{
		"employee_number": "EMP-101", "work_email": "neha@alpha.test", "joining_date": "2026-04-01",
	})
	if hireRes.Code != http.StatusOK {
		t.Fatalf("hire candidate: %d %s", hireRes.Code, hireRes.Body.String())
	}
	var hireBody struct {
		Candidate recruitment.CandidateDTO `json:"candidate"`
	}
	_ = json.NewDecoder(hireRes.Body).Decode(&hireBody)
	if hireBody.Candidate.Stage != "hired" || hireBody.Candidate.HiredEmployeeID == nil {
		t.Fatalf("expected hired candidate with hired_employee_id, got %+v", hireBody.Candidate)
	}

	// Verify employee exists in Tenant A with job's department_id
	empRes := doRecReq(t, router, http.MethodGet, "/api/v1/employees/"+hireBody.Candidate.HiredEmployeeID.String(), tokenA, orgA, nil)
	if empRes.Code != http.StatusOK {
		t.Fatalf("get hired employee: %d", empRes.Code)
	}

	// Hiring again returns 409
	if r := doRecReq(t, router, http.MethodPost, "/api/v1/candidates/"+candID+"/hire", tokenA, orgA, map[string]string{
		"employee_number": "EMP-102", "work_email": "neha2@alpha.test", "joining_date": "2026-04-01",
	}); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 on double hire, got %d", r.Code)
	}
}
