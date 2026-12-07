package employee_test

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
	"github.com/khanadnan10/orbit-hr-api/internal/modules/employee"
	employeehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/employee/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/organization"
	orghttp "github.com/khanadnan10/orbit-hr-api/internal/modules/organization/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupEnv(t *testing.T) (*pgxpool.Pool, http.Handler) {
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

	_, err = pool.Exec(ctx, "TRUNCATE TABLE employee_change_history, employees, locations, designations, departments, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	jwtMgr, err := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	if err != nil {
		t.Fatalf("jwt manager: %v", err)
	}
	auditRec := audit.NewRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	orgSvc := organization.NewService(pool, auditRec)
	empSvc := employee.NewService(pool, auditRec)

	router := app.NewRouter(app.Dependencies{
		Config: config.Config{
			AppEnv:       "test",
			MaxBodyBytes: 1 << 20,
		},
		Logger:         logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo),
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Organization:   orghttp.NewHandler(orgSvc),
		Employee:       employeehttp.NewHandler(empSvc),
	})
	return pool, router
}

func doJSON(t *testing.T, h http.Handler, method, path, token, orgID string, body any) *httptest.ResponseRecorder {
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

func provisionAndLogin(t *testing.T, h http.Handler, opsToken, name, slug, email string) (orgID, token string) {
	t.Helper()
	res := doJSON(t, h, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
		"name": name, "slug": slug, "owner_email": email, "owner_full_name": name + " Owner", "owner_password": "Password!123",
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("provision %s failed: %d %s", slug, res.Code, res.Body.String())
	}
	var prov identity.ProvisionOrganizationResult
	_ = json.NewDecoder(res.Body).Decode(&prov)

	login := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": email, "password": "Password!123",
	})
	if login.Code != http.StatusOK {
		t.Fatalf("login %s failed: %d", email, login.Code)
	}
	var l struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(login.Body).Decode(&l)
	return prov.Organization.ID.String(), l.Tokens.AccessToken
}

func TestEmployeeDirectoryIsolationAndInvariants(t *testing.T) {
	pool, router := setupEnv(t)

	// Seed platform operator
	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doJSON(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	orgA, tokenA := provisionAndLogin(t, router, opsToken, "Alpha", "alpha", "owner@alpha.test")
	orgB, tokenB := provisionAndLogin(t, router, opsToken, "Beta", "beta", "owner@beta.test")

	// 1. Create org structures in Tenant A and Tenant B
	deptARes := doJSON(t, router, http.MethodPost, "/api/v1/departments", tokenA, orgA, map[string]string{"name": "Engineering", "code": "ENG"})
	if deptARes.Code != http.StatusCreated {
		t.Fatalf("create dept A: %d %s", deptARes.Code, deptARes.Body.String())
	}
	var deptA struct {
		Department organization.DepartmentDTO `json:"department"`
	}
	_ = json.NewDecoder(deptARes.Body).Decode(&deptA)

	deptBRes := doJSON(t, router, http.MethodPost, "/api/v1/departments", tokenB, orgB, map[string]string{"name": "Sales", "code": "SLS"})
	if deptBRes.Code != http.StatusCreated {
		t.Fatalf("create dept B: %d", deptBRes.Code)
	}
	var deptB struct {
		Department organization.DepartmentDTO `json:"department"`
	}
	_ = json.NewDecoder(deptBRes.Body).Decode(&deptB)

	desigARes := doJSON(t, router, http.MethodPost, "/api/v1/designations", tokenA, orgA, map[string]any{"name": "Software Engineer", "level": 2})
	if desigARes.Code != http.StatusCreated {
		t.Fatalf("create desig A: %d", desigARes.Code)
	}
	var desigA struct {
		Designation organization.DesignationDTO `json:"designation"`
	}
	_ = json.NewDecoder(desigARes.Body).Decode(&desigA)

	locARes := doJSON(t, router, http.MethodPost, "/api/v1/locations", tokenA, orgA, map[string]string{"name": "Bengaluru HQ", "city": "Bengaluru"})
	if locARes.Code != http.StatusCreated {
		t.Fatalf("create loc A: %d", locARes.Code)
	}
	var locA struct {
		Location organization.LocationDTO `json:"location"`
	}
	_ = json.NewDecoder(locARes.Body).Decode(&locA)

	// 2. Cross-tenant reference must be rejected (Tenant A employee pointing to Tenant B department)
	crossDept := doJSON(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, map[string]any{
		"employee_number": "EMP-001",
		"full_name":       "Alice",
		"work_email":      "alice@alpha.test",
		"joining_date":    "2026-01-15",
		"department_id":   deptB.Department.ID,
	})
	if crossDept.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for cross-tenant department reference, got %d %s", crossDept.Code, crossDept.Body.String())
	}

	// 3. Create Manager and Report in Tenant A
	mgrRes := doJSON(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, map[string]any{
		"employee_number": "EMP-001",
		"full_name":       "Alice Manager",
		"work_email":      "alice@alpha.test",
		"joining_date":    "2026-01-15",
		"department_id":   deptA.Department.ID,
		"designation_id":  desigA.Designation.ID,
		"location_id":     locA.Location.ID,
	})
	if mgrRes.Code != http.StatusCreated {
		t.Fatalf("create manager: %d %s", mgrRes.Code, mgrRes.Body.String())
	}
	var mgrBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(mgrRes.Body).Decode(&mgrBody)

	// Duplicate employee_number in same tenant -> 409
	dupEmp := doJSON(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, map[string]any{
		"employee_number": "EMP-001",
		"full_name":       "Duplicate",
		"work_email":      "dup@alpha.test",
		"joining_date":    "2026-01-15",
	})
	if dupEmp.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate employee_number in same tenant, got %d", dupEmp.Code)
	}

	// Same employee_number in Tenant B -> 201
	empBRes := doJSON(t, router, http.MethodPost, "/api/v1/employees", tokenB, orgB, map[string]any{
		"employee_number": "EMP-001",
		"full_name":       "Bob Beta",
		"work_email":      "bob@beta.test",
		"joining_date":    "2026-01-20",
		"department_id":   deptB.Department.ID,
	})
	if empBRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 for EMP-001 in Tenant B, got %d", empBRes.Code)
	}
	var empBBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(empBRes.Body).Decode(&empBBody)

	// Create Report in Tenant A reporting to Alice Manager
	repRes := doJSON(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, map[string]any{
		"employee_number":      "EMP-002",
		"full_name":            "Charlie Report",
		"work_email":           "charlie@alpha.test",
		"joining_date":         "2026-02-01",
		"department_id":        deptA.Department.ID,
		"reporting_manager_id": mgrBody.Employee.ID,
	})
	if repRes.Code != http.StatusCreated {
		t.Fatalf("create report: %d %s", repRes.Code, repRes.Body.String())
	}
	var repBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(repRes.Body).Decode(&repBody)

	// 4. Reporting cycle & self-reporting prevention
	selfRep := doJSON(t, router, http.MethodPatch, "/api/v1/employees/"+mgrBody.Employee.ID.String(), tokenA, orgA, map[string]any{
		"reporting_manager_id": mgrBody.Employee.ID,
	})
	if selfRep.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for self-reporting, got %d", selfRep.Code)
	}

	cycleRep := doJSON(t, router, http.MethodPatch, "/api/v1/employees/"+mgrBody.Employee.ID.String(), tokenA, orgA, map[string]any{
		"reporting_manager_id": repBody.Employee.ID,
	})
	if cycleRep.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for reporting cycle, got %d %s", cycleRep.Code, cycleRep.Body.String())
	}

	// Cross-tenant reporting manager rejected
	crossMgr := doJSON(t, router, http.MethodPatch, "/api/v1/employees/"+repBody.Employee.ID.String(), tokenA, orgA, map[string]any{
		"reporting_manager_id": empBBody.Employee.ID,
	})
	if crossMgr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for cross-tenant manager, got %d", crossMgr.Code)
	}

	// 5. Cross-tenant employee read/update/deactivate isolation
	if r := doJSON(t, router, http.MethodGet, "/api/v1/employees/"+empBBody.Employee.ID.String(), tokenA, orgA, nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 reading Tenant B employee from Tenant A, got %d", r.Code)
	}
	if r := doJSON(t, router, http.MethodPost, "/api/v1/employees/"+empBBody.Employee.ID.String()+"/deactivate", tokenA, orgA, nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deactivating Tenant B employee from Tenant A, got %d", r.Code)
	}

	// 6. Search & filter in Tenant A (must not return Tenant B)
	searchRes := doJSON(t, router, http.MethodGet, "/api/v1/employees?q=Charlie&department_id="+deptA.Department.ID.String(), tokenA, orgA, nil)
	if searchRes.Code != http.StatusOK {
		t.Fatalf("search employees: %d", searchRes.Code)
	}
	var listBody struct {
		Employees []employee.EmployeeDTO `json:"employees"`
	}
	_ = json.NewDecoder(searchRes.Body).Decode(&listBody)
	if len(listBody.Employees) != 1 || listBody.Employees[0].ID != repBody.Employee.ID {
		t.Fatalf("unexpected search results: %+v", listBody.Employees)
	}

	// 7. Update & Deactivate record change history
	updRes := doJSON(t, router, http.MethodPatch, "/api/v1/employees/"+repBody.Employee.ID.String(), tokenA, orgA, map[string]any{
		"clear_manager": true,
		"reason":        "Team restructure",
	})
	if updRes.Code != http.StatusOK {
		t.Fatalf("update employee: %d %s", updRes.Code, updRes.Body.String())
	}

	deactRes := doJSON(t, router, http.MethodPost, "/api/v1/employees/"+repBody.Employee.ID.String()+"/deactivate", tokenA, orgA, map[string]string{
		"reason": "Resigned",
	})
	if deactRes.Code != http.StatusOK {
		t.Fatalf("deactivate employee: %d %s", deactRes.Code, deactRes.Body.String())
	}

	histRes := doJSON(t, router, http.MethodGet, "/api/v1/employees/"+repBody.Employee.ID.String()+"/history", tokenA, orgA, nil)
	if histRes.Code != http.StatusOK {
		t.Fatalf("history: %d", histRes.Code)
	}
	var histBody struct {
		History []employee.ChangeHistoryDTO `json:"history"`
	}
	_ = json.NewDecoder(histRes.Body).Decode(&histBody)
	if len(histBody.History) < 2 {
		t.Fatalf("expected at least 2 history entries (manager clear + deactivation), got %d", len(histBody.History))
	}

	// 8. CSV Export is tenant-scoped and sanitizes formula-injection prefixes
	if got := employee.SanitizeCSVCell("=CMD()"); got != "'=CMD()" {
		t.Fatalf("expected sanitized CSV cell, got %q", got)
	}
	expRes := doJSON(t, router, http.MethodGet, "/api/v1/employees/export", tokenA, orgA, nil)
	if expRes.Code != http.StatusOK {
		t.Fatalf("export employees: %d %s", expRes.Code, expRes.Body.String())
	}
	if ct := expRes.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Fatalf("unexpected export content-type: %q", ct)
	}

	// 9. /employees/me returns 404 when user is not linked to an employee record
	if r := doJSON(t, router, http.MethodGet, "/api/v1/employees/me", tokenA, orgA, nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unlinked user /employees/me, got %d", r.Code)
	}
	_ = uuid.Nil
}
